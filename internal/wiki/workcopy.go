package wiki

import (
	"errors"
	"fmt"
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

// MaxFileSize ist die größte erlaubte Seite.
const MaxFileSize = 5 << 20

// Eine eben erst geschriebene Datei kann sich ohne neuen Zeitstempel noch
// einmal ändern. Ihre Prüfsumme wird deshalb nicht gemerkt.
const settleTime = 2 * time.Second

// workCopy sind die lesbaren Markdown-Dateien. Maßgeblich ist der
// Versionsspeicher, sie zeigen nur dessen aktuellen Stand. Was jemand
// außerhalb des Wikis geändert hat, wird hier nie überschrieben.
type workCopy struct {
	dir    string // Ordner mit den Seiten
	trash  string // hierhin wandern verworfene Dateien
	marker string // Nummer der letzten Änderung, die hier angekommen ist
	files  map[string]diskFile
	warned map[string]bool
	step   func(string)
}

type diskFile struct {
	rel, path, hash string
	size, time      int64
}

func (w *workCopy) full(rel string) string { return filepath.Join(w.dir, filepath.FromSlash(rel)) }

// scan bringt files auf den Stand der Festplatte. Gelesen werden nur
// Dateien, deren Größe oder Zeit sich geändert hat.
func (w *workCopy) scan() error {
	found := map[string]diskFile{}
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
		if info.Size() > MaxFileSize {
			w.warn(rel, "Datei ist größer als 5 MB und wird übergangen")
			return nil
		}
		path := pages.Clean(strings.ToValidUTF8(strings.TrimSuffix(rel, ext), "\uFFFD"))
		if path == "" || path == "-" {
			w.warn(rel, "Datei hat keinen brauchbaren Namen und wird übergangen")
			return nil
		}
		key := pages.Key(path)
		if first, ok := found[key]; ok {
			w.warn(rel, "Es gibt diese Seite schon in anderer Schreibweise: "+first.rel)
			return nil
		}
		f := diskFile{rel: rel, path: path, size: info.Size(), time: info.ModTime().UnixNano()}
		if old, ok := w.files[key]; ok && old.rel == rel && old.size == f.size && old.time == f.time {
			f.hash = old.hash
		} else {
			raw, err := os.ReadFile(full)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			f.hash = versions.Hash(raw)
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

// diskHash liest die Datei zu einem Pfad frisch von der Festplatte.
// Fehlt sie, ist die Prüfsumme leer.
func (w *workCopy) diskHash(path string) (rel, hash string, err error) {
	rel = path + ".md"
	if f, ok := w.files[pages.Key(path)]; ok {
		rel = f.rel
	}
	raw, err := os.ReadFile(w.full(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return rel, "", nil
	}
	if err != nil {
		return rel, "", err
	}
	return rel, versions.Hash(raw), nil
}

// settle bringt die Datei einer Seite auf den Stand des Versionsspeichers.
// Überschrieben und gelöscht wird nur, was als frühere Fassung bekannt ist.
func (w *workCopy) settle(store *versions.Store, id int64, known, oldPaths map[string]bool) error {
	cur, exists := store.File(id)
	for old := range oldPaths {
		if exists && pages.Key(old) == pages.Key(cur.Path) {
			continue
		}
		if _, used := store.Find(old); used {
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
			delete(w.files, pages.Key(old))
		}
	}
	if !exists {
		return nil
	}
	rel, hash, err := w.diskHash(cur.Path)
	if err != nil {
		return err
	}
	if hash != "" && hash != cur.Hash && !known[hash] {
		return nil // außerhalb geändert, das entscheidet ein Mensch
	}
	want := cur.Path + ".md"
	if hash != "" && rel != want && len(oldPaths) > 0 {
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
		content, err := store.Get(cur.Hash)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(w.full(rel)), 0o755); err != nil {
			return err
		}
		w.step("datei schreiben")
		if err := versions.WriteFile(w.full(rel), content, w.step); err != nil {
			return err
		}
	}
	w.files[pages.Key(cur.Path)] = diskFile{rel: rel, path: cur.Path, hash: cur.Hash}
	return nil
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
	type trace struct{ known, paths map[string]bool }
	touched := map[int64]*trace{}
	var order []int64
	for nr := from + 1; nr <= head; nr++ {
		c, _ := store.Change(nr)
		for _, f := range c.Files {
			t := touched[f.ID]
			if t == nil {
				t = &trace{map[string]bool{}, map[string]bool{}}
				touched[f.ID] = t
				order = append(order, f.ID)
			}
			for _, h := range []string{f.OldHash, f.NewHash} {
				if h != "" {
					t.known[h] = true
				}
			}
			for _, p := range []string{f.OldPath, f.NewPath} {
				if cur, ok := store.File(f.ID); p != "" && (!ok || cur.Path != p) {
					t.paths[p] = true
				}
			}
		}
	}
	for _, id := range order {
		if err := w.settle(store, id, touched[id].known, touched[id].paths); err != nil {
			return fmt.Errorf("markdown-dateien schreiben: %w", err)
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
