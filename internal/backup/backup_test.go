package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/mail"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
	"github.com/Grandolosch/Neues-Wiki/internal/store/storetest"
	"github.com/Grandolosch/Neues-Wiki/internal/talk"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

var ctx = context.Background()

type env struct {
	t         *testing.T
	db        *store.Store
	data, dir string
	wiki      *wiki.Service
	users     *accounts.Service
	backup    *Service
}

func (e *env) start() {
	e.t.Helper()
	var err error
	if e.wiki, err = wiki.Open(ctx, config.Default(), e.data, e.db); err != nil {
		e.t.Fatal(err)
	}
	if e.users, err = accounts.Open(ctx, e.db.Pool(), mail.New(), accounts.Options{}, e.wiki.Versions.LastUser()); err != nil {
		e.t.Fatal(err)
	}
	if e.backup, err = New(e.dir, e.data, "03:00", time.UTC, e.db.Pool(), e.wiki.Versions); err != nil {
		e.t.Fatal(err)
	}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, db: storetest.Open(t), data: t.TempDir(), dir: filepath.Join(t.TempDir(), "sicherungen")}
	if err := os.WriteFile(filepath.Join(e.data, "wiki.yaml"), []byte("name: Alt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(e.data, "anpassung")
	if err := errors.Join(os.Mkdir(custom, 0o700), os.WriteFile(filepath.Join(custom, "stil.css"), []byte("alt{}"), 0o600)); err != nil {
		t.Fatal(err)
	}
	e.start()
	t.Cleanup(func() { _ = e.wiki.Close() })
	return e
}

func (e *env) save(path, text string) {
	e.t.Helper()
	r := wiki.SaveRequest{Path: path, Text: text}
	if f, ok := e.wiki.Versions.Find(path); ok {
		r.ID, r.Base = f.ID, f.Nr
	}
	if _, c, err := e.wiki.Save(ctx, wiki.Author{ID: 1, Name: "Ada", System: true}, r); err != nil || c != nil {
		e.t.Fatal(c, err)
	}
}

func (e *env) attach(page, content string) {
	e.t.Helper()
	hash, size, err := e.wiki.Store(strings.NewReader(content))
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.wiki.Attach(ctx, wiki.Author{ID: 1, Upload: true}, page, []wiki.Upload{{Name: "a.bin", Hash: hash, Size: size}}, "", true); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) run() Info {
	e.t.Helper()
	info, err := e.backup.Run(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return info
}

func (e *env) user(name string) {
	e.t.Helper()
	if _, err := e.users.SaveUser(ctx, accounts.User{Name: name, Email: name + "@example.com", Admin: true}, "geheim-"+name); err != nil {
		e.t.Fatal(err)
	}
}

func TestBackupAndRestore(t *testing.T) {
	e := newEnv(t)
	e.user("ada")
	e.user("bob")
	e.save("Seite", "eins\tmit \\ und\nUmlauten äöü")
	e.save("Seite", "zwei")
	e.save("Ordner/Weg", "bald gelöscht")
	e.attach("Seite", "alt")
	if err := e.users.SaveDraft(ctx, 1, accounts.Draft{PageID: 1, Path: "Seite", Base: 2, Text: "Entwurf\t\\.\n\r\\N"}); err != nil {
		t.Fatal(err)
	}
	set := e.users.Settings()
	set.Read = accounts.Registered
	if err := e.users.SetSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	secret, err := e.users.Login(ctx, "ada@example.com", "geheim-ada", "::1", true)
	if err != nil {
		t.Fatal(err)
	}
	talks, err := talk.Open(ctx, e.db.Pool())
	if err != nil {
		t.Fatal(err)
	}
	ada, bob := accounts.User{ID: 1, Name: "ada", Admin: true}, accounts.User{ID: 2, Name: "bob"}
	first, err1 := talks.Write(ctx, bob, 1, 0, "Kommentar", []int64{1})
	_, err2 := talks.Write(ctx, ada, 1, first, "Antwort\nmit Zeile", nil)
	ticket, err3 := talks.Create(ctx, bob, 2, "Hilfe", "vertraulich")
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	good := e.run()
	if good.Changes != 4 || good.Users() != 2 {
		t.Fatal(good)
	}

	// Danach geht einiges schief.
	if err := e.users.DeleteUser(ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	e.user("cora")
	e.save("Seite", "kaputt")
	e.attach("Seite", "kaputt")
	f, _ := e.wiki.Versions.Find("Ordner/Weg")
	if _, err := e.wiki.Delete(ctx, wiki.Author{ID: 1, System: true}, f.ID, "", true, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.data, "wiki.yaml"), []byte("name: Neu\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.data, "anpassung", "stil.css"), []byte("neu{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if e.run().Name == good.Name {
		t.Fatal("zwei Sicherungen mit einem Namen")
	}

	if _, _, err := Restore(ctx, e.dir, good.Name, e.data, e.db.Pool()); err == nil || !strings.Contains(err.Error(), "laufenden Wiki") {
		t.Fatal("bei laufendem Wiki zurückgespielt:", err)
	}
	_ = e.wiki.Close()
	if _, _, err := Restore(ctx, e.dir, "../x", e.data, e.db.Pool()); err == nil {
		t.Error("ungültiger Name angenommen")
	}
	_, aside, err := Restore(ctx, e.dir, good.Name, e.data, e.db.Pool())
	if err != nil {
		t.Fatal(err)
	}
	e.start()
	if raw, err := os.ReadFile(filepath.Join(e.data, "seiten", "Seite.dateien", "a.bin")); err != nil || string(raw) != "alt" {
		t.Error("Anhang nicht zurückgespielt:", string(raw), err)
	}

	page, err := e.db.Page(ctx, "seite")
	if err != nil || !strings.Contains(page.HTML, "zwei") {
		t.Error(page, err)
	}
	for path, want := range map[string]string{"seiten/Seite.md": "zwei", "seiten/Ordner/Weg.md": "bald gelöscht", "wiki.yaml": "name: Alt\n", "anpassung/stil.css": "alt{}"} {
		if raw, err := os.ReadFile(filepath.Join(e.data, path)); err != nil || string(raw) != want {
			t.Errorf("%s: %q %v", path, raw, err)
		}
	}
	if d := e.wiki.Deviations(); len(d) != 0 {
		t.Error(d)
	}
	if n, err := e.wiki.Versions.Verify(); err != nil || n != 4 {
		t.Error(n, err)
	}
	if _, err := e.users.Login(ctx, "bob@example.com", "geheim-bob", "::1", false); err != nil {
		t.Error("gelöschtes Konto fehlt noch:", err)
	}
	if a, _ := e.users.Lookup(ctx, secret); a != nil {
		t.Error("alte Anmeldung gilt noch")
	}
	if d, err := e.users.Draft(ctx, 1, 1, ""); err != nil || d == nil || d.Text != "Entwurf\t\\.\n\r\\N" {
		t.Error(d, err)
	}
	if e.users.Settings().Read != accounts.Registered {
		t.Error("Einstellungen fehlen")
	}
	if id, err := e.users.SaveUser(ctx, accounts.User{Name: "Neu", Email: "neu@example.com"}, ""); err != nil || id != 3 {
		t.Error("falsche nächste Nummer:", id, err)
	}
	if talks, err = talk.Open(ctx, e.db.Pool()); err != nil || talks.State(1).Count != 2 {
		t.Error("Kommentare fehlen:", err)
	}
	if list, _, err := talks.Threads(ctx, 1, 10, 0); err != nil || len(list) != 1 || len(list[0].Replies) != 1 || list[0].Replies[0].Text != "Antwort\nmit Zeile" {
		t.Error(list, err)
	}
	if list, _, err := talks.Mine(ctx, 2, 10, 0); err != nil || len(list) != 1 || !list[0].Replies[0].New {
		t.Error("Benachrichtigung fehlt:", list, err)
	}
	if _, list, err := talks.Ticket(ctx, bob, ticket); err != nil || len(list) != 1 || list[0].Text != "vertraulich" {
		t.Error(list, err)
	}
	if next, err := talks.Create(ctx, bob, 2, "Zweites", "x"); err != nil || next != ticket+1 {
		t.Error("falsche nächste Ticketnummer:", next, err)
	}
	// Der verworfene Stand ist noch da, und das Wiki lässt sich weiter sichern.
	if raw, _ := os.ReadFile(filepath.Join(aside, "seiten", "Seite.md")); string(raw) != "kaputt" {
		t.Errorf("%q", raw)
	}
	if raw, _ := os.ReadFile(filepath.Join(aside, "datenbank", "users.txt")); !strings.Contains(string(raw), "cora@") {
		t.Error("bisherige Konten nicht aufgehoben")
	}
	e.save("Seite", "drei")
	if info := e.run(); info.Changes != 5 {
		t.Error(info)
	}
}

// Auch auf einem neuen Rechner ohne alles.
func TestRestoreFromNothing(t *testing.T) {
	e := newEnv(t)
	e.user("ada")
	e.save("Seite", "Text")
	info := e.run()
	_ = e.wiki.Close()
	fresh := &env{t: t, db: storetest.Open(t), data: filepath.Join(t.TempDir(), "daten"), dir: e.dir}
	if _, _, err := Restore(ctx, fresh.dir, info.Name, fresh.data, fresh.db.Pool()); err != nil {
		t.Fatal(err)
	}
	fresh.start()
	defer fresh.wiki.Close()
	if raw, _ := os.ReadFile(filepath.Join(fresh.data, "seiten", "Seite.md")); string(raw) != "Text" {
		t.Errorf("%q", raw)
	}
	if !fresh.users.Started() {
		t.Error("Konten fehlen")
	}
}

func TestDamageIsNoticed(t *testing.T) {
	e := newEnv(t)
	e.user("ada")
	e.save("Seite", "Text")
	info := e.run()
	hash := func() string { f, _ := e.wiki.Versions.Find("Seite"); return f.Hash }()
	blob := filepath.Join(e.dir, "inhalte", hash[:2], hash)
	table := filepath.Join(e.dir, info.Name, "datenbank", "users.txt")
	raw, err := os.ReadFile(table)
	if err != nil {
		t.Fatal(err)
	}
	_ = e.wiki.Close()
	restore := func() error {
		_, _, err := Restore(ctx, e.dir, info.Name, e.data, e.db.Pool())
		return err
	}
	if err := os.WriteFile(table, append(raw, 'x'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err == nil || !strings.Contains(err.Error(), "beschädigt") {
		t.Error(err)
	}
	if err := os.WriteFile(table, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err == nil {
		t.Error("beschädigte Fassung nicht bemerkt")
	}
	e.start()
	if e.users.Started() == false || len(e.wiki.Versions.Files()) != 1 {
		t.Error("ein gescheitertes Zurückspielen hat etwas verändert")
	}
	// Die nächste Sicherung ersetzt den beschädigten Inhalt.
	e.run()
	_ = e.wiki.Close()
	if err := restore(); err != nil {
		t.Error(err)
	}
	e.start()
	// Ist die Quelle selbst beschädigt, scheitert die Sicherung sichtbar und
	// lässt nichts Halbes liegen.
	e.save("Zwei", "noch einer")
	f, _ := e.wiki.Versions.Find("Zwei")
	if err := os.WriteFile(filepath.Join(e.data, "versionen", "inhalte", f.Hash[:2], f.Hash), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.backup.Run(ctx); err == nil || e.backup.Failed() == nil {
		t.Error("beschädigte Quelle nicht bemerkt")
	}
	if rest, _ := filepath.Glob(filepath.Join(e.dir, unfinished+"*")); len(rest) > 0 {
		t.Error(rest)
	}
}

func TestScheduleAndCleanup(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2027, 3, 28, 2, 0, 0, 0, time.UTC)
	e.backup.now = func() time.Time { return now }
	if d := e.backup.due(); d.Day() != 27 || d.Hour() != 3 {
		t.Error(d)
	}
	now = now.Add(time.Hour)
	if d := e.backup.due(); d.Day() != 28 {
		t.Error(d)
	}
	for range 40 {
		e.run()
		now = now.AddDate(0, 0, 1)
	}
	list, err := e.backup.List()
	if err != nil || len(list) != 31 || !list[0].Time.After(list[1].Time) {
		t.Error(len(list), err)
	}
	// Nach einer langen Pause verschwinden nicht alle alten auf einmal.
	now = now.AddDate(1, 0, 0)
	e.run()
	if list, _ := e.backup.List(); len(list) != keepAtMin {
		t.Error(len(list))
	}
}
