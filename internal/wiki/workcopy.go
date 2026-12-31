package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
)

// MaxFileSize ist die größte erlaubte Seite. Für Anhänge gilt eine Einstellung.
const MaxFileSize = 5 << 20

// Eine eben erst geschriebene Datei kann sich ohne neuen Zeitstempel noch
// einmal ändern. Ihre Prüfsumme wird deshalb nicht gemerkt.
const settleTime = 2 * time.Second

// workCopy sind die lesbaren Markdown-Dateien und Anhänge. Maßgeblich ist der
// Versionsspeicher, sie zeigen nur dessen aktuellen Stand. Was jemand
// außerhalb des Wikis geändert hat, wird hier nie überschrieben.
type workCopy struct {
	dir    string              // Ordner mit den Seiten
	trash  string              // hierhin wandern verworfene Dateien
	marker string              // Nummer der letzten Änderung, die hier angekommen ist
	files  map[string]diskFile // nach der Vergleichsform von rel
	warned map[string]bool
	step   func(string)
}

// diskFile ist eine Seite oder ein Anhang. Anhänge liegen neben der Datei
// ihrer Seite in einem Ordner, etwa „Ada.dateien/bild.png“ neben „Ada.md“.
type diskFile struct {
	rel, hash  string
	path       string // Name der Seite
	name       string // Name des Anhangs, bei Seiten leer
	size, time int64
}

// place nennt die Datei zu einem Eintrag im Versionsspeicher. Sie ist leer,
// wenn eine andere Seite den Namen einer gelöschten übernommen hat.
func place(store *versions.Store, f versions.File) string {
	if f.Owner == 0 {
		return f.Path + ".md"
	}
	page, _ := store.PagePath(f.Owner)
	if id, _ := store.FindDeleted(page); id != f.Owner {
		return ""
	}
	return page + pages.FilesSuffix + "/" + f.Path
}

func (w *workCopy) full(rel string) string { return filepath.Join(w.dir, filepath.FromSlash(rel)) }

