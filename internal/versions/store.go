// Package versions ist die eigene Versionsverwaltung des Wikis.
//
// Zwei Dinge liegen auf der Festplatte:
//
//	inhalte/ab/abcd…       jede Fassung einer Datei, komprimiert, benannt
//	                       nach der Prüfsumme ihres Inhalts
//	protokoll/000001.log   das Änderungsprotokoll, eine Zeile je Änderung
//
// Eine Änderung gilt genau dann, wenn ihre Zeile vollständig im Protokoll
// steht. Jede Zeile beginnt mit ihrer Prüfsumme und nennt die der vorigen.
// Bestehende Zeilen und Inhalte werden nie verändert.
package versions

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

const changesPerFile = 1000

// ErrDamaged meldet ein beschädigtes Protokoll oder einen beschädigten Inhalt.
var ErrDamaged = errors.New("versionsspeicher beschädigt")

// FileChange beschreibt, was eine Änderung mit einer Seite macht. Fehlt der
// alte Pfad, ist die Seite neu. Fehlt der neue Pfad, wurde sie gelöscht.
type FileChange struct {
	ID      int64  `json:"id"`
	OldPath string `json:"alter_pfad,omitempty"`
	NewPath string `json:"pfad,omitempty"`
	OldHash string `json:"alter_inhalt,omitempty"`
	NewHash string `json:"inhalt,omitempty"`
}

// Change ist eine gespeicherte Änderung.
type Change struct {
	Nr      int          `json:"nr"`
	Time    time.Time    `json:"zeit"`
	Author  string       `json:"autor"`
	User    int64        `json:"konto,omitempty"` // 0, wenn kein Konto beteiligt war
	Message string       `json:"nachricht"`
	Reverts int          `json:"nimmt_zurueck,omitempty"`
	Prev    string       `json:"vorige"`
	Files   []FileChange `json:"dateien"`
}

// File ist der aktuelle Stand einer Seite.
type File struct {
	ID   int64
	Path string
	Hash string
	Nr   int // letzte Änderung
}

// Store darf von mehreren Vorgängen gleichzeitig benutzt werden.
type Store struct {
	dir      string
	blobs    string // Ordner der Inhalte
	readOnly bool
	lock     *os.File // solange offen, ist der Speicher gesperrt

	mu      sync.RWMutex
	log     *os.File
	logSize int64
	broken  error // nach einem Schreibfehler, der sich nicht aufräumen ließ
	last    string
	nextID  int64
	changes []Change
	files   map[int64]File
	byKey   map[string]int64
	history map[int64][]int // Nummern der Änderungen je Seite, aufsteigend
	lastKey map[string]int64

	// Step wird in Tests vor jedem Schritt aufgerufen, um Abbrüche nachzustellen.
	Step func(name string)
	// Discarded nennt die Datei mit einer unvollständigen letzten Zeile, die
	// beim Öffnen beiseitegelegt wurde.
	Discarded string
}

// Open liest das Protokoll, prüft es vollständig und sperrt den Speicher für
// andere Programme.
func Open(dir string) (*Store, error) { return open(dir, filepath.Join(dir, "inhalte"), false) }

// OpenReadOnly öffnet den Speicher nur zum Lesen, auch neben einem laufenden
// Wiki.
func OpenReadOnly(dir string) (*Store, error) { return OpenCopy(dir, filepath.Join(dir, "inhalte")) }

// OpenCopy öffnet eine mit CopyTo angelegte Kopie nur zum Lesen.
func OpenCopy(dir, blobs string) (*Store, error) { return open(dir, blobs, true) }

