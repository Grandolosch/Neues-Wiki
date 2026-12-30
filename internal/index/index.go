// Package index hält die Datenbank auf dem Stand der Markdown-Dateien.
package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
)

const maxFileSize = 5 << 20

// Eine Datei, die gerade erst geschrieben wurde, kann sich ohne neuen
// Zeitstempel noch einmal ändern. Sie wird beim nächsten Mal erneut gelesen.
const settleTime = 2 * time.Second

// Indexer gleicht einen Ordner mit der Datenbank ab.
type Indexer struct {
	dir      string
	store    *store.Store
	renderer *markup.Renderer
	renderID string
	mu       sync.Mutex
	warned   map[string]bool // geschützt durch mu
}

// New legt den Abgleich an. Ändert sich renderID, werden alle Seiten neu
// umgewandelt.
func New(dir string, s *store.Store, externalNewTab bool) *Indexer {
	return &Indexer{
		dir:      dir,
		store:    s,
		renderer: markup.New(externalNewTab),
		renderID: fmt.Sprintf("%d-%t", markup.Version, externalNewTab),
		warned:   map[string]bool{},
	}
}

// Stats fasst einen Abgleich zusammen.
type Stats struct{ Total, Rendered, Removed int }

// Run gleicht einmal ab. Run darf nicht mehrfach gleichzeitig laufen.
func (x *Indexer) Run(ctx context.Context) (Stats, error) {
	files, err := x.scan()
	if err != nil {
		return Stats{}, err
	}
	known, err := x.store.Files(ctx)
	if err != nil {
		return Stats{}, err
	}

	paths := make([]string, 0, len(files))
	render := map[string]bool{}
	var bases, removed []string // Namen, die neu sind oder verschwinden
	for key, f := range files {
		paths = append(paths, f.Path)
		old, ok := known[key]
		if !ok || old.Path != f.Path {
			bases = append(bases, pages.Base(key))
		}
		if !ok || old != f {
			render[key] = true
		}
	}
	for key := range known {
		if _, ok := files[key]; !ok {
			removed = append(removed, key)
			bases = append(bases, pages.Base(key))
		}
	}
	stats := Stats{Total: len(files), Removed: len(removed)}
	if len(render) == 0 && len(removed) == 0 {
		return stats, nil
	}
	if len(bases) > 0 {
		linking, err := x.store.LinkingTo(ctx, bases)
		if err != nil {
			return stats, err
		}
		for _, key := range linking {
			if _, ok := files[key]; ok {
				render[key] = true
			}
		}
	}

	records, err := x.renderAll(files, render, pages.NewResolver(paths))
	if err != nil {
		return stats, err
	}
	stats.Rendered = len(records)
	return stats, x.store.Apply(ctx, records, removed)
}

func (x *Indexer) renderAll(files map[string]store.FileState, keys map[string]bool, res *pages.Resolver) ([]store.Record, error) {
	jobs := make(chan store.FileState)
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		records []store.Record
		errs    []error
	)
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for f := range jobs {
				r, err := x.renderOne(f, res)
				mu.Lock()
				switch {
				case errors.Is(err, fs.ErrNotExist): // eben gelöscht, der nächste Abgleich räumt auf
				case err != nil:
					errs = append(errs, fmt.Errorf("%s: %w", f.File, err))
				default:
					records = append(records, r)
				}
				mu.Unlock()
			}
		})
	}
	for key := range keys {
		jobs <- files[key]
	}
	close(jobs)
	wg.Wait()
	return records, errors.Join(errs...)
}

func (x *Indexer) renderOne(f store.FileState, res *pages.Resolver) (store.Record, error) {
	raw, err := os.ReadFile(filepath.Join(x.dir, filepath.FromSlash(f.File)))
	if err != nil {
		return store.Record{}, err
	}
	// PostgreSQL nimmt weder ungültige Zeichen noch das Nullzeichen an.
	source := strings.ReplaceAll(strings.ToValidUTF8(string(raw), "\uFFFD"), "\x00", "\uFFFD")
	if !utf8.Valid(raw) {
		x.warn(f.File, "Datei ist nicht in UTF-8 gespeichert, einzelne Zeichen wurden ersetzt")
	}
	result, err := x.renderer.Render([]byte(source), res)
	if err != nil {
		return store.Record{}, err
	}
	if age := time.Since(time.Unix(0, f.Time)); age >= 0 && age < settleTime {
		f.Time = 0
	}
	sum := sha256.Sum256([]byte(f.Path + "\x00" + result.HTML))
	return store.Record{FileState: f, Source: source, ETag: hex.EncodeToString(sum[:8]), Result: result}, nil
}

// scan liest die Dateiliste, ohne die Dateien zu öffnen.
func (x *Indexer) scan() (map[string]store.FileState, error) {
	files := map[string]store.FileState{}
	err := filepath.WalkDir(x.dir, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && full != x.dir {
				return nil // während des Lesens gelöscht
			}
			return err
		}
		if full == x.dir {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(x.dir, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "-" {
			x.warn(rel, "Der Name - ist für das Wiki selbst reserviert")
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(rel)
		if !d.Type().IsRegular() || !strings.EqualFold(ext, ".md") {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Size() > maxFileSize {
			x.warn(rel, "Datei ist größer als 5 MB und wird übergangen")
			return nil
		}
		path := pages.Clean(strings.ToValidUTF8(strings.TrimSuffix(rel, ext), "\uFFFD"))
		if path == "" || path == "-" {
			x.warn(rel, "Datei hat keinen brauchbaren Namen und wird übergangen")
			return nil
		}
		key := pages.Key(path)
		if first, ok := files[key]; ok {
			x.warn(rel, "Es gibt diese Seite schon in anderer Schreibweise: "+first.File)
			return nil
		}
		files[key] = store.FileState{Path: path, File: rel, RenderID: x.renderID, Size: info.Size(), Time: info.ModTime().UnixNano()}
		return nil
	})
	return files, err
}

// warn meldet jedes Problem nur einmal, nicht bei jedem Abgleich.
func (x *Indexer) warn(file, msg string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.warned[file+msg] {
		x.warned[file+msg] = true
		slog.Warn(msg, "datei", file)
	}
}

// Watch gleicht regelmäßig ab, bis ctx endet.
func (x *Indexer) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			switch s, err := x.Run(ctx); {
			case ctx.Err() != nil:
				return
			case err != nil:
				slog.Error("Abgleich fehlgeschlagen", "fehler", err)
			case s.Rendered+s.Removed > 0:
				slog.Info("Seiten abgeglichen", "umgewandelt", s.Rendered, "entfernt", s.Removed)
			}
		}
	}
}