// scan bringt files auf den Stand der Festplatte. Gelesen werden nur
// Dateien, deren Größe oder Zeit sich geändert hat.
func (w *workCopy) scan(store *versions.Store) error {
	found := map[string]diskFile{}
	// Anhänge können groß sein. Stimmen nach einem Neustart Größe und Zeit mit
	// der letzten Änderung überein, müssen sie nicht gelesen werden.
	trusted := map[string]diskFile{}
	if len(w.files) == 0 {
		for _, f := range store.AllAttachments() {
			if rel := place(store, f); rel != "" {
				c, _ := store.Change(f.Nr)
				trusted[pages.Key(rel)] = diskFile{rel: rel, hash: f.Hash, size: f.Size, time: c.Time.UnixNano()}
			}
		}
	}
	err := filepath.WalkDir(w.dir, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && full != w.dir {
				return nil // während des Lesens gelöscht
			}
			return err
		}
		if full == w.dir {
			return nil
		}
		rel, err := filepath.Rel(w.dir, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(d.Name(), ".") || rel == "-" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() && strings.HasSuffix(strings.ToLower(filepath.ToSlash(filepath.Dir(full))), pages.FilesSuffix) {
			w.warn(rel, "In Ordnern mit Anhängen gelten keine Unterordner")
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		f := diskFile{rel: rel}
		if folder := pages.Folder(rel); strings.HasSuffix(strings.ToLower(folder), pages.FilesSuffix) {
			f.name = pages.Clean(strings.ToValidUTF8(d.Name(), "\uFFFD"))
			f.path = pages.Clean(strings.ToValidUTF8(folder[:len(folder)-len(pages.FilesSuffix)], "\uFFFD"))
			if clean, err := pages.SanitizeFile(f.name); err != nil || clean != f.name || f.path == "" {
				w.warn(rel, "Datei hat keinen Namen, der für Anhänge erlaubt ist, und wird übergangen")
				return nil
			}
		} else {
			ext := filepath.Ext(rel)
			if !strings.EqualFold(ext, ".md") {
				return nil
			}
			f.path = pages.Clean(strings.ToValidUTF8(strings.TrimSuffix(rel, ext), "\uFFFD"))
			if f.path == "" || f.path == "-" {
				w.warn(rel, "Datei hat keinen brauchbaren Namen und wird übergangen")
				return nil
			}
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		f.size, f.time = info.Size(), info.ModTime().UnixNano()
		if f.name == "" && f.size > MaxFileSize {
			w.warn(rel, "Datei ist größer als 5 MB und wird übergangen")
			return nil
		}
		key := pages.Key(rel)
		if first, ok := found[key]; ok {
			w.warn(rel, "Es gibt diese Datei schon in anderer Schreibweise: "+first.rel)
			return nil
		}
		old, ok := w.files[key]
		if !ok {
			old, ok = trusted[key]
		}
		if ok && old.rel == rel && old.size == f.size && old.time == f.time {
			f.hash = old.hash
		} else {
			f.hash, err = hashFile(full)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if age := time.Since(info.ModTime()); age >= 0 && age < settleTime {
				f.time = 0
			}
		}
		found[key] = f
		return nil
	})
	if err == nil {
		w.files = found
	}
	return err
}

func (w *workCopy) warn(file, msg string) {
	if !w.warned[file+msg] {
		w.warned[file+msg] = true
		slog.Warn(msg, "datei", file)
	}
}

func hashFile(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// diskHash liest eine Datei frisch von der Festplatte. Fehlt sie, ist die
// Prüfsumme leer. rel kommt in der Schreibweise der Festplatte zurück.
func (w *workCopy) diskHash(want string) (rel, hash string, err error) {
	rel = want
	if f, ok := w.files[pages.Key(want)]; ok {
		rel = f.rel
	}
	hash, err = hashFile(w.full(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return rel, "", nil
	}
	return rel, hash, err
}

// settle bringt eine Datei auf den Stand des Versionsspeichers. before nennt
// die Orte, an denen sie früher lag. Überschrieben und gelöscht wird nur, was
// als frühere Fassung bekannt ist. used sind alle Orte, die gerade gelten.
func (w *workCopy) settle(store *versions.Store, id int64, known, before, used map[string]bool) error {
	cur, exists := store.File(id)
	want := ""
	if exists {
		want = place(store, cur)
	}
	for old := range before {
		key := pages.Key(old)
		if key == pages.Key(want) || used[key] {
			continue
		}
		rel, hash, err := w.diskHash(old)
		if err != nil {
			return err
		}
		if hash != "" && known[hash] {
			w.step("datei löschen")
			if err := w.remove(rel); err != nil {
				return err
			}
			delete(w.files, key)
		}
	}
	if want == "" {
		return nil
	}
	rel, hash, err := w.diskHash(want)
	if err != nil {
		return err
	}
	if hash != "" && hash != cur.Hash && !known[hash] {
		return nil // außerhalb geändert, das entscheidet ein Mensch
	}
	if hash != "" && rel != want && len(before) > 0 {
		// Nur die Schreibweise ändert sich. Unter Windows und macOS ist das
		// dieselbe Datei, deshalb umbenennen statt neu schreiben und löschen.
		if err := os.MkdirAll(filepath.Dir(w.full(want)), 0o755); err != nil {
			return err
		}
		w.step("datei umbenennen")
		if err := os.Rename(w.full(rel), w.full(want)); err != nil {
			return err
		}
		w.prune(filepath.Dir(w.full(rel)))
		rel = want
	}
	if hash != cur.Hash {
		if err := os.MkdirAll(filepath.Dir(w.full(rel)), 0o755); err != nil {
			return err
		}
		w.step("datei schreiben")
		if err := w.export(store, cur, w.full(rel)); err != nil {
			return err
		}
	}
	f := diskFile{rel: rel, path: cur.Path, hash: cur.Hash}
	if cur.Owner != 0 {
		f.path, _ = store.PagePath(cur.Owner)
		f.name = cur.Path
	}
	w.files[pages.Key(rel)] = f
	return nil
}

func (w *workCopy) export(store *versions.Store, f versions.File, target string) error {
	if f.Owner == 0 {
		content, err := store.Get(f.Hash)
		if err != nil {
			return err
		}
		return versions.WriteFile(target, content, w.step)
	}
	if err := versions.CopyFile(store.RawName(f.Hash), target, w.step); err != nil {
		return err
	}
	c, _ := store.Change(f.Nr)
	return os.Chtimes(target, c.Time, c.Time) // daran erkennt scan sie wieder
}

func (w *workCopy) remove(rel string) error {
	if err := os.Remove(w.full(rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	w.prune(filepath.Dir(w.full(rel)))
	return nil
}

// prune löscht leere Ordner. Ein Ordner mit Inhalt lässt sich so nicht löschen.
func (w *workCopy) prune(dir string) {
	for dir != w.dir && strings.HasPrefix(dir, w.dir) && os.Remove(dir) == nil {
		dir = filepath.Dir(dir)
	}
}

// catchUp überträgt alle Änderungen seit der zuletzt vermerkten.
func (w *workCopy) catchUp(store *versions.Store) error {
	from, err := w.readMarker()
	if err != nil {
		return err
	}
	head := store.Head()
	if from == head {
		return nil
	}
	if from > head {
		// Der Versionsspeicher ist älter als die Dateien, etwa nach dem
		// Zurückspielen einer Sicherung. Dann entscheidet ein Mensch.
		return w.writeMarker(head)
	}
	// Alle Fassungen und Namen, die eine berührte Datei seitdem hatte.
	// Jede Fassung in known liegt im Versionsspeicher, Überschreiben verliert
	// also nichts.
	known := map[string]bool{}
	type trace struct {
		id    int64
		names map[string]bool
	}
	touched := map[int64]*trace{}
	var order []*trace
	touch := func(id int64) *trace {
		t := touched[id]
		if t == nil {
			t = &trace{id, map[string]bool{}}
			touched[id] = t
			order = append(order, t)
		}
		return t
	}
	owners := map[int64]int64{} // Anhang -> Seite
	for nr := from + 1; nr <= head; nr++ {
		c, _ := store.Change(nr)
		for _, f := range c.Files {
			t := touch(f.ID)
			owners[f.ID] = f.Owner
			for _, h := range []string{f.OldHash, f.NewHash} {
				if h != "" {
					known[h] = true
				}
			}
			for _, p := range []string{f.OldPath, f.NewPath} {
				if p != "" {
					t.names[p] = true
				}
			}
			if f.Owner == 0 && f.OldPath != f.NewPath { // die Anhänge ziehen mit
				for _, a := range store.Attachments(f.ID) {
					t := touch(a.ID)
					owners[a.ID] = f.ID
					known[a.Hash], t.names[a.Path] = true, true
				}
			}
		}
	}
	used := map[string]bool{}
	for _, list := range [][]versions.File{store.Files(), store.AllAttachments()} {
		for _, f := range list {
			if rel := place(store, f); rel != "" {
				used[pages.Key(rel)] = true
			}
		}
	}
	for _, t := range order {
		before := map[string]bool{}
		current := ""
		if cur, ok := store.File(t.id); ok {
			current = place(store, cur)
		}
		add := func(rel string) {
			if rel != current {
				before[rel] = true
			}
		}
		owner := owners[t.id]
		for name := range t.names {
			if owner == 0 {
				add(name + ".md")
				continue
			}
			page, _ := store.PagePath(owner)
			add(page + pages.FilesSuffix + "/" + name)
			if o := touched[owner]; o != nil {
				for page := range o.names {
					add(page + pages.FilesSuffix + "/" + name)
				}
			}
		}
		if err := w.settle(store, t.id, known, before, used); err != nil {
			return fmt.Errorf("dateien schreiben: %w", err)
		}
	}
	return w.writeMarker(head)
}

func (w *workCopy) readMarker() (int, error) {
	raw, err := os.ReadFile(w.marker)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	nr, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || nr < 0 {
		return 0, fmt.Errorf("%s: keine Zahl", w.marker)
	}
	return nr, nil
}

func (w *workCopy) writeMarker(nr int) error {
	w.step("vermerk")
	return versions.WriteFile(w.marker, []byte(strconv.Itoa(nr)+"\n"), w.step)
}

// discard legt eine Datei in den Papierkorb statt sie zu löschen.
func (w *workCopy) discard(rel, stamp string) error {
	target := filepath.Join(w.trash, stamp, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.Rename(w.full(rel), target); err != nil {
		return err
	}
	w.prune(filepath.Dir(w.full(rel)))
	return nil
}
