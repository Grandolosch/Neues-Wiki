package versions

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func mustOpen(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func put(t *testing.T, s *Store, text string) string {
	t.Helper()
	h, err := s.Put([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func commit(t *testing.T, s *Store, files ...FileChange) Change {
	t.Helper()
	c, err := s.Commit(Change{Author: "Test", Files: files})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLifecycle(t *testing.T) {
	dir := t.TempDir()
	s := mustOpen(t, dir)
	one, two := put(t, s, "eins"), put(t, s, "zwei")
	id := commit(t, s, FileChange{NewPath: "A", NewHash: one}).Files[0].ID
	commit(t, s, FileChange{ID: id, OldPath: "A", OldHash: one, NewPath: "B", NewHash: two})
	bad := []FileChange{
		{ID: id, OldPath: "A", OldHash: one, NewPath: "A", NewHash: two}, // veralteter Stand
		{NewPath: "b", NewHash: one},                                     // Name vergeben
		{NewPath: "C", NewHash: Hash([]byte("nie abgelegt"))},
	}
	for _, f := range bad {
		if _, err := s.Commit(Change{Files: []FileChange{f}}); err == nil {
			t.Errorf("angenommen: %+v", f)
		}
	}
	commit(t, s, FileChange{ID: id, OldPath: "B", OldHash: two})
	if next := commit(t, s, FileChange{NewPath: "B", NewHash: one}).Files[0].ID; next == id {
		t.Error("Nummer einer gelöschten Seite neu vergeben")
	}
	_ = s.Close()
	s = mustOpen(t, dir)
	if f, ok := s.Find("b"); !ok || f.Hash != one || s.Head() != 4 || len(s.History(id)) != 3 {
		t.Errorf("nach dem Öffnen: %+v, %d", f, s.Head())
	}
	if _, err := Open(dir); err == nil {
		t.Error("zweimal zum Schreiben geöffnet")
	}
	if r, err := OpenReadOnly(dir); err != nil || r.Head() != 4 {
		t.Error("nicht lesbar:", err)
	} else if _, err := r.Commit(Change{Files: []FileChange{{NewPath: "Z", NewHash: one}}}); err == nil {
		t.Error("zum Lesen geöffnet und doch geschrieben")
	}
	if n, err := s.Verify(); n != 2 || err != nil {
		t.Error(n, err)
	}
}

// Bricht das Schreiben der letzten Zeile an irgendeiner Stelle ab, fehlt nur
// diese eine Änderung.
func TestTornLastLine(t *testing.T) {
	dir := t.TempDir()
	s := mustOpen(t, dir)
	h := put(t, s, "x")
	commit(t, s, FileChange{NewPath: "A", NewHash: h})
	name := s.logName(0)
	before, _ := os.ReadFile(name)
	commit(t, s, FileChange{NewPath: "B", NewHash: h})
	_ = s.Close()
	full, _ := os.ReadFile(name)
	for n := len(before) + 1; n < len(full); n++ {
		if err := os.WriteFile(name, full[:n], 0o600); err != nil {
			t.Fatal(err)
		}
		s := mustOpen(t, dir)
		if s.Head() != 1 || s.Discarded == "" {
			t.Fatalf("Abbruch nach %d Zeichen: %d Änderungen", n, s.Head())
		}
		commit(t, s, FileChange{NewPath: "C", NewHash: h})
		_ = s.Close()
		s = mustOpen(t, dir)
		if s.Head() != 2 {
			t.Fatal("danach nicht mehr beschreibbar")
		}
		_ = s.Close()
	}
}

func TestDamageIsNoticed(t *testing.T) {
	dir := t.TempDir()
	s := mustOpen(t, dir)
	h := put(t, s, "x")
	commit(t, s, FileChange{NewPath: "A", NewHash: h})
	commit(t, s, FileChange{NewPath: "B", NewHash: h})
	_ = s.Close()
	raw, _ := os.ReadFile(s.logName(0))
	raw[80] ^= 1
	_ = os.WriteFile(s.logName(0), raw, 0o600)
	if _, err := Open(dir); !errors.Is(err, ErrDamaged) {
		t.Error("beschädigtes Protokoll angenommen:", err)
	}
	_ = os.WriteFile(filepath.Join(dir, "inhalte", h[:2], h), []byte("kaputt"), 0o600)
	if _, err := s.Get(h); !errors.Is(err, ErrDamaged) {
		t.Error("beschädigter Inhalt angenommen:", err)
	}
}

func TestLogSplits(t *testing.T) {
	dir := t.TempDir()
	s := mustOpen(t, dir)
	hs := []string{put(t, s, "x"), put(t, s, "y")}
	f := commit(t, s, FileChange{NewPath: "A", NewHash: hs[0]}).Files[0]
	for i := 1; i < changesPerFile+5; i++ {
		f = commit(t, s, FileChange{ID: f.ID, OldPath: "A", OldHash: f.NewHash, NewPath: "A", NewHash: hs[i%2]}).Files[0]
	}
	_ = s.Close()
	if s = mustOpen(t, dir); s.Head() != changesPerFile+5 {
		t.Error(s.Head())
	}
	if _, err := os.Stat(s.logName(1)); err != nil {
		t.Error(err)
	}
	_ = s.Close()
	_ = os.Remove(s.logName(0))
	if _, err := Open(dir); !errors.Is(err, ErrDamaged) {
		t.Error("fehlende Protokolldatei nicht bemerkt:", err)
	}
}
