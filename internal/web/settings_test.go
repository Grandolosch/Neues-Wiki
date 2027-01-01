package web

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
)

func (s *site) set(part string, values ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.do("POST", "/-/einstellungen/"+part, form(values...))
}

func TestSettings(t *testing.T) {
	s := newSite(t)
	s.save("_wiki/Startseite", "Hallo")
	s.save("Tycho Brahe", "Text")
	s.save("Ada", "Siehe [[Tycho_Brahe]] und [[neue_Seite]].")
	etag := func() string { return s.do("GET", "/Ada", "").Header().Get("ETag") }

	// Anwendung: Name und Startansicht, danach wieder eine Seite
	before := etag()
	app := []string{"name", "Mein Wiki", "beschreibung", "Alles <b>", "sprache", "la", "startseite", "tycho brahe"}
	if w := s.set("anwendung", app...); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	if etag() == before {
		t.Error("Browser behalten die alte Seite")
	}
	if body := s.expect("/", 200, `lang="la"`, "Text"); !strings.Contains(body, "<title>Mein Wiki</title>") {
		t.Error(body)
	}
	if w := s.do("GET", "/Tycho%20Brahe", ""); w.Header().Get("Location") != "/" {
		t.Error("die Startseite hat zwei Adressen")
	}
	if w := s.set("anwendung", append(app, "startansicht", "netz")...); w.Code != 303 || s.do("GET", "/", "").Header().Get("Location") != "/-/netz" {
		t.Error("Startansicht wirkt nicht")
	}
	s.expect("/Tycho%20Brahe", 200, "Text")
	if w := s.set("anwendung", "name", "", "sprache", "de", "startseite", "Ada"); w.Code != 422 || s.svc.Config().Name != "Mein Wiki" {
		t.Error("leerer Name angenommen")
	}
	if w := s.set("anwendung", "name", "x", "sprache", "de", "startseite", "Gibt es nicht"); w.Code != 422 {
		t.Error("fehlende Startseite angenommen")
	}

	// Bearbeitung: Unterstriche wirken auf vorhandene Texte
	s.expect("/Ada", 200, `href="/Tycho_Brahe" id="verweis-1" class="fehlt"`)
	if w := s.set("bearbeitung", "nachricht", "freiwillig", "standard", "{aktion}: {seite}", "gross", "ja", "unterstriche", "ja"); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	s.expect("/Ada", 200, `href="/Tycho%20Brahe"`, `href="/neue%20Seite" id="verweis-2" class="fehlt"`)
	if w := s.do("GET", "/Tycho_Brahe", ""); w.Header().Get("Location") != "/Tycho%20Brahe" {
		t.Error(w.Code, w.Header())
	}
	if path, err := s.svc.NewPath(config.Kind{}, "neue_seite/über mich"); err != nil || path != "Neue seite/Über mich" {
		t.Error(path, err)
	}
	s.save("Neue Seite", "da")
	s.expect("/Ada", 200, `href="/Neue%20Seite"`, `!class="fehlt"`)

	// Seitenleiste
	menu := form("zeigen", "start", "baum", "alles", "sortierung", "ordner", "tiefe", "2") +
		"&titel=Karte&ziel=https://example.org&zeichen=ort&titel=&ziel=---&zeichen=&titel=&ziel=Ada&zeichen=&titel=&ziel=&zeichen="
	if w := s.do("POST", "/-/einstellungen/seitenleiste", menu); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	if m := s.svc.Config().Menu; len(m) != 3 || !m[1].Line || m[2].Title != "Ada" {
		t.Errorf("%+v", m)
	}
	s.save("Quellen/Brief", "x")
	body := s.do("GET", "/Quellen/Brief", "").Body.String()
	side := body[strings.Index(body, `id="w-leiste"`):strings.Index(body, "<main")]
	for _, part := range []string{`href="https://example.org"`, "<li><hr></li>", `<details open><summary><a href="/Quellen">`, `<a href="/Quellen/Brief" aria-current="page">Brief</a>`} {
		if !strings.Contains(side, part) {
			t.Errorf("%q fehlt in\n%s", part, side)
		}
	}
	if strings.Contains(side, "/-/legende") || !strings.Contains(body, `<a href="/-/legende"`) {
		t.Error("ausgeblendete Schnellzugriffe gehören nur ins Menü")
	}

	// Nach einem Neustart gilt alles weiter.
	if err := s.svc.ChangeSettings(context.Background(), func(c *config.Settings) { c.Tree.Depth = 9 }); err == nil {
		t.Error("ungültige Tiefe angenommen")
	}
	if s.svc.Config().Tree.Depth != 2 {
		t.Error("ein Fehler hat die Einstellungen verändert")
	}
}