func open(dir, blobs string, readOnly bool) (_ *Store, err error) {
	s := &Store{
		dir: dir, blobs: blobs, nextID: 1, readOnly: readOnly,
		files: map[int64]File{}, byKey: map[string]int64{}, history: map[int64][]int{}, lastKey: map[string]int64{},
	}
	if readOnly {
		s.broken = errors.New("versionsspeicher ist nur zum Lesen geöffnet")
	} else {
		if s.lock, err = Lock(dir); err != nil {
			return nil, err
		}
		defer func() {
			if err != nil {
				_ = s.lock.Close()
			}
		}()
	}
	names, err := filepath.Glob(filepath.Join(dir, "protokoll", "*.log"))
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	for i, name := range names {
		if name != s.logName(i) {
			return nil, fmt.Errorf("%w: %s fehlt", ErrDamaged, s.logName(i))
		}
		if err := s.readLog(name, i == len(names)-1); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Lock legt den Speicher an, falls er fehlt, und sperrt ihn, bis die
// zurückgegebene Datei geschlossen wird.
func Lock(dir string) (*os.File, error) {
	for _, d := range []string{"inhalte", "protokoll"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(filepath.Join(dir, "sperre"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := lock(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// Close schließt das Protokoll.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broken = errors.New("versionsspeicher ist geschlossen")
	if s.lock != nil {
		defer s.lock.Close()
	}
	if s.log == nil {
		return nil
	}
	err := s.log.Close()
	s.log = nil
	return err
}

func (s *Store) logName(i int) string {
	return filepath.Join(s.dir, "protokoll", fmt.Sprintf("%06d.log", i+1))
}

func (s *Store) readLog(name string, newest bool) error {
	raw, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	for pos := 0; pos < len(raw); {
		line, rest, complete := bytes.Cut(raw[pos:], []byte("\n"))
		c, sum, err := parseLine(line)
		if err == nil && !complete {
			err = errors.New("zeile unvollständig")
		}
		if err != nil {
			// Nur die allerletzte Zeile kann von einem Abbruch stammen.
			if newest && len(rest) == 0 {
				if s.readOnly {
					return nil
				}
				return s.dropTail(name, raw[pos:], int64(pos))
			}
			return fmt.Errorf("%w: %s nach Änderung %d: %w", ErrDamaged, name, len(s.changes), err)
		}
		if c.Nr != len(s.changes)+1 || c.Prev != s.last {
			return fmt.Errorf("%w: %s: Änderung %d schließt nicht an die vorige an", ErrDamaged, name, c.Nr)
		}
		if err := s.check(c.Files); err != nil {
			return fmt.Errorf("%w: Änderung %d: %w", ErrDamaged, c.Nr, err)
		}
		s.apply(c, sum)
		pos += len(line) + 1
	}
	return nil
}

func parseLine(line []byte) (c Change, sum string, err error) {
	want, body, ok := bytes.Cut(line, []byte(" "))
	if !ok {
		return c, "", errors.New("zeile unvollständig")
	}
	if sum = checksum(body); sum != string(want) {
		return c, "", errors.New("prüfsumme stimmt nicht")
	}
	return c, sum, json.Unmarshal(body, &c)
}

// dropTail entfernt eine angefangene Zeile. Sie wird aufgehoben, falls sie
// doch einmal jemand ansehen möchte.
func (s *Store) dropTail(name string, tail []byte, keep int64) error {
	s.Discarded = fmt.Sprintf("%s.abgebrochen-%d", name, time.Now().UnixNano())
	if err := os.WriteFile(s.Discarded, tail, 0o644); err != nil {
		return err
	}
	f, err := os.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Truncate(keep), f.Sync(), f.Close())
}

func checksum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Hash ist die Prüfsumme, unter der ein Inhalt abgelegt wird.
func Hash(content []byte) string { return checksum(content) }

func (s *Store) step(name string) {
	if s.Step != nil {
		s.Step(name)
	}
}

func (s *Store) blobName(hash string) string {
	return filepath.Join(s.blobs, hash[:2], hash)
}

// Put legt einen Inhalt ab. Sichtbar wird er erst durch Commit.
func (s *Store) Put(content []byte) (string, error) {
	hash := Hash(content)
	name := s.blobName(hash)
	if _, err := os.Stat(name); err == nil {
		return hash, nil
	}
	s.step("inhalt")
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if _, err := z.Write(content); err != nil {
		return "", err
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return "", err
	}
	return hash, WriteFile(name, buf.Bytes(), s.Step)
}

// WriteFile schreibt eine Datei so, dass sie nach einem Abbruch entweder
// ganz oder gar nicht da ist.
func WriteFile(name string, content []byte, step func(string)) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".neu-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(content)
	err = errors.Join(err, f.Chmod(0o644), f.Sync(), f.Close())
	if err == nil {
		if step != nil {
			step("umbenennen")
		}
		err = os.Rename(tmp, name)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	syncDir(filepath.Dir(name))
	return nil
}

// syncDir sichert den Verzeichniseintrag. Nicht jedes Dateisystem kann das,
// deshalb ist ein Fehler hier kein Grund zum Abbruch.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// Get liest einen Inhalt und prüft ihn.
func (s *Store) Get(hash string) ([]byte, error) {
	if len(hash) != 64 {
		return nil, fmt.Errorf("%w: ungültige Kennung %q", ErrDamaged, hash)
	}
	f, err := os.Open(s.blobName(hash))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: Inhalt %s fehlt", ErrDamaged, hash)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return nil, fmt.Errorf("%w: Inhalt %s: %w", ErrDamaged, hash, err)
	}
	content, err := io.ReadAll(z)
	if err != nil || Hash(content) != hash {
		return nil, fmt.Errorf("%w: Inhalt %s ist verändert", ErrDamaged, hash)
	}
	return content, nil
}

// Commit schreibt eine Änderung ins Protokoll. Nummer, Zeit und die Nummern
// neuer Seiten vergibt der Speicher. Passt die Änderung nicht zum aktuellen
// Stand, geschieht nichts.
func (s *Store) Commit(c Change) (Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken != nil {
		return c, s.broken
	}
	if len(c.Files) == 0 {
		return c, errors.New("änderung ohne Seiten")
	}
	c.Nr = len(s.changes) + 1
	c.Time = time.Now().UTC().Truncate(time.Millisecond)
	c.Prev = s.last
	c.Files = slices.Clone(c.Files)
	next := s.nextID
	for i := range c.Files {
		if c.Files[i].ID == 0 {
			c.Files[i].ID = next
			next++
		}
	}
	if err := s.check(c.Files); err != nil {
		return c, err
	}
	for _, f := range c.Files {
		if f.NewHash != "" {
			if _, err := os.Stat(s.blobName(f.NewHash)); err != nil {
				return c, fmt.Errorf("inhalt nicht abgelegt: %w", err)
			}
		}
	}
	body, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	sum := checksum(body)
	if err := s.append([]byte(sum + " " + string(body) + "\n")); err != nil {
		return c, err
	}
	s.apply(c, sum)
	return c, nil
}

func (s *Store) append(line []byte) error {
	if s.log == nil || len(s.changes)%changesPerFile == 0 {
		name := s.logName(len(s.changes) / changesPerFile)
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		size, err := f.Seek(0, io.SeekEnd)
		if err != nil {
			_ = f.Close()
			return err
		}
		if s.log != nil {
			_ = s.log.Close()
		}
		s.log, s.logSize = f, size
		syncDir(filepath.Dir(name))
	}
	s.step("protokoll")
	_, err := s.log.Write(line)
	if err == nil {
		s.step("protokoll sichern")
		err = s.log.Sync()
	}
	if err != nil {
		// Der Aufrufer meldet einen Fehler, also darf die Zeile nicht bleiben.
		if undo := errors.Join(s.log.Truncate(s.logSize), s.log.Sync()); undo != nil {
			s.broken = fmt.Errorf("versionsspeicher gesperrt, bitte das Wiki neu starten: %w", undo)
		}
		return fmt.Errorf("protokoll schreiben: %w", err)
	}
	s.logSize += int64(len(line))
	return nil
}

// check prüft, ob eine Änderung zum aktuellen Stand passt.
func (s *Store) check(files []FileChange) error {
	seen := map[int64]bool{}
	taken := map[string]int64{}
	leaving := map[string]bool{}
	for _, f := range files {
		if f.ID <= 0 || seen[f.ID] {
			return fmt.Errorf("seite %d kommt doppelt vor", f.ID)
		}
		seen[f.ID] = true
		cur, exists := s.files[f.ID]
		if exists != (f.OldPath != "") || cur.Path != f.OldPath || cur.Hash != f.OldHash {
			return fmt.Errorf("seite %d ist nicht auf dem erwarteten Stand", f.ID)
		}
		if (f.NewPath == "") != (f.NewHash == "") || (f.OldPath == "" && f.NewPath == "") {
			return fmt.Errorf("angaben zu Seite %d sind unvollständig", f.ID)
		}
		if exists {
			leaving[pages.Key(cur.Path)] = true
		}
	}
	for _, f := range files {
		if f.NewPath == "" {
			continue
		}
		key := pages.Key(f.NewPath)
		_, used := s.byKey[key]
		if _, twice := taken[key]; twice || used && !leaving[key] {
			return fmt.Errorf("der Name %q ist vergeben", f.NewPath)
		}
		taken[key] = f.ID
	}
	return nil
}

func (s *Store) apply(c Change, sum string) {
	for _, f := range c.Files {
		if f.OldPath != "" {
			delete(s.byKey, pages.Key(f.OldPath))
		}
	}
	for _, f := range c.Files {
		if f.NewPath != "" {
			s.files[f.ID] = File{f.ID, f.NewPath, f.NewHash, c.Nr}
			s.byKey[pages.Key(f.NewPath)] = f.ID
			s.lastKey[pages.Key(f.NewPath)] = f.ID
		} else {
			delete(s.files, f.ID)
		}
		s.history[f.ID] = append(s.history[f.ID], c.Nr)
		s.nextID = max(s.nextID, f.ID+1)
	}
	s.changes = append(s.changes, c)
	s.last = sum
}

// Head ist die Nummer der neuesten Änderung.
func (s *Store) Head() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.changes)
}

// Change liefert eine Änderung.
func (s *Store) Change(nr int) (Change, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if nr < 1 || nr > len(s.changes) {
		return Change{}, false
	}
	return s.changes[nr-1], true
}

// LastUser ist die höchste Kontonummer im Protokoll. Neue Konten müssen
// darüber liegen, sonst bekämen sie fremde Änderungen zugeschrieben.
func (s *Store) LastUser() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var last int64
	for _, c := range s.changes {
		last = max(last, c.User)
	}
	return last
}

// File liefert den aktuellen Stand einer Seite.
func (s *Store) File(id int64) (File, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f, ok := s.files[id]
	return f, ok
}

// Find sucht eine vorhandene Seite nach ihrem Pfad.
func (s *Store) Find(path string) (File, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f, ok := s.files[s.byKey[pages.Key(path)]]
	return f, ok
}

// FindDeleted nennt die Seite, die zuletzt unter diesem Pfad lag, auch wenn
// es sie dort nicht mehr gibt.
func (s *Store) FindDeleted(path string) (id int64, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok = s.lastKey[pages.Key(path)]
	return id, ok
}

// Files liefert alle vorhandenen Seiten.
func (s *Store) Files() []File {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]File, 0, len(s.files))
	for _, f := range s.files {
		out = append(out, f)
	}
	return out
}

