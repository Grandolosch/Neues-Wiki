// Das Wiki-Programm.
//
//	wiki              startet das Wiki
//	wiki gesund       prüft, ob ein laufendes Wiki antwortet
//	wiki pruefen      liest alle gespeicherten Versionen und prüft sie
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
	"strings"
	"syscall"
	"time"

	"github.com/Grandolosch/Neues-Wiki/beispiele"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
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
	db, err := store.Open(ctx, env("WIKI_DATENBANK", "postgres://wiki:wiki@localhost:5432/wiki"))
	if err != nil {
		return err
	}
	defer db.Close()

	service, err := wiki.Open(ctx, cfg, dataDir, db)
	if err != nil {
		return err
	}
	site, err := web.New(cfg, db, service, strings.Split(env("WIKI_NAMEN", "localhost,127.0.0.1,::1"), ","))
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
	watching := make(chan struct{})
	go func() {
		defer close(watching)
		service.Watch(ctx, every)
	}()
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("Wiki läuft", "adresse", srv.Addr)

	select {
	case err := <-failed:
		return errors.Join(err, service.Close())
	case <-ctx.Done():
	}
	bye, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = srv.Shutdown(bye)
	<-watching
	if errors.Is(err, context.DeadlineExceeded) {
		err = nil // ein Browser hielt seine Verbindung offen
	}
	return errors.Join(err, service.Close())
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
