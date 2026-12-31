// Package wiki verbindet Versionsspeicher, Datenbank und Markdown-Dateien.
//
// Reihenfolge jeder Änderung: Inhalte ablegen, Zeile ins Protokoll schreiben,
// dann Datenbank und Dateien nachziehen. Ab der Zeile im Protokoll gilt die
// Änderung. Was danach schiefgeht, wird später nachgeholt.
package wiki

import (
	"bytes"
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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
	"github.com/Grandolosch/Neues-Wiki/internal/textdiff"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
)

// UserError ist eine Meldung, die so angezeigt werden darf.
type UserError string

func (e UserError) Error() string { return string(e) }

// Author ist, wer etwas ändert.
type Author struct {
	ID     int64 // Nummer des Kontos
	Name   string
	System bool // darf Systemseiten ändern
}

// ErrSystemPage meldet, dass jemand ohne Recht eine Systemseite ändern will.
const ErrSystemPage = UserError("Systemseiten dürfen nur Admins ändern.")

// Service führt alle Änderungen am Wiki aus.
type Service struct {
	cfg      config.Config
	Versions *versions.Store
	db       *store.Store
	copy     *workCopy
	renderer *markup.Renderer
	renderID string

	mu         sync.Mutex // es ändert immer nur ein Vorgang
	stale      bool       // die Datenbank hinkt hinterher
	resolver   atomic.Pointer[pages.Resolver]
	deviations atomic.Pointer[[]Deviation]
	step       func(string)
}

// Open bringt Dateien und Datenbank auf den Stand des Versionsspeichers.
// Ist dieser noch leer, übernimmt er die vorhandenen Markdown-Dateien.
func Open(ctx context.Context, cfg config.Config, dataDir string, db *store.Store) (*Service, error) {
	return open(ctx, cfg, dataDir, db, nil)
}

func open(ctx context.Context, cfg config.Config, dataDir string, db *store.Store, step func(string)) (*Service, error) {
	if step == nil {
		step = func(string) {}
	}
	vdir := filepath.Join(dataDir, "versionen")
	vs, err := versions.Open(vdir)
	if err != nil {
		return nil, err
	}
	vs.Step = step
	if vs.Discarded != "" {
		slog.Warn("Die letzte Änderung wurde beim Schreiben unterbrochen und gilt nicht", "aufgehoben_in", vs.Discarded)
	}
	s := &Service{
		cfg: cfg, Versions: vs, db: db, step: step, stale: true,
		renderer: markup.New(cfg.ExternalNewTab),
		renderID: fmt.Sprintf("%d-%t", markup.Version, cfg.ExternalNewTab),
		copy: &workCopy{
			dir: filepath.Join(dataDir, "seiten"), trash: filepath.Join(dataDir, "papierkorb"),
			marker: filepath.Join(vdir, "arbeitskopie"), files: map[string]diskFile{}, warned: map[string]bool{}, step: step,
		},
	}
	s.deviations.Store(&[]Deviation{})
	if err := s.start(ctx); err != nil {
		_ = vs.Close()
		return nil, err
	}
	return s, nil
}

func (s *Service) start(ctx context.Context) error {
	if err := os.MkdirAll(s.copy.dir, 0o755); err != nil {
		return err
	}
	if err := s.copy.scan(); err != nil {
		return err
	}
	if s.Versions.Head() == 0 && len(s.copy.files) > 0 {
		if err := s.importAll(); err != nil {
			return fmt.Errorf("vorhandene Dateien übernehmen: %w", err)
		}
	}
	s.refreshResolver()
	if err := s.syncIndex(ctx); err != nil {
		return fmt.Errorf("datenbank aufbauen: %w", err)
	}
	return s.check(ctx)
}

// Close beendet laufende Änderungen und schließt den Versionsspeicher.
func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Versions.Close()
}

func (s *Service) importAll() error {
	list := make([]diskFile, 0, len(s.copy.files))
	for _, f := range s.copy.files {
		list = append(list, f)
	}
	slices.SortFunc(list, func(a, b diskFile) int { return strings.Compare(a.path, b.path) })
	files := make([]versions.FileChange, len(list))
	err := parallel(len(list), func(i int) error {
		raw, err := os.ReadFile(s.copy.full(list[i].rel))
		if err != nil {
			return err
		}
		hash, err := s.Versions.Put(raw)
		files[i] = versions.FileChange{NewPath: list[i].path, NewHash: hash}
		return err
	})
	if err != nil {
		return err
	}
	_, err = s.Versions.Commit(versions.Change{Author: s.cfg.LocalName, Message: "Vorhandene Dateien übernommen", Files: files})
	return err
}