// History liefert die Nummern aller Änderungen an einer Seite, aufsteigend.
func (s *Store) History(id int64) []int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.history[id])
}

// At liefert, was die Änderung nr mit der Seite gemacht hat.
func (s *Store) At(id int64, nr int) (Change, FileChange, bool) {
	c, ok := s.Change(nr)
	if ok {
		for _, f := range c.Files {
			if f.ID == id {
				return c, f, true
			}
		}
	}
	return c, FileChange{}, false
}

// Verify liest alle Inhalte, die im Protokoll vorkommen.
func (s *Store) Verify() (checked int, err error) {
	s.mu.RLock()
	changes := s.changes
	s.mu.RUnlock()
	seen := map[string]bool{}
	var errs []error
	for _, c := range changes {
		for _, f := range c.Files {
			if f.NewHash == "" || seen[f.NewHash] {
				continue
			}
			seen[f.NewHash] = true
			if _, err := s.Get(f.NewHash); err != nil {
				errs = append(errs, fmt.Errorf("änderung %d, %s: %w", c.Nr, f.NewPath, err))
			}
		}
	}
	return len(seen), errors.Join(errs...)
}

// CopyTo legt eine geprüfte Kopie des Speichers an. Das Protokoll kommt nach
// dir, die Inhalte nach blobs. Dort schon vorhandene, unbeschädigte Inhalte
// bleiben liegen, deshalb können sich viele Kopien einen Ordner teilen.
func (s *Store) CopyTo(dir, blobs string) (changes, contents int, err error) {
	s.mu.RLock()
	list := s.changes
	s.mu.RUnlock()

	logs := filepath.Join(dir, "protokoll")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return 0, 0, err
	}
	// Bestehende Zeilen ändern sich nie. Übernommen werden genau so viele, wie
	// die Kopie Änderungen enthalten soll.
	for from := 0; from < len(list); from += changesPerFile {
		want := min(changesPerFile, len(list)-from)
		name := s.logName(from / changesPerFile)
		raw, err := os.ReadFile(name)
		if err != nil {
			return 0, 0, err
		}
		end := 0
		for range want {
			i := bytes.IndexByte(raw[end:], '\n')
			if i < 0 {
				return 0, 0, fmt.Errorf("%w: in %s fehlen Zeilen", ErrDamaged, name)
			}
			end += i + 1
		}
		if err := WriteFile(filepath.Join(logs, filepath.Base(name)), raw[:end], nil); err != nil {
			return 0, 0, err
		}
	}
	copied := &Store{dir: dir, blobs: blobs}
	seen := map[string]bool{}
	for _, c := range list {
		for _, f := range c.Files {
			if f.NewHash == "" || seen[f.NewHash] {
				continue
			}
			seen[f.NewHash] = true
			if _, err := copied.Get(f.NewHash); err == nil {
				continue
			}
			if _, err := s.Get(f.NewHash); err != nil {
				return 0, 0, err
			}
			raw, err := os.ReadFile(s.blobName(f.NewHash))
			if err != nil {
				return 0, 0, err
			}
			target := copied.blobName(f.NewHash)
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return 0, 0, err
			}
			if err := WriteFile(target, raw, nil); err != nil {
				return 0, 0, err
			}
		}
	}
	return len(list), len(seen), nil
}
