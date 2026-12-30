package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/index"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
)

// Dieser Test braucht eine leere PostgreSQL-Datenbank, siehe README.
func TestReading(t *testing.T) {
	dsn := os.Getenv("WIKI_TESTDATENBANK")
	if dsn == "" {
		t.Skip("WIKI_TESTDATENBANK ist nicht gesetzt")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		f := filepath.Join(dir, name+".md")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ix := index.New(dir, db, true)
	sync := func() index.Stats {
		t.Helper()
		s, err := ix.Run(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	cfg := config.Default()
	cfg.Kinds = append(cfg.Kinds, config.Kind{Name: "Quelle", Plural: "Quellen", Folder: "Quellen"})
	srv, err := New(cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	want := func(path string, status int, part string) {
		t.Helper()
		w := get(path)
		if w.Code != status || !strings.Contains(w.Body.String(), part) {
			t.Errorf("%s: Status %d, %q fehlt in\n%s", path, w.Code, part, w.Body)
		}
	}

	write("_wiki/Startseite", "Hallo")
	write("Ada", "Siehe [[Brief]].")
	write("Quellen/A_1/Tief", "Text")
	sync()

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
	write("Quellen/Brief", "Da")
	sync()
	want("/Ada", 200, `<a href="/Quellen/Brief">Brief</a>`)
	if c := get("/Ada", "If-None-Match", etag).Code; c != 200 {
		t.Errorf("geänderte Seite: %d", c)
	}
	// Wird sie gelöscht, ist der Link wieder rot.
	if err := os.Remove(filepath.Join(dir, "Quellen/Brief.md")); err != nil {
		t.Fatal(err)
	}
	if s := sync(); s.Removed != 1 {
		t.Errorf("%+v", s)
	}
	want("/Ada", 200, `class="fehlt"`)

	// Anzeigeoptionen kommen schon vom Server, damit nichts flackert.
	if b := get("/Ada", "Cookie", "design=dunkel; leiste=zu").Body.String(); !strings.Contains(b, `data-design="dunkel" data-leiste="zu"`) {
		t.Error("Anzeigeoptionen fehlen")
	}
	if b := get("/Ada", "Cookie", `design="><script>`).Body.String(); strings.Contains(b, "data-design") {
		t.Error("ungeprüfte Anzeigeoption übernommen")
	}
}
