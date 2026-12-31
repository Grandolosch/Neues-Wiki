package wiki

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
	"github.com/Grandolosch/Neues-Wiki/internal/store/storetest"
)

var admin = Author{ID: 7, Name: "Ada", System: true, Upload: true}

type env struct {
	*Service
	t   *testing.T
	dir string
	db  *store.Store
	cfg config.Config
}

func newEnv(t *testing.T) *env {
	t.Helper()
	cfg := config.Default()
	cfg.Kinds = append(cfg.Kinds, config.Kind{Name: "Quelle", Folder: "Quellen"})
	e := &env{t: t, dir: t.TempDir(), db: storetest.Open(t), cfg: cfg}
	e.reopen(nil)
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func (e *env) reopen(step func(string)) {
	e.t.Helper()
	if e.Service != nil {
		_ = e.Versions.Close()
	}
	s, err := open(context.Background(), e.cfg, e.dir, e.db, step)
	if err != nil {
		e.t.Fatal(err)
	}
	e.Service = s
}

func (e *env) file(path string) string { return filepath.Join(e.dir, "seiten", path+".md") }

func (e *env) write(path, text string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(e.file(path)), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(e.file(path), []byte(text), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) save(path, text string) int64 {
	e.t.Helper()
	r := SaveRequest{Path: path, Text: text}
	if f, ok := e.Versions.Find(path); ok {
		r.ID, r.Base = f.ID, f.Nr
	}
	if _, c, err := e.Save(context.Background(), admin, r); err != nil || c != nil {
		e.t.Fatal(path, c, err)
	}
	f, _ := e.Versions.Find(path)
	return f.ID
}

func (e *env) text(path string) string {
	f, ok := e.Versions.Find(path)
	if !ok {
		return "(fehlt)"
	}
	s, err := e.Text(f.Hash)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

// consistent prüft, dass Versionsspeicher, Datenbank und Dateien gleich sind.
func (e *env) consistent() {
	e.t.Helper()
	states, err := e.db.States(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	files := e.Versions.Files()
	if len(states) != len(files) {
		e.t.Fatalf("%d Seiten in der Datenbank, %d im Speicher", len(states), len(files))
	}
	for _, f := range files {
		if st := states[f.ID]; st.Hash != f.Hash || st.Path != f.Path {
			e.t.Fatalf("Datenbank weicht ab: %+v %+v", st, f)
		}
		raw, err := os.ReadFile(e.file(f.Path))
		if err != nil || string(raw) != e.text(f.Path) {
			e.t.Fatalf("Datei weicht ab: %s %v", f.Path, err)
		}
	}
	if err := e.copy.scan(e.Versions); err != nil {
		e.t.Fatal(err)
	}
	if e.findDeviations(); len(e.Deviations()) != 0 {
		e.t.Fatalf("Abweichungen: %+v", e.Deviations())
	}
}

func isUserError(err error) bool {
	var u UserError
	return errors.As(err, &u)
}

func TestSaveAndConflicts(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	id := e.save("Ada", "eins")
	base := e.Versions.Head()
	if r, _, _ := e.Save(ctx, admin, SaveRequest{ID: id, Base: base, Text: "eins"}); !r.Unchanged || e.Versions.Head() != base {
		t.Error("gleicher Text ergibt eine neue Version")
	}
	e.save("Ada", "zwei")
	conflict := func(kind string, r SaveRequest) *Conflict {
		t.Helper()
		head := e.Versions.Head()
		_, c, err := e.Save(ctx, admin, r)
		if err != nil || c == nil || c.Kind != kind || e.Versions.Head() != head {
			t.Fatalf("erwartet %s: %+v %v", kind, c, err)
		}
		return c
	}
	c := conflict("geändert", SaveRequest{ID: id, Base: base, Text: "drei"})
	if c.Text != "zwei" {
		t.Error(c.Text)
	}
	// Während der Entscheidung ändert sich die Seite noch einmal.
	e.save("Ada", "vier")
	conflict("geändert", SaveRequest{ID: id, Base: c.Change.Nr, Text: "drei"})
	conflict("angelegt", SaveRequest{Path: "ada", Text: "neu"})
	base = e.Versions.Head()
	if _, err := e.Rename(ctx, admin, id, "Ada L.", "", true); err != nil {
		t.Fatal(err)
	}
	conflict("umbenannt", SaveRequest{ID: id, Base: base, Text: "fünf"})
	base = e.Versions.Head()
	if _, err := e.Delete(ctx, admin, id, "", true, true); err != nil {
		t.Fatal(err)
	}
	c = conflict("gelöscht", SaveRequest{ID: id, Base: base, Text: "fünf"})
	if _, c, err := e.Save(ctx, admin, SaveRequest{ID: id, Base: c.Change.Nr, Text: "fünf"}); c != nil || err != nil {
		t.Fatal(c, err)
	}
	if e.text("Ada L.") != "fünf" {
		t.Error("gelöschte Seite nicht wieder angelegt")
	}
	e.consistent()
}

func TestRenameAdjustsLinks(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	id := e.save("Quellen/Brief", "Ich: [[Quellen/Brief]]")
	e.save("A", "[[Brief]] [[Quellen/Brief|x]] `[[Brief]]` [[Briefe]]")
	head := e.Versions.Head()
	if _, err := e.Rename(ctx, admin, id, "quellen/Brief 2", "", true); err != nil {
		t.Fatal(err)
	}
	if got := e.text("A"); got != "[[Brief 2]] [[Quellen/Brief 2|x]] `[[Brief]]` [[Briefe]]" {
		t.Error(got)
	}
	if got := e.text("Quellen/Brief 2"); got != "Ich: [[Quellen/Brief 2]]" {
		t.Error(got)
	}
	if e.Versions.Head() != head+1 {
		t.Error("Umbenennen ist nicht eine einzige Änderung")
	}
	e.consistent()
	// Nur die Schreibweise.
	if _, err := e.Rename(ctx, admin, id, "Quellen/BRIEF 2", "", false); err != nil {
		t.Fatal(err)
	}
	e.consistent()
	for _, name := range []string{"", "a", "Quellen/BRIEF 2", "?"} {
		if _, err := e.Rename(ctx, admin, id, name, "", false); !isUserError(err) {
			t.Errorf("%q: %v", name, err)
		}
	}
	// Beide Umbenennungen zurücknehmen.
	for _, nr := range []int{head + 2, head + 1} {
		if _, err := e.Revert(ctx, admin, nr, ""); err != nil {
			t.Fatal(err)
		}
	}
	if e.text("A") != "[[Brief]] [[Quellen/Brief|x]] `[[Brief]]` [[Briefe]]" || e.text("Quellen/Brief") != "Ich: [[Quellen/Brief]]" {
		t.Error("nicht zurückgenommen")
	}
	e.consistent()
}

func TestRevert(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	id := e.save("A", "a\nb\nc\n")
	e.save("A", "A\nb\nc\n")
	second := e.Versions.Head()
	e.save("A", "A\nb\nC\n")
	if _, err := e.Revert(ctx, admin, second, ""); err != nil || e.text("A") != "a\nb\nC\n" {
		t.Fatal(err, e.text("A"))
	}
	undo := e.Versions.Head()
	if _, err := e.Revert(ctx, admin, undo, ""); err != nil || e.text("A") != "A\nb\nC\n" {
		t.Fatal("Rücknahme nicht zurückgenommen", err)
	}
	head := e.Versions.Head()
	e.save("A", "ganz anders\n")
	if _, err := e.Revert(ctx, admin, second, ""); !isUserError(err) || e.Versions.Head() != head+1 {
		t.Error("widersprüchliche Rücknahme:", err)
	}
	if _, err := e.Revert(ctx, admin, 1, ""); !isUserError(err) {
		t.Error("geänderte Seite durch Rücknahme gelöscht:", err)
	}
	e.save("A/Unter", "u")
	c, err := e.Delete(ctx, admin, id, "", true, true)
	if err != nil || len(c.Files) != 2 {
		t.Fatal(c, err)
	}
	e.consistent()
	other := e.save("A", "andere Seite")
	if _, err := e.Revert(ctx, admin, c.Nr, ""); !isUserError(err) {
		t.Error("vergebener Name:", err)
	}
	if _, err := e.Delete(ctx, admin, other, "", false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Revert(ctx, admin, c.Nr, ""); err != nil || e.text("A") != "ganz anders\n" || e.text("A/Unter") != "u" {
		t.Error("Löschung nicht zurückgenommen:", err)
	}
	if _, err := e.Revert(ctx, admin, c.Nr, ""); !isUserError(err) {
		t.Error("zweimal zurückgenommen:", err)
	}
	e.consistent()
}

func TestOutsideChanges(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.save("A", "a")
	e.save("B", "b")
	e.save("C", "c")
	e.write("A", "außen")
	e.write("Neu", "n")
	if err := os.Rename(e.file("B"), e.file("B2")); err != nil {
		t.Fatal(err)
	}
	if err := e.check(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(e.Deviations()); n != 4 {
		t.Fatalf("%+v", e.Deviations())
	}
	// Speichern im Wiki darf die fremde Fassung nicht überschreiben.
	e.save("A", "innen")
	if raw, _ := os.ReadFile(e.file("A")); string(raw) != "außen" {
		t.Fatalf("fremde Änderung überschrieben: %q", raw)
	}
	tokens := func(paths ...string) (out []string) {
		for _, d := range e.Deviations() {
			for _, p := range paths {
				if d.Path == p {
					out = append(out, d.Token())
				}
			}
		}
		return out
	}
	id, _ := e.Versions.Find("B")
	if err := e.Adopt(ctx, admin, tokens("B", "B2", "Neu"), ""); err != nil {
		t.Fatal(err)
	}
	if f, ok := e.Versions.Find("B2"); !ok || f.ID != id.ID {
		t.Error("umbenannte Datei hat ihre Geschichte verloren")
	}
	old := tokens("A")
	e.write("A", "außen, neuer")
	if err := e.Discard(old); !isUserError(err) {
		t.Error("nicht mehr angezeigter Stand verworfen:", err)
	}
	if err := e.Discard(tokens("A")); err != nil {
		t.Fatal(err)
	}
	e.consistent()
	kept, _ := filepath.Glob(filepath.Join(e.dir, "papierkorb", "*", "A.md"))
	if len(kept) != 1 {
		t.Error("verworfene Datei ist nicht im Papierkorb")
	}
	// Ein verlorener Seitenordner lässt sich vollständig wiederherstellen.
	if err := os.RemoveAll(filepath.Join(e.dir, "seiten")); err != nil {
		t.Fatal(err)
	}
	e.reopen(nil)
	if err := e.Discard(tokens("A", "B2", "C", "Neu")); err != nil {
		t.Fatal(err)
	}
	e.consistent()
}

func TestNewPath(t *testing.T) {
	e := newEnv(t)
	e.save("Quellen/Briefe/X", "x")
	source, person := e.cfg.Kinds[1], e.cfg.Kinds[0]
	for _, c := range []struct {
		kind       config.Kind
		name, want string
	}{
		{source, "Brief", "Quellen/Brief"}, {source, "quellen/Brief", "Quellen/Brief"},
		{source, "briefe/Y", "Quellen/Briefe/Y"}, {person, "Ada", "Ada"}, {person, "quellen/Z", "Quellen/Z"},
	} {
		if got, err := e.NewPath(c.kind, c.name); err != nil || got != c.want {
			t.Errorf("%s %q: %q %v", c.kind.Name, c.name, got, err)
		}
	}
}

type crash struct{}

// Bricht das Programm an irgendeiner Stelle ab, gilt danach entweder der alte
// oder der neue Stand, und alles passt wieder zusammen.
func TestCrashAtEveryStep(t *testing.T) {
	ctx := context.Background()
	actions := map[string]func(e *env) error{
		"speichern": func(e *env) error {
			f, _ := e.Versions.Find("A")
			_, c, err := e.Save(ctx, admin, SaveRequest{ID: f.ID, Base: f.Nr, Text: "neu"})
			if c != nil {
				err = fmt.Errorf("%+v", c)
			}
			return err
		},
		"umbenennen": func(e *env) error {
			f, _ := e.Versions.Find("A")
			_, err := e.Rename(ctx, admin, f.ID, "Ordner/Z", "", true)
			return err
		},
		"anhängen": func(e *env) error {
			_, err := e.Attach(ctx, admin, "A", []Upload{e.upload("x.txt", "neu"), e.upload("y.txt", "neu")}, "", true)
			return err
		},
		"löschen": func(e *env) error {
			f, _ := e.Versions.Find("A")
			_, err := e.Delete(ctx, admin, f.ID, "", true, true)
			return err
		},
	}
	for name, action := range actions {
		t.Run(name, func(t *testing.T) {
			before, after := 0, 0
			for at := 1; ; at++ {
				e := newEnv(t)
				e.save("A", "alt [[A]]")
				e.save("A/Kind", "[[A]]")
				e.save("B", "[[A]] und [[A|x]]")
				e.attach("A", "x.txt", "alt")
				head := e.Versions.Head()
				n := 0
				e.reopen(func(string) {
					if n++; n == at {
						panic(crash{})
					}
				})
				n = 0
				crashed := func() (crashed bool) {
					defer func() {
						if r := recover(); r != nil {
							if _, ok := r.(crash); !ok {
								panic(r)
							}
							crashed = true
						}
					}()
					if err := action(e); err != nil {
						t.Fatal(err)
					}
					return false
				}()
				e.reopen(nil)
				e.consistent()
				switch e.Versions.Head() {
				case head:
					before++
					if e.text("A") != "alt [[A]]" || e.text("B") != "[[A]] und [[A|x]]" {
						t.Fatal("alter Stand unvollständig")
					}
				case head + 1:
					after++
				default:
					t.Fatal(e.Versions.Head())
				}
				if !crashed {
					break
				}
			}
			t.Logf("%d Abbrüche mit altem Stand, %d mit neuem", before, after-1)
			if before == 0 || after < 2 {
				t.Error("Abbrüche decken nicht beide Fälle ab")
			}
		})
	}
}

func TestStaleDatabaseCatchesUp(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.save("A", "a")
	if err := e.db.Apply(ctx, nil, []int64{1}, 0); err != nil {
		t.Fatal(err)
	}
	e.reopen(nil)
	e.consistent()
	if _, err := e.db.Page(ctx, pages.Key("A")); err != nil {
		t.Error(err)
	}
}

func TestMessages(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.save("A", "a")
	if c, _ := e.Versions.Change(1); c.Message != "Seite angelegt" || c.Author != "Ada" || c.User != 7 {
		t.Errorf("%+v", c)
	}
	e.cfg.MessageMode = "pflicht"
	e.reopen(nil)
	if _, _, err := e.Save(ctx, admin, SaveRequest{Path: "B", Text: "b"}); !isUserError(err) {
		t.Error("ohne Pflichtnachricht gespeichert")
	}
	if _, _, err := e.Save(ctx, admin, SaveRequest{Path: "B", Text: "b", Message: strings.Repeat("ä", 600)}); err != nil {
		t.Error(err)
	}
}

func TestBlame(t *testing.T) {
	e := newEnv(t)
	id := e.save("A", "a\nb\nc\n")
	e.save("A", "neu\na\nB\nc\n")
	e.save("A", "neu\na\nB\nc\nd\n")
	lines, err := e.Blame(id)
	if got := fmt.Sprint(lines); err != nil || got != "[{neu 2} {a 1} {B 2} {c 1} {d 3}]" {
		t.Error(got, err)
	}
}