func parallel(n int, job func(i int) error) error {
	var (
		next atomic.Int64
		mu   sync.Mutex
		wg   sync.WaitGroup
		errs []error
	)
	for range min(n, 4*runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				if err := job(i); err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
					return
				}
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// Watch holt regelmäßig Liegengebliebenes nach und sucht nach Dateien, die
// außerhalb des Wikis geändert wurden.
func (s *Service) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.mu.Lock()
			if err := s.check(ctx); err != nil && ctx.Err() == nil {
				slog.Error("Abgleich fehlgeschlagen", "fehler", err)
			}
			s.mu.Unlock()
		}
	}
}

func (s *Service) check(ctx context.Context) error {
	var errs []error
	if s.stale {
		errs = append(errs, s.syncIndex(ctx))
	}
	if err := s.copy.scan(); err != nil {
		return errors.Join(append(errs, err)...)
	}
	errs = append(errs, s.copy.catchUp(s.Versions))
	s.findDeviations()
	return errors.Join(errs...)
}

// commit führt eine vorbereitete Änderung aus. s.mu muss gehalten werden.
func (s *Service) commit(ctx context.Context, by Author, message, action string, reverts int, files []versions.FileChange) (versions.Change, error) {
	for _, f := range files {
		if !by.System && (pages.IsSystem(f.OldPath) || pages.IsSystem(f.NewPath)) {
			return versions.Change{}, ErrSystemPage
		}
	}
	ctx = context.WithoutCancel(ctx) // ein geschlossener Browser bricht nichts mehr ab
	c, err := s.Versions.Commit(versions.Change{
		Author: by.Name, User: by.ID, Message: s.message(message, action, files), Reverts: reverts, Files: files,
	})
	if err != nil {
		return c, err
	}
	s.step("gespeichert")
	s.refreshResolver()
	if err := s.updateIndex(ctx, c.Files); err != nil {
		s.stale = true
		slog.Error("Datenbank hinkt hinterher, wird nachgeholt", "änderung", c.Nr, "fehler", err)
	}
	s.step("datenbank")
	if err := s.copy.catchUp(s.Versions); err != nil {
		slog.Error("Dateien hinken hinterher, wird nachgeholt", "änderung", c.Nr, "fehler", err)
	}
	s.findDeviations()
	return c, nil
}

func (s *Service) message(message, action string, files []versions.FileChange) string {
	message = strings.Join(strings.Fields(strings.ToValidUTF8(message, "")), " ")
	if s.cfg.MessageMode == "aus" {
		message = ""
	}
	if r := []rune(message); len(r) > 500 {
		message = string(r[:500])
	}
	if message != "" {
		return message
	}
	name := ""
	if len(files) > 0 {
		name = files[0].NewPath
		if name == "" {
			name = files[0].OldPath
		}
	}
	return strings.NewReplacer("{aktion}", action, "{seite}", name).Replace(s.cfg.DefaultMessage)
}

func (s *Service) refreshResolver() {
	files := s.Versions.Files()
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	slices.Sort(paths)
	s.resolver.Store(pages.NewResolver(paths))
}

// Render wandelt einen Text um, ohne ihn zu speichern.
func (s *Service) Render(text []byte) (markup.Result, error) {
	return s.renderer.Render(clean(text), s.resolver.Load())
}

func clean(b []byte) []byte {
	return bytes.ReplaceAll(bytes.ToValidUTF8(b, []byte("\uFFFD")), []byte{0}, []byte("\uFFFD"))
}

// Text liest eine Fassung in anzeigbarer Form.
func (s *Service) Text(hash string) (string, error) {
	if hash == "" {
		return "", nil
	}
	raw, err := s.Versions.Get(hash)
	return string(clean(raw)), err
}

