package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/backup"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/mail"
	"github.com/Grandolosch/Neues-Wiki/internal/stats"
	"github.com/Grandolosch/Neues-Wiki/internal/store/storetest"
	"github.com/Grandolosch/Neues-Wiki/internal/talk"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

type site struct {
	t       *testing.T
	h       http.Handler
	srv     *Server
	svc     *wiki.Service
	users   *accounts.Service
	cookies map[string]string // Anmeldungen: admin, frei, reg und "" für Besucher
	who     string
}

func newSite(t *testing.T) *site {
	t.Helper()
	ctx := context.Background()
	db := storetest.Open(t)
	cfg := config.Default()
	cfg.Kinds = append(cfg.Kinds, config.Kind{Name: "Quelle", Plural: "Quellen", Folder: "Quellen"})
	cfg.FooterPages = []string{"_wiki/Impressum"}
	data := t.TempDir()
	svc, err := wiki.Open(ctx, cfg, data, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	mailer := mail.New()
	users, err := accounts.Open(ctx, db.Pool(), mailer, accounts.Options{WikiName: func() string { return "Test" }, Address: "http://example.com"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	saver, err := backup.New(t.TempDir(), data, "03:00", time.UTC, db.Pool(), svc.Versions)
	if err != nil {
		t.Fatal(err)
	}
	talks, err := talk.Open(ctx, db.Pool())
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{Store: db, Wiki: svc, Users: users, Talk: talks, Mailer: mailer, Backup: saver, Stats: stats.New(db.Pool(), time.UTC), DataDir: data, Address: "http://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, h: srv.Handler(), srv: srv, svc: svc, users: users, cookies: map[string]string{}, who: "admin"}
	for _, name := range []string{"admin", "frei", "reg"} { // das erste Konto wird Admin
		secret, err := users.Register(ctx, accounts.Registration{Name: name, Email: name + "@example.com", Password: "geheim-" + name, Repeat: "geheim-" + name}, "192.0.2.1")
		if err != nil {
			t.Fatal(err)
		}
		s.cookies[name] = "wiki_sitzung=" + secret
	}
	if err := users.SetField(ctx, 2, "freigegeben", true, 0); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *site) do(method, path, body string, header ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if c := s.cookies[s.who]; c != "" {
		r.Header.Add("Cookie", c)
	}
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Add(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

var admin = wiki.Author{ID: 1, Name: "admin", System: true, Upload: true}

func (s *site) save(path, text string) int64 {
	s.t.Helper()
	r := wiki.SaveRequest{Path: path, Text: text}
	if f, ok := s.svc.Versions.Find(path); ok {
		r.ID, r.Base = f.ID, f.Nr
	}
	if _, c, err := s.svc.Save(context.Background(), admin, r); err != nil || c != nil {
		s.t.Fatal(c, err)
	}
	f, _ := s.svc.Versions.Find(path)
	return f.ID
}

func TestReading(t *testing.T) {
	s := newSite(t)
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		return s.do("GET", path, "", header...)
	}
	want := func(path string, status int, part string) {
		t.Helper()
		w := get(path)
		if w.Code != status || !strings.Contains(w.Body.String(), part) {
			t.Errorf("%s: Status %d, %q fehlt in\n%s", path, w.Code, part, w.Body)
		}
	}

	s.save("_wiki/Startseite", "Hallo")
	s.save("Ada", "Siehe [[Brief]].")
	s.save("Quellen/A_1/Tief", "Text")

	want("/", 200, "<p>Hallo</p>")
	want("/Ada", 200, `<a href="/Brief" class="fehlt"`)
	want("/Brief", 404, "noch nicht vorhanden")
	want("/Quellen", 200, "Tief")
	want("/-/alle/1", 200, "Ada")
	want("/-/alle/2", 200, "Tief")
	want("/-/alle/3", 404, "")
	want("/-/quelltext/Ada", 200, "Siehe [[Brief]].")
	want("/-/gesund", 200, "ok")
	want("/-/xyz", 404, "")
	want("/%25_", 404, "") // Platzhalter der Datenbank sind gewöhnliche Zeichen
	if b := get("/-/alle/1").Body.String(); strings.Contains(b, "Tief") || strings.Contains(b, ">Startseite</a></li><li><a href=\"/_wiki") {
		t.Error("Verzeichnis enthält Seiten anderer Arten")
	}
	for from, to := range map[string]string{"/ada": "/Ada", "/_wiki/Startseite": "/", "/Ada/": "/Ada"} {
		if w := get(from); w.Code != http.StatusFound || w.Header().Get("Location") != to {
			t.Errorf("%s: %d nach %q", from, w.Code, w.Header().Get("Location"))
		}
	}

	// Eine neue Seite färbt vorhandene Links um, auch ohne Ordner im Link.
	etag := get("/Ada").Header().Get("ETag")
	if c := get("/Ada", "If-None-Match", etag).Code; c != http.StatusNotModified {
		t.Errorf("unveränderte Seite: %d", c)
	}
	s.save("Quellen/Brief", "Da")
	want("/Ada", 200, `<a href="/Quellen/Brief" id="verweis-1">Brief</a>`)
	if c := get("/Ada", "If-None-Match", etag).Code; c != 200 {
		t.Errorf("geänderte Seite: %d", c)
	}
	// Wird sie gelöscht, ist der Link wieder rot.
	f, _ := s.svc.Versions.Find("Quellen/Brief")
	if _, err := s.svc.Delete(context.Background(), admin, f.ID, "", true, true); err != nil {
		t.Fatal(err)
	}
	want("/Ada", 200, `class="fehlt"`)

	// Anzeigeoptionen kommen schon vom Server, damit nichts flackert.
	if b := get("/Ada", "Cookie", "design=dunkel; leiste=zu").Body.String(); !strings.Contains(b, `data-design="dunkel" data-leiste="zu"`) {
		t.Error("Anzeigeoptionen fehlen")
	}
	if b := get("/Ada", "Cookie", `design="><script>`).Body.String(); strings.Contains(b, `data-design="`) {
		t.Error("ungeprüfte Anzeigeoption übernommen")
	}
}

func TestWriting(t *testing.T) {
	s := newSite(t)
	id := s.save("Ada", "eins\nzwei\n")
	s.save("Ada", "eins\n<b>drei</b>\n")
	s.save("Ada/Unter", "u")
	s.save("Leer", "")
	want := func(path string, status int, parts ...string) {
		t.Helper()
		w := s.do("GET", path, "")
		if w.Code != status {
			t.Errorf("%s: Status %d", path, w.Code)
		}
		for _, p := range parts {
			if !strings.Contains(w.Body.String(), p) {
				t.Errorf("%s: %q fehlt in\n%s", path, p, w.Body)
			}
		}
	}
	page := strconv.FormatInt(id, 10)
	want("/-/neu", 200, "Quelle")
	want("/-/neu?art=1&name=??", 200, "Ungültiger Seitenname")
	want("/-/bearbeiten/Ada", 200, `"base":2`, `\u003cb\u003edrei`)
	want("/-/bearbeiten/Ada?version=1", 200, `"oldVersion":1`, `eins\nzwei`)
	want("/-/bearbeiten/Neu", 200, `"id":0`)
	want("/-/aenderungen", 200, "Seite angelegt", "Seite bearbeitet")
	want("/-/verlauf/Ada", 200, `name="bis" value="2"`, "/-/version/"+page+"/1")
	want("/-/aenderung/2", 200, "<del>zwei</del>", "&lt;")
	want("/-/aenderung/99", 404)
	want("/-/vergleich/"+page+"?von=2&bis=1", 200, "Vergleich von", "/-/version/"+page+"/1")
	want("/-/vergleich/"+page+"?von=1&bis=3", 404) // Änderung 3 betrifft eine andere Seite
	want("/-/version/"+page+"/1", 200, "Das ist Version 1", "zwei")
	want("/-/version/"+page+"/1/quelltext", 200, "eins\nzwei\n")
	want("/-/herkunft/Ada", 200, "/-/aenderung/1", "/-/aenderung/2")
	want("/-/umbenennen/Ada", 200, `value="Ada"`)
	want("/-/loeschen/Ada", 200, "1 Seite in Unterordnern")
	want("/-/herkunft/Leer", 200, "leer")
	want("/-/abweichungen", 200, "Alle Dateien entsprechen")

	if w := s.do("GET", "/-/neu?art=1&name=Quellen/Brief", ""); w.Header().Get("Location") != "/-/bearbeiten/Quellen/Brief" {
		t.Error(w.Header())
	}
	if w := s.do("GET", "/-/neu?art=0&name=ada", ""); w.Header().Get("Location") != "/Ada?hinweis=vorhanden" {
		t.Error(w.Header())
	}

	// Speichern über die Oberfläche, einmal mit veraltetem Stand.
	w := s.do("POST", "/-/api/speichern", `{"id":`+page+`,"base":1,"text":"<script>x"}`)
	if w.Code != http.StatusConflict || strings.Contains(w.Body.String(), "<script") {
		t.Error(w.Code, w.Body)
	}
	if w := s.do("POST", "/-/api/speichern", `{"id":`+page+`,"base":2,"text":"vier"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "/Ada?hinweis=gespeichert") {
		t.Error(w.Code, w.Body)
	}
	if w := s.do("POST", "/-/api/vorschau", `{"text":"## H\n[[Ada]]<script>x</script>"}`); !strings.Contains(w.Body.String(), `"id":"h"`) || strings.Contains(w.Body.String(), "script") {
		t.Error(w.Body)
	}

	form := func(v ...string) string {
		q := url.Values{}
		for i := 0; i < len(v); i += 2 {
			q.Set(v[i], v[i+1])
		}
		return q.Encode()
	}
	if w := s.do("POST", "/-/umbenennen/Ada", form("id", page, "name", "leer")); w.Code != 422 || !strings.Contains(w.Body.String(), "Es gibt schon") {
		t.Error(w.Code)
	}
	if w := s.do("POST", "/-/umbenennen/Ada", form("id", page, "name", "Ada L.", "links", "ja")); w.Header().Get("Location") != "/Ada%20L.?hinweis=umbenannt" {
		t.Error(w.Code, w.Header())
	}
	want("/Ada", 200, "Unter") // jetzt nur noch ein Ordner
	if w := s.do("POST", "/-/loeschen/x", form("id", page)); w.Code != http.StatusSeeOther {
		t.Error(w.Code)
	}
	want("/Ada%20L.", 404, "Seite gelöscht", "Seite anlegen")
	head := strconv.Itoa(s.svc.Versions.Head())
	if w := s.do("POST", "/-/aenderung/"+head, ""); w.Code != http.StatusSeeOther {
		t.Error(w.Code, w.Body)
	}
	want("/Ada%20L.", 200, "vier")
	if w := s.do("POST", "/-/aenderung/"+head, ""); w.Code != 422 || !strings.Contains(w.Body.String(), "schon zurückgenommen") {
		t.Error(w.Code)
	}
}

func TestForeignSitesAreRejected(t *testing.T) {
	s := newSite(t)
	s.save("Ada", "a")
	for _, h := range [][]string{{"Sec-Fetch-Site", "cross-site"}, {"Origin", "https://boese.example"}} {
		if w := s.do("POST", "/-/aenderung/1", "", h...); w.Code != http.StatusForbidden {
			t.Errorf("%v: %d", h, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/Ada", nil)
	r.Host = "boese.example:8080"
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	if w.Code != http.StatusMisdirectedRequest {
		t.Error("fremder Rechnername angenommen:", w.Code)
	}
}
