// Package backup sichert das Wiki jede Nacht und spielt Sicherungen zurück.
//
// Aufbau des Ordners sicherungen:
//
//	2026-12-31_0300/angaben.json   was die Sicherung enthält, mit Prüfsummen
//	2026-12-31_0300/protokoll/     das Änderungsprotokoll
//	2026-12-31_0300/datenbank/     Konten, Einstellungen und Entwürfe
//	2026-12-31_0300/wiki.yaml
//	inhalte/                       alle Fassungen, von allen Sicherungen geteilt
//
// Eine Sicherung bekommt ihren Namen erst, wenn sie geprüft ist.
package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Grandolosch/Neues-Wiki/internal/versions"
)

const (
	format     = 1
	keepFor    = 30 * 24 * time.Hour
	keepAtMin  = 7 // so viele bleiben auch dann, wenn sie älter sind
	unfinished = ".unfertig-"
	nameLayout = "2006-01-02_1504"
	infoFile   = "angaben.json"
	customDir  = "anpassung"
)

// customFiles sind die Dateien für eigene Gestaltung und Zusatzmodule.
var customFiles = []string{"stil.css", "modul.js"}

var nameRule = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}_\d{4}(-\d+)?$`)

// Info beschreibt eine fertige Sicherung.
type Info struct {
	Name       string    `json:"-"`
	Format     int       `json:"format"`
	Time       time.Time `json:"zeit"`
	Changes    int       `json:"aenderungen"`
	Contents   int       `json:"fassungen"`
	Migrations []string  `json:"datenbankstand"`
	Tables     []table   `json:"tabellen"`
	Settings   string    `json:"pruefsumme_wiki_yaml"`
	// Eigene Gestaltung: Dateiname -> Prüfsumme
	Custom map[string]string `json:"anpassung,omitempty"`
}

// Users ist die Zahl der gesicherten Konten.
func (i Info) Users() int64 {
	for _, t := range i.Tables {
		if t.Name == "users" {
			return t.Rows
		}
	}
	return 0
}

// Service legt Sicherungen an.
type Service struct {
	dir, dataDir string
	hour, minute int
	loc          *time.Location
	pool         *pgxpool.Pool
	versions     *versions.Store
	mu           sync.Mutex // es läuft immer nur eine Sicherung
	running      atomic.Bool
	failed       atomic.Pointer[Failure]
	now          func() time.Time
}

// Failure ist eine gescheiterte Sicherung.
type Failure struct {
	Time time.Time
	Text string
}

// New bereitet Sicherungen nach dir vor. at ist die Uhrzeit wie 03:00.
func New(dir, dataDir, at string, loc *time.Location, pool *pgxpool.Pool, vs *versions.Store) (*Service, error) {
	t, err := time.Parse("15:04", at)
	if err != nil {
		return nil, fmt.Errorf("%q ist keine Uhrzeit wie 03:00", at)
	}
	return &Service{dir: dir, dataDir: dataDir, hour: t.Hour(), minute: t.Minute(), loc: loc, pool: pool, versions: vs, now: time.Now}, nil
}

// Running meldet, ob gerade gesichert wird.
func (s *Service) Running() bool { return s.running.Load() }

// Failed liefert den Fehler der letzten Sicherung oder nil.
func (s *Service) Failed() *Failure { return s.failed.Load() }

// due ist der Zeitpunkt, zu dem zuletzt eine Sicherung fällig war.
func (s *Service) due() time.Time {
	now := s.now().In(s.loc)
	t := time.Date(now.Year(), now.Month(), now.Day(), s.hour, s.minute, 0, 0, s.loc)
	if t.After(now) {
		t = time.Date(now.Year(), now.Month(), now.Day()-1, s.hour, s.minute, 0, 0, s.loc)
	}
	return t
}

// Watch sichert jede Nacht. War der Rechner zu dieser Zeit aus, holt es die
// Sicherung nach dem nächsten Start nach.
func (s *Service) Watch(ctx context.Context) {
	wait := 20 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = time.Minute
		list, err := s.List()
		now, due := s.now(), s.due()
		if err == nil && slices.ContainsFunc(list, func(i Info) bool { return !i.Time.Before(due) && !i.Time.After(now) }) {
			continue
		}
		if _, err := s.Run(ctx); err != nil && ctx.Err() == nil {
			wait = time.Hour
		}
	}
}

// List liefert alle fertigen Sicherungen, die neueste zuerst.
func (s *Service) List() ([]Info, error) { return list(s.dir) }

func list(dir string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Info
	for _, e := range entries {
		if !e.IsDir() || !nameRule.MatchString(e.Name()) {
			continue
		}
		info, err := read(dir, e.Name())
		if err != nil {
			slog.Warn("Sicherung nicht lesbar", "name", e.Name(), "fehler", err)
			continue
		}
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b Info) int { return b.Time.Compare(a.Time) })
	return out, nil
}

func read(dir, name string) (Info, error) {
	info := Info{Name: name}
	if !nameRule.MatchString(name) {
		return info, fmt.Errorf("%q ist kein Name einer Sicherung", name)
	}
	raw, err := os.ReadFile(filepath.Join(dir, name, infoFile))
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return info, err
	}
	if info.Format != format {
		return info, fmt.Errorf("diese Sicherung stammt aus einer anderen Fassung des Programms (Format %d)", info.Format)
	}
	return info, nil
}

// Run legt sofort eine Sicherung an, prüft sie und räumt alte weg.
func (s *Service) Run(ctx context.Context) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running.Store(true)
	defer s.running.Store(false)
	begin := s.now()
	info, err := s.run(ctx, begin)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("Sicherung gescheitert", "fehler", err)
			s.failed.Store(&Failure{begin, err.Error()})
		}
		return info, err
	}
	s.failed.Store(nil)
	slog.Info("Gesichert und geprüft", "name", info.Name, "änderungen", info.Changes, "konten", info.Users(), "dauer", s.now().Sub(begin).Round(time.Millisecond))
	if err := s.prune(begin); err != nil {
		slog.Warn("Alte Sicherungen nicht aufgeräumt", "fehler", err)
	}
	return info, nil
}

func (s *Service) run(ctx context.Context, begin time.Time) (info Info, err error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return info, err
	}
	// Reste abgebrochener Sicherungen
	old, err := filepath.Glob(filepath.Join(s.dir, unfinished+"*"))
	if err != nil {
		return info, err
	}
	for _, o := range old {
		if err := os.RemoveAll(o); err != nil {
			return info, err
		}
	}
	tmp, err := os.MkdirTemp(s.dir, unfinished)
	if err != nil {
		return info, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(tmp)
		}
	}()

	info = Info{Format: format, Time: begin}
	// Erst die Datenbank, dann die Versionen: So kennt das Protokoll jede
	// Änderung, auf die sich ein gesicherter Entwurf bezieht.
	if info.Tables, info.Migrations, err = dump(ctx, s.pool, filepath.Join(tmp, "datenbank")); err != nil {
		return info, err
	}
	blobs := filepath.Join(s.dir, "inhalte")
	if info.Changes, info.Contents, err = s.versions.CopyTo(tmp, blobs); err != nil {
		return info, err
	}
	yaml, err := os.ReadFile(filepath.Join(s.dataDir, "wiki.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		yaml, err = nil, nil
	}
	if err != nil {
		return info, err
	}
	if yaml != nil {
		info.Settings = versions.Hash(yaml)
		if err := versions.WriteFile(filepath.Join(tmp, "wiki.yaml"), yaml, nil); err != nil {
			return info, err
		}
	}
	for _, name := range customFiles {
		raw, err := os.ReadFile(filepath.Join(s.dataDir, customDir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return info, err
		}
		if info.Custom == nil {
			info.Custom = map[string]string{}
		}
		info.Custom[name] = versions.Hash(raw)
		if err := os.MkdirAll(filepath.Join(tmp, customDir), 0o700); err != nil {
			return info, err
		}
		if err := versions.WriteFile(filepath.Join(tmp, customDir, name), raw, nil); err != nil {
			return info, err
		}
	}
	if err := verifyFiles(tmp, blobs, info); err != nil {
		return info, fmt.Errorf("prüfung: %w", err)
	}
	if err := rehearse(ctx, s.pool, filepath.Join(tmp, "datenbank"), info.Tables, info.Migrations); err != nil {
		return info, fmt.Errorf("prüfung der Datenbank: %w", err)
	}
	raw, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return info, err
	}
	if err := versions.WriteFile(filepath.Join(tmp, infoFile), raw, nil); err != nil {
		return info, err
	}
	base := begin.In(s.loc).Format(nameLayout)
	info.Name = base
	for i := 2; ; i++ {
		if _, err := os.Lstat(filepath.Join(s.dir, info.Name)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		info.Name = fmt.Sprintf("%s-%d", base, i)
	}
	return info, os.Rename(tmp, filepath.Join(s.dir, info.Name))
}

// verifyFiles liest alle gesicherten Dateien noch einmal und prüft sie.
func verifyFiles(dir, blobs string, info Info) error {
	vs, err := versions.OpenCopy(dir, blobs)
	if err != nil {
		return err
	}
	if vs.Head() != info.Changes {
		return fmt.Errorf("%d statt %d Änderungen im Protokoll", vs.Head(), info.Changes)
	}
	if _, err := vs.Verify(); err != nil {
		return err
	}
	if info.Settings != "" {
		raw, err := os.ReadFile(filepath.Join(dir, "wiki.yaml"))
		if err != nil {
			return err
		}
		if versions.Hash(raw) != info.Settings {
			return errors.New("wiki.yaml ist beschädigt")
		}
	}
	for name, hash := range info.Custom {
		if !slices.Contains(customFiles, name) {
			return fmt.Errorf("%s gehört nicht in eine Sicherung", name)
		}
		raw, err := os.ReadFile(filepath.Join(dir, customDir, name))
		if err != nil {
			return err
		}
		if versions.Hash(raw) != hash {
			return errors.New(name + " ist beschädigt")
		}
	}
	return nil
}

// prune löscht Sicherungen, die älter als 30 Tage sind. Gemeinsame Inhalte
// bleiben, denn auch der Versionsspeicher vergisst nie etwas.
func (s *Service) prune(now time.Time) error {
	list, err := s.List()
	if err != nil {
		return err
	}
	var errs []error
	for i, info := range list {
		if i >= keepAtMin && now.Sub(info.Time) > keepFor {
			errs = append(errs, os.RemoveAll(filepath.Join(s.dir, info.Name)))
		}
	}
	return errors.Join(errs...)
}

// Restore spielt eine Sicherung zurück. Das Wiki darf dabei nicht laufen. Der
// bisherige Stand wandert in einen eigenen Ordner, dessen Name zurückkommt.
func Restore(ctx context.Context, dir, name, dataDir string, pool *pgxpool.Pool) (info Info, aside string, err error) {
	if name == "" {
		all, err := list(dir)
		if err != nil {
			return info, "", err
		}
		names := make([]string, len(all))
		for i, a := range all {
			names[i] = a.Name
		}
		return info, "", fmt.Errorf("welche Sicherung? Vorhanden: %s", strings.Join(names, ", "))
	}
	if info, err = read(dir, name); err != nil {
		return info, "", err
	}
	from, blobs := filepath.Join(dir, name), filepath.Join(dir, "inhalte")
	if err := verifyFiles(from, blobs, info); err != nil {
		return info, "", err
	}
	if err := rehearse(ctx, pool, filepath.Join(from, "datenbank"), info.Tables, info.Migrations); err != nil {
		return info, "", err
	}
	// Solange diese Sperre besteht, kann kein Wiki starten.
	current := filepath.Join(dataDir, "versionen")
	busy, err := versions.Lock(current)
	if err != nil {
		return info, "", err
	}
	defer func() { _ = busy.Close() }()

	// Erst alles Neue bereitlegen, dann tauschen.
	fresh := filepath.Join(dataDir, ".zurueck")
	if err := os.RemoveAll(fresh); err != nil {
		return info, "", err
	}
	source, err := versions.OpenCopy(from, blobs)
	if err != nil {
		return info, "", err
	}
	if _, _, err := source.CopyTo(filepath.Join(fresh, "versionen"), filepath.Join(fresh, "versionen", "inhalte")); err != nil {
		return info, "", err
	}
	if info.Settings != "" {
		raw, err := os.ReadFile(filepath.Join(from, "wiki.yaml"))
		if err != nil {
			return info, "", err
		}
		if err := versions.WriteFile(filepath.Join(fresh, "wiki.yaml"), raw, nil); err != nil {
			return info, "", err
		}
	}

	for name := range info.Custom {
		raw, err := os.ReadFile(filepath.Join(from, customDir, name))
		if err != nil {
			return info, "", err
		}
		if err := os.MkdirAll(filepath.Join(fresh, customDir), 0o755); err != nil {
			return info, "", err
		}
		if err := versions.WriteFile(filepath.Join(fresh, customDir, name), raw, nil); err != nil {
			return info, "", err
		}
	}

	aside = filepath.Join(dataDir, "vorher-"+time.Now().UTC().Format("2006-01-02_150405"))
	if err := os.Mkdir(aside, 0o700); err != nil {
		return info, "", err
	}
	if _, _, err := dump(ctx, pool, filepath.Join(aside, "datenbank")); err != nil {
		return info, aside, fmt.Errorf("bisherige Datenbank aufheben: %w", err)
	}
	if err := replaceDatabase(ctx, pool, filepath.Join(from, "datenbank"), info); err != nil {
		return info, aside, err
	}
	for _, part := range []string{"seiten", "versionen", "wiki.yaml", customDir} {
		if err := os.Rename(filepath.Join(dataDir, part), filepath.Join(aside, part)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return info, aside, err
		}
	}
	for _, part := range []string{"versionen", "wiki.yaml", customDir} {
		if err := os.Rename(filepath.Join(fresh, part), filepath.Join(dataDir, part)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return info, aside, err
		}
	}
	return info, aside, os.RemoveAll(fresh)
}