// syncIndex vergleicht die ganze Datenbank mit dem Versionsspeicher.
func (s *Service) syncIndex(ctx context.Context) error {
	begin := time.Now()
	known, err := s.db.States(ctx)
	if err != nil {
		return err
	}
	render := map[int64]bool{}
	var bases []string
	files := s.Versions.Files()
	for _, f := range files {
		old, ok := known[f.ID]
		if !ok || old.Path != f.Path {
			bases = append(bases, pages.Base(pages.Key(f.Path)))
			if ok {
				bases = append(bases, pages.Base(pages.Key(old.Path)))
			}
		}
		if !ok || old != (store.State{ID: f.ID, Path: f.Path, Hash: f.Hash, RenderID: s.renderID}) {
			render[f.ID] = true
		}
		delete(known, f.ID)
	}
	var removed []int64
	for id, old := range known {
		removed = append(removed, id)
		bases = append(bases, pages.Base(pages.Key(old.Path)))
	}
	if err := s.applyIndex(ctx, render, bases, removed); err != nil {
		return err
	}
	s.stale = false
	if len(render)+len(removed) > 0 {
		slog.Info("Datenbank abgeglichen", "seiten", len(files), "umgewandelt", len(render), "dauer", time.Since(begin).Round(time.Millisecond))
	}
	return nil
}

// updateIndex überträgt eine einzelne Änderung.
func (s *Service) updateIndex(ctx context.Context, files []versions.FileChange) error {
	if s.stale {
		return s.syncIndex(ctx)
	}
	render := map[int64]bool{}
	var bases []string
	var removed []int64
	for _, f := range files {
		if f.NewPath == "" {
			removed = append(removed, f.ID)
		} else {
			render[f.ID] = true
		}
		if f.OldPath != f.NewPath {
			for _, p := range []string{f.OldPath, f.NewPath} {
				if p != "" {
					bases = append(bases, pages.Base(pages.Key(p)))
				}
			}
		}
	}
	return s.applyIndex(ctx, render, bases, removed)
}