func TestLogoAndCustomFiles(t *testing.T) {
	s := newSite(t)
	s.save("Ada", "Text")
	upload := func(field, content string) *httptest.ResponseRecorder {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		_ = m.WriteField("name", "Wiki")
		_ = m.WriteField("sprache", "de")
		f, _ := m.CreateFormFile(field, "x")
		_, _ = f.Write([]byte(content))
		_ = m.Close()
		r := httptest.NewRequest("POST", "/-/einstellungen/anwendung", &b)
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Cookie", s.cookies["admin"])
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, r)
		return w
	}
	if w := upload("logo", "<html><script>alert(1)</script>"); w.Code != 422 {
		t.Error("kein Bild, trotzdem angenommen:", w.Code)
	}
	if w := upload("logo", strings.Repeat("x", maxImage+1)); w.Code != 422 {
		t.Error("zu groß, trotzdem angenommen:", w.Code)
	}
	if w := upload("logo", `<svg xmlns="http://www.w3.org/2000/svg"/>`); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	address := s.srv.look().Logo
	if body := s.do("GET", "/Ada", "").Body.String(); address == "" || !strings.Contains(body, `src="`+address+`"`) {
		t.Error("Logo fehlt:", address)
	}
	w := s.do("GET", address, "")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Error(w.Code, w.Header())
	}
	if w := upload("symbol", `<svg xmlns="http://www.w3.org/2000/svg"/>`); w.Code != 303 {
		t.Fatal(w.Code)
	}
	if w := s.do("GET", "/-/manifest.webmanifest", ""); !strings.Contains(w.Body.String(), "/-/bild/symbol?v=") {
		t.Error(w.Body)
	}

	if err := os.MkdirAll(s.srv.custom, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.srv.custom, customCSS), []byte("a{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.srv.looks.Store(nil) // nicht auf die nächste Prüfung warten
	css := s.srv.look().CSS
	if body := s.do("GET", "/Ada", "").Body.String(); css == "" || !strings.Contains(body, css) {
		t.Error("eigene Gestaltung fehlt:", css)
	}
	if w := s.do("GET", css, ""); w.Body.String() != "a{}" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Error(w.Body, w.Header())
	}
	if w := s.do("GET", "/-/eigen/geheim.txt", ""); w.Code != 404 {
		t.Error(w.Code)
	}
}

