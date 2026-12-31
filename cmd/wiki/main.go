// Das Wiki-Programm.
//
//	wiki              startet das Wiki
//	wiki gesund       prüft, ob ein laufendes Wiki antwortet
//	wiki pruefen      liest alle gespeicherten Versionen und prüft sie
//	wiki zugang       erzeugt einen Anmeldelink, falls niemand mehr hineinkommt
//	wiki zurueckspielen  stellt eine Sicherung wieder her
//	wiki testdaten    legt viele Seiten für Messungen an
//	wiki messen       misst die Antwortzeit eines laufenden Wikis
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Grandolosch/Neues-Wiki/beispiele"
	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/backup"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/mail"
	"github.com/Grandolosch/Neues-Wiki/internal/stats"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
	"github.com/Grandolosch/Neues-Wiki/internal/talk"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
	"github.com/Grandolosch/Neues-Wiki/internal/web"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "":
		err = serve(ctx)
	case "gesund":
		err = healthy()
	case "pruefen":
		err = verify()
	case "zugang":
		err = rescue(ctx, os.Args[2:])
	case "zurueckspielen":
		err = restore(ctx, os.Args[2:])
	case "testdaten":
		err = testData(os.Args[2:])
	case "messen":
		err = measure(ctx, os.Args[2:])
	default:
		err = fmt.Errorf("unbekannter Befehl %q", cmd)
	}
	if err != nil {
		slog.Error("Abbruch", "fehler", err)
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func serve(ctx context.Context) error {
	dataDir := env("WIKI_DATEN", "daten")
	every, err := time.ParseDuration(env("WIKI_ABGLEICH", "5s"))
	if err != nil || every <= 0 {
		return fmt.Errorf("WIKI_ABGLEICH: %q ist keine Zeitangabe wie 5s", os.Getenv("WIKI_ABGLEICH"))
	}
	if err := beispiele.Fill(dataDir); err != nil {
		return fmt.Errorf("datenordner %s ist nicht beschreibbar: %w", dataDir, err)
	}
	cfg, err := config.Load(filepath.Join(dataDir, "wiki.yaml"))
	if err != nil {
		return err
	}
	db, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer db.Close()

	service, err := wiki.Open(ctx, cfg, dataDir, db)
	if err != nil {
		return err
	}
	mailer := mail.New()
	users, err := accounts.Open(ctx, db.Pool(), mailer, options(func() string { return service.Config().Name }), service.Versions.LastUser())
	if err != nil {
		return errors.Join(err, service.Close())
	}
	talks, err := talk.Open(ctx, db.Pool())
	if err != nil {
		return errors.Join(err, service.Close())
	}
	saver, err := backup.New(env("WIKI_SICHERUNGEN", "sicherungen"), dataDir, env("WIKI_SICHERN_UM", "03:00"), cfg.Location(), db.Pool(), service.Versions)
	if err != nil {
		return errors.Join(err, service.Close())
	}
	counter := stats.New(db.Pool(), cfg.Location())
	site, err := web.New(web.Options{
		Store: db, Wiki: service, Users: users, Talk: talks, Mailer: mailer, Backup: saver, Stats: counter, DataDir: dataDir,
		Hosts: strings.Split(env("WIKI_NAMEN", "localhost,127.0.0.1,::1"), ","), Address: address(), Proxy: os.Getenv("WIKI_HINTER_PROXY") == "ja",
	})
	if err != nil {
		return errors.Join(err, service.Close())
	}
	srv := &http.Server{
		Addr:              env("WIKI_LAUSCHT", "127.0.0.1:8000"),
		Handler:           site.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	var background sync.WaitGroup
	background.Go(func() { service.Watch(ctx, every) })
	background.Go(func() { mailer.Run(ctx) })
	background.Go(func() { saver.Watch(ctx) })
	background.Go(func() { counter.Run(ctx) })
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50) // alle Texte liegen im Speicher, da lohnt häufigeres Aufräumen
	}
	debug.FreeOSMemory() // das Einlesen beim Start braucht kurz viel mehr
	slog.Info("Wiki läuft", "adresse", srv.Addr)

	select {
	case err := <-failed:
		return errors.Join(err, service.Close())
	case <-ctx.Done():
	}
	bye, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = srv.Shutdown(bye)
	background.Wait()
	if errors.Is(err, context.DeadlineExceeded) {
		err = nil // ein Browser hielt seine Verbindung offen
	}
	return errors.Join(err, service.Close())
}

func openDatabase(ctx context.Context) (*store.Store, error) {
	return store.Open(ctx, env("WIKI_DATENBANK", "postgres://wiki:wiki@localhost:5432/wiki"))
}

func address() string { return strings.TrimRight(env("WIKI_ADRESSE", "http://localhost:8000"), "/") }

func options(name func() string) accounts.Options {
	return accounts.Options{WikiName: name, Address: address(), AdminEmail: os.Getenv("WIKI_ADMIN")}
}

func rescue(ctx context.Context, args []string) error {
	admin := len(args) == 2 && args[1] == "admin"
	if len(args) != 1 && !admin {
		return errors.New("aufruf: wiki zugang E-MAIL-ADRESSE [admin]")
	}
	cfg, err := config.Load(filepath.Join(env("WIKI_DATEN", "daten"), "wiki.yaml"))
	if err != nil {
		return err
	}
	db, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	users, err := accounts.Open(ctx, db.Pool(), mail.New(), options(func() string { return cfg.Name }), 0)
	if err != nil {
		return err
	}
	link, err := users.RescueLink(ctx, args[0], admin)
	if err != nil {
		return err
	}
	fmt.Printf("Dieser Link meldet an und gilt 24 Stunden, aber nur einmal:\n%s\n", link)
	return nil
}

func restore(ctx context.Context, args []string) error {
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	db, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	info, aside, err := backup.Restore(ctx, env("WIKI_SICHERUNGEN", "sicherungen"), name, env("WIKI_DATEN", "daten"), db.Pool())
	if err != nil {
		if aside != "" {
			err = fmt.Errorf("%w (der bisherige Stand liegt in %s, das Zurückspielen lässt sich wiederholen)", err, aside)
		}
		return err
	}
	fmt.Printf("Zurückgespielt: %s mit %d Änderungen und %d Konten.\nDer bisherige Stand liegt in %s.\nAlle müssen sich neu anmelden.\n",
		info.Name, info.Changes, info.Users(), aside)
	return nil
}

func verify() error {
	vs, err := versions.OpenReadOnly(filepath.Join(env("WIKI_DATEN", "daten"), "versionen"))
	if err != nil {
		return err
	}
	n, err := vs.Verify()
	if err != nil {
		return err
	}
	fmt.Printf("%d Änderungen und %d Fassungen geprüft, alles in Ordnung\n", vs.Head(), n)
	return nil
}

func healthy() error {
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://127.0.0.1:8000/-/gesund")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("status %s", res.Status)
	}
	return nil
}