func (s *Service) applyIndex(ctx context.Context, render map[int64]bool, bases []string, removed []int64) error {
	if len(bases) > 0 {
		// Links auf neue, gelöschte und umbenannte Seiten ändern ihre Farbe.
		linking, err := s.db.LinkingTo(ctx, bases)
		if err != nil {
			return err
		}
		for _, id := range linking {
			render[id] = true
		}
	}
	var files []versions.File
	for id := range render {
		if f, ok := s.Versions.File(id); ok {
			files = append(files, f)
		}
	}
	if len(files)+len(removed) == 0 {
		return nil
	}
	records := make([]store.Record, len(files))
	res := s.resolver.Load()
	err := parallel(len(files), func(i int) error {
		f := files[i]
		text, err := s.Text(f.Hash)
		if err != nil {
			return err
		}
		result, err := s.renderer.Render([]byte(text), res)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
		sum := sha256.Sum256([]byte(f.Path + "\x00" + result.HTML))
		records[i] = store.Record{
			State:  store.State{ID: f.ID, Path: f.Path, Hash: f.Hash, RenderID: s.renderID},
			Source: text, ETag: hex.EncodeToString(sum[:8]), Result: result,
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.db.Apply(ctx, records, removed)
}

// Conflict beschreibt, was dem Speichern im Weg steht.
type Conflict struct {
	Kind   string // "geändert", "umbenannt", "gelöscht" oder "angelegt"
	ID     int64
	Change versions.Change
	Path   string
	Text   string // gespeicherte Fassung, leer wenn gelöscht
}

// SaveRequest ist eine Seite aus dem Editor.
type SaveRequest struct {
	ID      int64  // 0 bei einer neuen Seite
	Base    int    // Änderung, auf der die Bearbeitung beruht
	Path    string // nur bei einer neuen Seite
	Text    string
	Message string
}

// Saved ist das Ergebnis des Speicherns.
type Saved struct {
	Path      string
	Unchanged bool
}

// Save speichert eine neue oder geänderte Seite. Hat inzwischen jemand
// anderes gespeichert, kommt ein Conflict zurück und nichts wird geändert.
func (s *Service) Save(ctx context.Context, by Author, r SaveRequest) (Saved, *Conflict, error) {
	text := strings.ReplaceAll(strings.ReplaceAll(strings.ToValidUTF8(r.Text, "\uFFFD"), "\x00", ""), "\r\n", "\n")
	if len(text) > MaxFileSize {
		return Saved{}, nil, UserError("Der Text ist zu lang, erlaubt sind 5 MB.")
	}
	if s.cfg.MessageMode == "pflicht" && strings.TrimSpace(r.Message) == "" {
		return Saved{}, nil, UserError("Bitte beschreibe kurz, was du geändert hast.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	hash := versions.Hash([]byte(text))
	change := versions.FileChange{ID: r.ID, NewHash: hash}
	action := "Seite bearbeitet"
	if r.ID == 0 {
		path, err := pages.Sanitize(r.Path)
		if err != nil {
			return Saved{}, nil, UserError("Ungültiger Seitenname: " + err.Error())
		}
		path = s.knownFolder(path)
		if f, ok := s.Versions.Find(path); ok {
			if f.Hash == hash {
				return Saved{f.Path, true}, nil, nil
			}
			c, err := s.conflict("angelegt", f.ID)
			return Saved{}, c, err
		}
		change.NewPath, action = path, "Seite angelegt"
	} else if cur, ok := s.Versions.File(r.ID); ok {
		if cur.Hash == hash {
			return Saved{cur.Path, true}, nil, nil
		}
		if cur.Nr != r.Base {
			_, base, known := s.Versions.At(r.ID, r.Base)
			if kind := "geändert"; !known || base.NewHash != cur.Hash || base.NewPath != cur.Path {
				if known && base.NewPath != cur.Path {
					kind = "umbenannt"
				}
				c, err := s.conflict(kind, r.ID)
				return Saved{}, c, err
			}
		}
		change.OldPath, change.OldHash, change.NewPath = cur.Path, cur.Hash, cur.Path
	} else {
		h := s.Versions.History(r.ID)
		if len(h) == 0 {
			return Saved{}, nil, UserError("Diese Seite ist unbekannt.")
		}
		last := h[len(h)-1]
		_, gone, _ := s.Versions.At(r.ID, last)
		if r.Base != last {
			c, err := s.conflict("gelöscht", r.ID)
			return Saved{}, c, err
		}
		if _, taken := s.Versions.Find(gone.OldPath); taken {
			return Saved{}, nil, UserError("Unter diesem Namen gibt es inzwischen eine andere Seite.")
		}
		change.NewPath, action = gone.OldPath, "Seite wieder angelegt"
	}
	if _, err := s.Versions.Put([]byte(text)); err != nil {
		return Saved{}, nil, err
	}
	if _, err := s.commit(ctx, by, r.Message, action, 0, []versions.FileChange{change}); err != nil {
		return Saved{}, nil, err
	}
	return Saved{Path: change.NewPath}, nil, nil
}

func (s *Service) conflict(kind string, id int64) (*Conflict, error) {
	h := s.Versions.History(id)
	c, f, _ := s.Versions.At(id, h[len(h)-1])
	path := f.NewPath
	if path == "" {
		path = f.OldPath
	}
	text, err := s.Text(f.NewHash)
	return &Conflict{Kind: kind, ID: id, Change: c, Path: path, Text: text}, err
}

// NewPath bereinigt den eingegebenen Namen einer neuen Seite. Ein von Hand
// vorangestellter Bereichsname wird nicht verdoppelt.
func (s *Service) NewPath(kind config.Kind, name string) (string, error) {
	name, err := pages.Sanitize(name)
	if err != nil {
		return "", UserError("Ungültiger Seitenname: " + err.Error())
	}
	if k, ok := s.cfg.KindOf(name); kind.Folder != "" && ok && k.Folder == "" {
		name = kind.Folder + "/" + name
	}
	return s.knownFolder(name), nil
}

// knownFolder übernimmt die Schreibweise vorhandener Ordner, damit nicht
// „quellen“ neben „Quellen“ entsteht.
func (s *Service) knownFolder(path string) string {
	folder := pages.Folder(path)
	if folder == "" {
		return path
	}
	parts := strings.Split(path, "/")
	depth := 0
	use := func(other string) {
		o := strings.Split(other, "/")
		n := 0
		for n < len(o) && n < len(parts)-1 && pages.Key(o[n]) == pages.Key(parts[n]) {
			n++
		}
		if n > depth {
			copy(parts, o[:n])
			depth = n
		}
	}
	for _, k := range s.cfg.Kinds {
		if k.Folder != "" {
			use(k.Folder)
		}
	}
	use(pages.SystemFolder)
	for _, f := range s.Versions.Files() {
		if i := pages.Folder(f.Path); i != "" {
			use(i)
		}
	}
	return strings.Join(parts, "/")
}

// Rename benennt eine Seite um und passt auf Wunsch alle Links auf sie an.
func (s *Service) Rename(ctx context.Context, by Author, id int64, name, message string, adjustLinks bool) (string, error) {
	path, err := pages.Sanitize(name)
	if err != nil {
		return "", UserError("Ungültiger Seitenname: " + err.Error())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.Versions.File(id)
	if !ok {
		return "", UserError("Diese Seite gibt es nicht mehr.")
	}
	path = s.knownFolder(path)
	if path == cur.Path {
		return "", UserError("Die Seite heißt schon so.")
	}
	if other, taken := s.Versions.Find(path); taken && other.ID != id {
		return "", UserError("Es gibt schon eine Seite mit dem Namen „" + other.Path + "“.")
	}
	files := []versions.FileChange{{ID: id, OldPath: cur.Path, OldHash: cur.Hash, NewPath: path, NewHash: cur.Hash}}
	if adjustLinks {
		changed, err := s.adjustLinks(ctx, cur.Path, path)
		if err != nil {
			return "", err
		}
		for _, f := range changed {
			if f.ID == id {
				files[0].NewHash = f.NewHash
			} else {
				files = append(files, f)
			}
		}
	}
	_, err = s.commit(ctx, by, message, "Umbenannt von „"+cur.Path+"“", 0, files)
	return path, err
}

func (s *Service) adjustLinks(ctx context.Context, from, to string) ([]versions.FileChange, error) {
	if s.stale {
		if err := s.syncIndex(ctx); err != nil {
			return nil, err
		}
	}
	ids, err := s.db.LinkingTo(ctx, []string{pages.Base(pages.Key(from))})
	if err != nil {
		return nil, err
	}
	slices.Sort(ids)
	before := s.resolver.Load()
	paths := []string{to}
	for _, f := range s.Versions.Files() {
		if f.Path != from {
			paths = append(paths, f.Path)
		}
	}
	after := pages.NewResolver(paths)
	var out []versions.FileChange
	for _, id := range ids {
		f, ok := s.Versions.File(id)
		if !ok {
			continue
		}
		raw, err := s.Versions.Get(f.Hash)
		if err != nil {
			return nil, err
		}
		next := s.renderer.RewriteLinks(raw, func(target string) (string, bool) {
			if path, ok := before.Resolve(target); !ok || path != from {
				return "", false
			}
			// Wer den Ordner weggelassen hat, bekommt wieder einen Link ohne
			// Ordner, solange er eindeutig bleibt.
			if short := pages.Base(to); pages.Base(target) == target {
				if path, ok := after.Resolve(short); ok && path == to {
					return short, true
				}
			}
			return to, true
		})
		if bytes.Equal(raw, next) {
			continue
		}
		hash, err := s.Versions.Put(next)
		if err != nil {
			return nil, err
		}
		out = append(out, versions.FileChange{ID: id, OldPath: f.Path, OldHash: f.Hash, NewPath: f.Path, NewHash: hash})
	}
	return out, nil
}

// Children liefert alle Seiten in den Unterordnern einer Seite.
func (s *Service) Children(path string) []versions.File {
	prefix := pages.Key(path) + "/"
	var out []versions.File
	for _, f := range s.Versions.Files() {
		if strings.HasPrefix(pages.Key(f.Path), prefix) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b versions.File) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// Delete löscht eine Seite und auf Wunsch die Seiten in ihren Unterordnern.
func (s *Service) Delete(ctx context.Context, by Author, id int64, message string, withChildren bool) (versions.Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.Versions.File(id)
	if !ok {
		return versions.Change{}, UserError("Diese Seite gibt es nicht mehr.")
	}
	list := []versions.File{cur}
	if withChildren {
		list = append(list, s.Children(cur.Path)...)
	}
	files := make([]versions.FileChange, len(list))
	for i, f := range list {
		files[i] = versions.FileChange{ID: f.ID, OldPath: f.Path, OldHash: f.Hash}
	}
	return s.commit(ctx, by, message, "Gelöscht: „"+cur.Path+"“", 0, files)
}

// Revert nimmt eine Änderung zurück. Spätere Änderungen an anderen Stellen
// bleiben erhalten. Geht das nicht vollständig, geschieht nichts.
func (s *Service) Revert(ctx context.Context, by Author, nr int, message string) (versions.Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target, ok := s.Versions.Change(nr)
	if !ok {
		return versions.Change{}, UserError("Diese Änderung gibt es nicht.")
	}
	var files []versions.FileChange
	for _, f := range target.Files {
		undo, err := s.undo(f)
		if err != nil {
			return versions.Change{}, err
		}
		if undo != nil {
			files = append(files, *undo)
		}
	}
	if len(files) == 0 {
		return versions.Change{}, UserError("Diese Änderung ist schon zurückgenommen.")
	}
	leaving := map[string]bool{}
	for _, f := range files {
		leaving[pages.Key(f.OldPath)] = true
	}
	for _, f := range files {
		if other, taken := s.Versions.Find(f.NewPath); f.NewPath != "" && taken && other.ID != f.ID && !leaving[pages.Key(f.NewPath)] {
			return versions.Change{}, UserError("Das geht nicht mehr: Unter dem Namen „" + f.NewPath + "“ gibt es inzwischen eine andere Seite.")
		}
	}
	return s.commit(ctx, by, message, fmt.Sprintf("Änderung %d zurückgenommen: %s", nr, target.Message), nr, files)
}

func (s *Service) undo(f versions.FileChange) (*versions.FileChange, error) {
	cur, exists := s.Versions.File(f.ID)
	later := func(path string) error {
		return UserError("Das geht nicht mehr: „" + path + "“ wurde danach an derselben Stelle geändert, umbenannt oder gelöscht.")
	}
	switch {
	case f.NewPath == "": // war eine Löschung
		if exists {
			return nil, nil
		}
		return &versions.FileChange{ID: f.ID, NewPath: f.OldPath, NewHash: f.OldHash}, nil
	case f.OldPath == "": // war eine neue Seite
		if !exists {
			return nil, nil
		}
		if cur.Path != f.NewPath || cur.Hash != f.NewHash {
			return nil, later(cur.Path)
		}
		return &versions.FileChange{ID: f.ID, OldPath: cur.Path, OldHash: cur.Hash}, nil
	case !exists:
		return nil, later(f.NewPath)
	}
	out := versions.FileChange{ID: f.ID, OldPath: cur.Path, OldHash: cur.Hash, NewPath: cur.Path, NewHash: f.OldHash}
	if f.OldPath != f.NewPath {
		switch cur.Path {
		case f.NewPath:
			out.NewPath = f.OldPath
		case f.OldPath:
		default:
			return nil, later(cur.Path)
		}
	}
	if cur.Hash != f.NewHash {
		var texts [3]string
		for i, h := range []string{f.NewHash, cur.Hash, f.OldHash} {
			raw, err := s.Versions.Get(h)
			if err != nil {
				return nil, err
			}
			texts[i] = string(raw)
		}
		merged, ok := textdiff.Merge(texts[0], texts[1], texts[2])
		if !ok {
			return nil, later(cur.Path)
		}
		hash, err := s.Versions.Put([]byte(merged))
		if err != nil {
			return nil, err
		}
		out.NewHash = hash
	}
	if out.NewPath == out.OldPath && out.NewHash == out.OldHash {
		return nil, nil
	}
	return &out, nil
}

// Deviation ist eine Datei, die nicht dem Versionsspeicher entspricht.
type Deviation struct {
	Kind string // "neu", "geändert" oder "gelöscht"
	Path string
	ID   int64 // 0 bei einer neuen Datei
	Old  string
	New  string
	rel  string
}

// Deviations liefert alle Dateien, die außerhalb des Wikis geändert wurden.
func (s *Service) Deviations() []Deviation { return *s.deviations.Load() }

func (s *Service) findDeviations() {
	var out []Deviation
	seen := map[string]bool{}
	for _, f := range s.Versions.Files() {
		key := pages.Key(f.Path)
		seen[key] = true
		disk, ok := s.copy.files[key]
		switch {
		case !ok:
			out = append(out, Deviation{Kind: "gelöscht", Path: f.Path, ID: f.ID, Old: f.Hash})
		case disk.hash != f.Hash:
			out = append(out, Deviation{Kind: "geändert", Path: f.Path, ID: f.ID, Old: f.Hash, New: disk.hash, rel: disk.rel})
		}
	}
	for key, disk := range s.copy.files {
		if !seen[key] {
			out = append(out, Deviation{Kind: "neu", Path: disk.path, New: disk.hash, rel: disk.rel})
		}
	}
	slices.SortFunc(out, func(a, b Deviation) int { return strings.Compare(a.Path, b.Path) })
	s.deviations.Store(&out)
}

// DiskText liest die abweichende Datei.
func (s *Service) DiskText(d Deviation) (string, error) {
	if d.rel == "" {
		return "", nil
	}
	raw, err := os.ReadFile(s.copy.full(d.rel))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(clean(raw)), err
}

// selected sucht die gewählten Abweichungen. Haben sie sich seit der Anzeige
// verändert, wird nichts getan.
func (s *Service) selected(choice []string) ([]Deviation, error) {
	if err := s.copy.scan(); err != nil {
		return nil, err
	}
	s.findDeviations()
	want := map[string]bool{}
	for _, c := range choice {
		want[c] = true
	}
	var out []Deviation
	for _, d := range s.Deviations() {
		if want[d.Token()] {
			out = append(out, d)
		}
	}
	if len(want) == 0 {
		return nil, UserError("Bitte wähle mindestens eine Datei aus.")
	}
	if len(out) != len(want) {
		return nil, UserError("Die Dateien haben sich inzwischen geändert. Bitte sieh sie dir noch einmal an.")
	}
	return out, nil
}

// Token bezeichnet eine Abweichung genau in dem Zustand, der angezeigt wird.
func (d Deviation) Token() string {
	return versions.Hash([]byte(d.Path + "\x00" + d.Old + "\x00" + d.New))[:32]
}

// Adopt übernimmt Abweichungen als neue Version.
func (s *Service) Adopt(ctx context.Context, by Author, choice []string, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.selected(choice)
	if err != nil {
		return err
	}
	// Eine verschwundene und eine neue Datei mit gleichem Inhalt: umbenannt.
	gone := map[string][]Deviation{}
	fresh := map[string]int{}
	for _, d := range list {
		if d.Kind == "gelöscht" {
			gone[d.Old] = append(gone[d.Old], d)
		} else if d.Kind == "neu" {
			fresh[d.New]++
		}
	}
	renamed := map[int64]bool{}
	var files []versions.FileChange
	for _, d := range list {
		if d.Kind == "gelöscht" {
			continue
		}
		raw, err := os.ReadFile(s.copy.full(d.rel))
		if err != nil {
			return err
		}
		if versions.Hash(raw) != d.New {
			return UserError("Die Dateien haben sich inzwischen geändert. Bitte sieh sie dir noch einmal an.")
		}
		if _, err := s.Versions.Put(raw); err != nil {
			return err
		}
		f := versions.FileChange{ID: d.ID, OldHash: d.Old, NewPath: d.Path, NewHash: d.New}
		if d.Kind == "geändert" {
			f.OldPath = d.Path
		} else if from := gone[d.New]; len(from) == 1 && fresh[d.New] == 1 {
			f.ID, f.OldPath, f.OldHash = from[0].ID, from[0].Path, from[0].Old
			renamed[f.ID] = true
		}
		files = append(files, f)
	}
	for _, d := range list {
		if d.Kind == "gelöscht" && !renamed[d.ID] {
			files = append(files, versions.FileChange{ID: d.ID, OldPath: d.Path, OldHash: d.Old})
		}
	}
	_, err = s.commit(ctx, by, message, "Außerhalb des Wikis geändert", 0, files)
	return err
}

// Discard stellt den Stand des Versionsspeichers wieder her. Die
// abweichenden Dateien wandern in den Papierkorb.
func (s *Service) Discard(choice []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.selected(choice)
	if err != nil {
		return err
	}
	stamp := time.Now().In(s.cfg.Location()).Format("2006-01-02_150405.000")
	for _, d := range list {
		if d.rel != "" {
			if err := s.copy.discard(d.rel, stamp); err != nil {
				return err
			}
			delete(s.copy.files, pages.Key(d.Path))
		}
		if d.ID != 0 {
			if err := s.copy.settle(s.Versions, d.ID, nil, nil); err != nil {
				return err
			}
		}
	}
	s.findDeviations()
	return nil
}