func TestSearchEnginesAndFeeds(t *testing.T) {
	s := newSite(t)
	s.save("Ada & Co", "Text")
	s.who = ""
	if w := s.do("GET", "/robots.txt", ""); !strings.Contains(w.Body.String(), "Disallow: /\n") {
		t.Error(w.Body)
	}
	if w := s.do("GET", "/Ada%20&%20Co", ""); w.Header().Get("X-Robots-Tag") != "noindex" {
		t.Error("Seite ist für Suchmaschinen offen")
	}
	if w := s.do("GET", "/sitemap.xml", ""); w.Code != 404 {
		t.Error(w.Code)
	}
	if err := s.svc.ChangeSettings(context.Background(), func(c *config.Settings) { c.SearchEngines = true }); err != nil {
		t.Fatal(err)
	}
	if w := s.do("GET", "/robots.txt", ""); !strings.Contains(w.Body.String(), "Sitemap: http://example.com/sitemap.xml") {
		t.Error(w.Body)
	}
	if w := s.do("GET", "/Ada%20&%20Co", ""); w.Header().Get("X-Robots-Tag") != "" {
		t.Error("Seite bleibt gesperrt")
	}
	if w := s.do("GET", "/sitemap.xml", ""); !strings.Contains(w.Body.String(), "<loc>http://example.com/Ada%20&amp;%20Co</loc>") {
		t.Error(w.Body)
	}
	for _, kind := range []string{"rss", "atom"} {
		w := s.do("GET", "/-/aenderungen."+kind, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "Ada &amp; Co (neu)") || !strings.Contains(w.Body.String(), "http://example.com/-/aenderung/1") {
			t.Error(kind, w.Code, w.Body)
		}
		if w := s.do("GET", "/-/aenderungen."+kind, "", "If-None-Match", w.Header().Get("ETag")); w.Code != 304 {
			t.Error(kind, w.Code)
		}
	}
	set := s.users.Settings()
	set.Read = accounts.Registered
	if err := s.users.SetSettings(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	if w := s.do("GET", "/robots.txt", ""); !strings.Contains(w.Body.String(), "Disallow: /\n") {
		t.Error("geschlossenes Wiki lädt Suchmaschinen ein")
	}
	if w := s.do("GET", "/-/aenderungen.rss", ""); w.Code == 200 {
		t.Error("Änderungen sind ohne Leserecht sichtbar")
	}
}

func TestMaintenance(t *testing.T) {
	s := newSite(t)
	leer := s.save("Leer", "---\nOrt: Prag\n---\n\n  \n")
	voll := s.save("Ada", "## Leben\n\n[[Fehlt]] [[Fehlt]] [[Leer]]\n[[Ada#Leben]] [[#Tod]]")
	s.save("Bob", "[[Fehlt]] [[Doppelt]] [[Ada#Werk]]")
	s.save("Quellen/A/Doppelt", "x")
	s.save("Quellen/B/Doppelt", "x")
	s.expect("/-/wartung", 200, "Seiten analysieren", "!6 Stellen", `!name="seite"`)
	s.expect("/-/wartung?analyse=leer", 200, `value="`+itoa(leer)+`"`, `!value="`+itoa(voll)+`"`, "1 Eigenschaft", "verlinkt auf 1 Seite")
	s.expect("/-/wartung?analyse=links", 200, "6 Stellen", "nicht eindeutig, 2 Seiten", "Ada#Tod", "Ada#Werk", "!Ada#Leben", `href="/Ada#verweis-1"`)
	if w := s.do("POST", "/-/wartung", form("seite", itoa(voll))); w.Code != 422 {
		t.Error("Seite mit Text gelöscht:", w.Code)
	}
	if w := s.do("POST", "/-/wartung", form("seite", itoa(leer))); w.Code != 303 {
		t.Error(w.Code)
	}
	if _, ok := s.svc.Versions.Find("Leer"); ok {
		t.Error("leere Seite ist noch da")
	}
	s.expect("/-/sicherheit", 200, "keine Sicherung aus den letzten zwei Tagen", "nicht verschlüsselt")
	s.expect("/-/hilfe", 200, "Tastenkürzel")
	s.expect("/-/hilfe/formatierung", 200, "Fußnoten", "!Infokasten")
	s.expect("/-/hilfe/einbettungen", 200, "Infokasten")
	s.expect("/-/hilfe/xyz", 404)
	s.expect("/-/einstellungen", 200, "Persönlicher Bereich", "Server-Bereich")
	s.who = "reg"
	s.expect("/-/einstellungen", 200, "Persönlicher Bereich", "!Server-Bereich")
}

func TestDownload(t *testing.T) {
	s := newSite(t)
	page := s.save("Quellen/Ä b", "---\nOrt: Prag\n---\nText")
	ctx := context.Background()
	by := accounts.User{ID: 2, Name: "frei"}
	first, err := s.srv.talk.Write(ctx, by, page, 0, "Bleibt", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.srv.talk.Write(ctx, by, page, first, "Geheimnis", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.srv.talk.Delete(ctx, by, second); err != nil {
		t.Fatal(err)
	}
	unpack := func(body string) map[string]string {
		w := s.do("POST", "/-/herunterladen", body)
		z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
		if err != nil {
			t.Fatal(w.Code, err)
		}
		out := map[string]string{}
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(r)
			out[f.Name] = string(raw)
		}
		return out
	}
	if got := unpack(""); len(got) != 1 || got["seiten/Quellen/Ä b.md"] != "---\nOrt: Prag\n---\nText" {
		t.Error(got)
	}
	got := unpack("kommentare=ja")
	text, data := got["kommentare/Quellen/Ä b.md"], got["kommentare.json"]
	if !strings.Contains(text, "frei") || !strings.Contains(text, "Bleibt") || !strings.Contains(text, "wurde gelöscht") || !strings.Contains(data, `"geloescht": true`) || strings.Contains(text+data, "Geheimnis") {
		t.Error(text, data)
	}
	if left, _ := filepath.Glob(filepath.Join(s.srv.temp, ".herunterladen-*")); len(left) != 0 {
		t.Error("Reste:", left)
	}
}

const browser = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"

func TestStatistics(t *testing.T) {
	s := newSite(t)
	s.save("_wiki/Startseite", "Hallo")
	s.save("Ada", "Text")
	report := func(who, path, agent string) {
		s.who = who
		if w := s.do("POST", "/-/api/aufruf", `{"path":"`+path+`","connect":1,"server":2,"transfer":3,"build":1994,"total":2000}`, "User-Agent", agent); w.Code != 204 {
			t.Error(w.Code)
		}
	}
	report("", "/Ada", browser)
	report("", "/ada", browser)
	report("", "/", browser)
	report("reg", "/Ada", browser)
	report("reg", "/-/suche", browser)
	report("reg", "/-/konto", browser)
	report("", "/Ada", "Googlebot/2.1")
	report("", "/Gibt es nicht", browser)
	report("", "kaputt", browser)
	s.who = "admin"
	days, err := s.srv.stats.Days(context.Background(), s.srv.stats.Last(1))
	if d := days[0]; err != nil || d.Views != 3 || d.SignedInViews != 2 || d.Visitors != 1 || d.SignedInVisitors != 1 || d.Loads != 6 {
		t.Errorf("%+v %v", d, err)
	}
	s.expect("/-/statistik", 200, "Aufrufe je Tag", `<a href="/Ada">Ada</a>`, time.Now().UTC().Format("02.01.2006"))
	s.expect("/-/statistik/seiten?tage=7", 200, `<a href="/Ada">Ada</a>`, `<a href="/">_wiki/Startseite</a>`)
	s.expect("/-/statistik/ladezeiten", 200, "2.000 ms", "Konto und Verwaltung", `!href="/-/konto">/-/konto`)
	s.expect("/-/statistik/betrieb", 200, "Serverfehler")
	s.expect("/-/statistik/xyz", 404)
}
