package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
)

func form(v ...string) string {
	q := url.Values{}
	for i := 0; i < len(v); i += 2 {
		q.Set(v[i], v[i+1])
	}
	return q.Encode()
}

var roles = []string{"", "reg", "frei", "admin"}

// denied erkennt die Hinweisseite, die Weiterleitung zur Anmeldung und die
// Fehlermeldungen für die Oberfläche.
func denied(w *httptest.ResponseRecorder) bool {
	return w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized ||
		strings.HasPrefix(w.Header().Get("Location"), "/-/anmelden?weiter=")
}

// Jede Adresse des Wikis, jede Stufe: Unterhalb des nötigen Rechts kommt
// niemand durch, ab dort jeder.
func TestEveryRouteChecksItsRight(t *testing.T) {
	s := newSite(t)
	s.save("Ada", "Text")
	for _, rt := range s.srv.routes() {
		method, path, _ := strings.Cut(rt.pattern, " ")
		if path == assetPrefix || path == "/-/abmelden" {
			continue
		}
		path = strings.NewReplacer("{path...}", "Ada", "{nr}", "1", "{id}", "1", "{name}", "x").Replace(path)
		first := map[need]int{open: 0, toRead: 0, signedIn: 1, toComment: 1, toWrite: 2, toUpload: 2, adminOnly: 3}[rt.need]
		for level, who := range roles {
			s.who = who
			if w := s.do(method, path, ""); denied(w) != (level < first) {
				t.Errorf("%s als %q: Status %d nach %q", rt.pattern, who, w.Code, w.Header().Get("Location"))
			}
		}
	}
	s.who = "admin"
	for _, path := range []string{"/-/einstellungen", "/-/einstellungen/anwendung", "/-/einstellungen/bearbeitung", "/-/einstellungen/seitenleiste", "/-/herunterladen", "/-/statistik", "/-/statistik/betrieb"} {
		s.expect(path, 200, "<h1>")
	}
}

// Die Rechtetabelle aus Funktionsumfang.md, Abschnitt 2, soweit es die
// Funktionen schon gibt. Geprüft wird die Wirkung, nicht nur die Antwort.
func TestRightsTable(t *testing.T) {
	s := newSite(t)
	page := s.save("Ada", "eins")
	s.save("_wiki/Startseite", "Hallo")
	id := strconv.FormatInt(page, 10)
	head := func() int { return s.svc.Versions.Head() }
	base := func(path string) string {
		f, _ := s.svc.Versions.Find(path)
		return `{"id":` + strconv.FormatInt(f.ID, 10) + `,"base":` + strconv.Itoa(f.Nr) + `,"path":"` + path + `","text":"` + strconv.Itoa(head()) + `"}`
	}
	changes := func(do func() *httptest.ResponseRecorder) func() bool {
		return func() bool { before := head(); do(); return head() > before }
	}
	rows := []struct {
		what  string
		first int // ab dieser Stufe erlaubt
		can   func() bool
	}{
		{"Seiten ansehen", 0, func() bool { return s.do("GET", "/Ada", "").Code == 200 }},
		{"Verzeichnisse ansehen", 0, func() bool { return s.do("GET", "/-/alle/1", "").Code == 200 }},
		{"Netze ansehen", 0, func() bool {
			return s.do("GET", "/-/api/netz/Ada", "").Code == 200 && s.do("GET", "/-/netz", "").Code == 200
		}},
		{"Legende ansehen", 0, func() bool { return s.do("GET", "/-/legende", "").Code == 200 }},
		{"Farben, Muster und Orte der Legende ändern", 3, func() bool {
			return s.do("POST", "/-/legende/region", form("name", "Region "+s.who, "farbe", "30")).Code == 303
		}},
		{"Versionen ansehen", 0, func() bool { return s.do("GET", "/-/version/"+id+"/1", "").Code == 200 }},
		{"Persönliche Einstellungen", 1, func() bool { return s.do("GET", "/-/konto", "").Code == 200 }},
		{"Kommentieren", 1, func() bool {
			before := s.srv.talk.State(page).Count
			s.do("POST", "/-/kommentar/neu", form("seite", id, "text", "von "+s.who))
			return s.srv.talk.State(page).Count > before
		}},
		{"Fremde Kommentare bearbeiten", 3, func() bool {
			c, err := s.srv.talk.Write(context.Background(), accounts.User{ID: 2, Name: "frei"}, page, 0, "fremd für "+s.who, nil)
			if s.who == "frei" {
				c, err = s.srv.talk.Write(context.Background(), accounts.User{ID: 1, Name: "admin"}, page, 0, "vom Admin", nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			return s.do("POST", "/-/kommentar/"+itoa(c), form("tun", "aendern", "text", "geändert "+s.who)).Code == 303 &&
				s.do("POST", "/-/kommentar/"+itoa(c), form("tun", "loeschen", "sicher", "ja")).Code == 303
		}},
		{"Kommentare des ganzen Wikis verwalten", 3, func() bool { return s.do("GET", "/-/kommentare", "").Code == 200 }},
		{"Support-Tickets schreiben", 1, func() bool {
			return s.do("POST", "/-/tickets/neu", form("betreff", "Von "+s.who, "text", "x")).Code == 303
		}},
		{"Seiten anlegen", 2, changes(func() *httptest.ResponseRecorder {
			return s.do("POST", "/-/api/speichern", `{"path":"Neu `+s.who+`","text":"x"}`)
		})},
		{"Seiten bearbeiten", 2, changes(func() *httptest.ResponseRecorder { return s.do("POST", "/-/api/speichern", base("Ada")) })},
		{"Änderungen rückgängig machen", 2, changes(func() *httptest.ResponseRecorder {
			return s.do("POST", "/-/aenderung/"+strconv.Itoa(head()), "")
		})},
		{"Systemseiten anlegen", 3, changes(func() *httptest.ResponseRecorder {
			return s.do("POST", "/-/api/speichern", `{"path":"_WIKI/Neu `+s.who+`","text":"x"}`)
		})},
		{"Systemseiten bearbeiten", 3, changes(func() *httptest.ResponseRecorder {
			return s.do("POST", "/-/api/speichern", base("_wiki/Startseite"))
		})},
		{"Änderungen an Systemseiten rückgängig machen", 3, func() bool {
			s.save("_wiki/Kurz", "x"+s.who)
			before := head()
			s.do("POST", "/-/aenderung/"+strconv.Itoa(before), "")
			return head() > before
		}},
		{"Editor für Systemseiten", 3, func() bool { return s.do("GET", "/-/bearbeiten/_wiki/Startseite", "").Code == 200 }},
		{"Seiten umbenennen", 3, changes(func() *httptest.ResponseRecorder {
			return s.do("POST", "/-/umbenennen/Ada", form("id", id, "name", "Ada 2"))
		})},
		{"Seiten löschen", 3, changes(func() *httptest.ResponseRecorder { return s.do("POST", "/-/loeschen/Ada", form("id", id)) })},
		{"Benutzer verwalten", 3, func() bool {
			s.do("POST", "/-/benutzer/neu", form("name", "Neu", "email", "x"+s.who+"@example.com"))
			list, err := s.users.Users(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			return len(list) > 3
		}},
		{"Rechte setzen", 3, func() bool { return s.do("POST", "/-/api/benutzer/2", `{"field":"freigegeben","on":true}`).Code == 200 }},
		{"Einstellungen ändern", 3, func() bool {
			s.do("POST", "/-/berechtigungen", form("lesen", "0", "schreiben", "2", "hochladen", "2", "registrierung", "ja", "sofort", "ja"))
			return s.users.Settings().AutoApprove
		}},
	}
	for _, row := range rows {
		for level, who := range roles {
			s.who = who
			if got := row.can(); got != (level >= row.first) {
				t.Errorf("%s als %q: erlaubt=%t", row.what, who, got)
			}
		}
	}

	// Bearbeitungsrechte anfordern kann nur, wer keine hat.
	for _, who := range roles {
		s.who = who
		w := s.do("POST", "/-/konto", form("tun", "rechte"))
		if (w.Header().Get("Location") == "/-/konto?hinweis=angefragt") != (who == "reg") {
			t.Errorf("Rechte anfordern als %q: %d", who, w.Code)
		}
	}
	// Name und Konto des Bearbeiters stehen in der Version.
	if c, _ := s.svc.Versions.Change(3); c.Author != "frei" || c.User != 2 {
		t.Error(c)
	}
}

func TestReadAndWriteLevels(t *testing.T) {
	s := newSite(t)
	s.save("Ada", "geheimer Text")
	s.save("_wiki/Impressum", "Wer wir sind")
	ctx := context.Background()
	for read := accounts.Visitor; read <= accounts.Admin; read++ {
		set := s.users.Settings()
		set.Read = read
		if err := s.users.SetSettings(ctx, set); err != nil {
			t.Fatal(err)
		}
		for level, who := range roles {
			s.who = who
			for _, path := range []string{"/Ada", "/Ordner", "/", "/-/quelltext/Ada", "/-/aenderungen", "/-/aenderung/1", "/-/version/1/1", "/-/alle/1", "/-/herkunft/Ada"} {
				w := s.do("GET", path, "")
				if denied(w) != (level < int(read)) || denied(w) && strings.Contains(w.Body.String(), "geheimer") {
					t.Errorf("Lesen ab %d, %s als %q: %d", read, path, who, w.Code)
				}
			}
			if w := s.do("GET", "/_wiki/Impressum", ""); w.Code != 200 {
				t.Errorf("Impressum als %q: %d", who, w.Code)
			}
		}
	}
	set := s.users.Settings()
	set.Read, set.Write = accounts.Registered, accounts.Admin
	if err := s.users.SetSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	s.who = "frei"
	if w := s.do("POST", "/-/api/speichern", `{"path":"X","text":"x"}`); w.Code != 403 {
		t.Error("nur Admins dürfen schreiben:", w.Code)
	}
	// Wo eine Anmeldung genügt, geht es dorthin und danach zur Seite.
	s.who = ""
	if l := s.do("GET", "/Ada?x=1", "").Header().Get("Location"); l != "/-/anmelden?weiter=%2FAda%3Fx%3D1" {
		t.Error(l)
	}
}

func TestLoginAndLogout(t *testing.T) {
	s := newSite(t)
	s.save("Ada", "Text")
	s.who = ""
	login := func(next string) *httptest.ResponseRecorder {
		return s.do("POST", "/-/anmelden", form("email", "FREI@example.com", "passwort", "geheim-frei", "weiter", next, "bleiben", "ja"))
	}
	for next, want := range map[string]string{
		"/Ada": "/Ada?hinweis=angemeldet", "/-/vergleich/1?von=1": "/-/vergleich/1?von=1&hinweis=angemeldet",
		"https://boese.example": "/?", "//boese.example": "/?", `/\boese.example`: "/?", "javascript:alert(1)": "/?", "/\tx": "/?", "": "/?",
	} {
		if l := login(next).Header().Get("Location"); !strings.HasPrefix(l, want) {
			t.Errorf("%q führt nach %q", next, l)
		}
	}
	c := login("/").Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge < 29*24*3600 || len(c.Value) != 43 {
		t.Error(c)
	}
	s.cookies["neu"], s.who = c.Name+"="+c.Value, "neu"
	etag := s.do("GET", "/Ada", "").Header().Get("ETag")
	if w := s.do("GET", "/-/konto", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Freigegeben") {
		t.Error(w.Code)
	}
	if w := s.do("POST", "/-/abmelden", ""); w.Result().Cookies()[0].MaxAge != -1 || w.Header().Get("Clear-Site-Data") == "" {
		t.Error(w.Header())
	}
	if w := s.do("GET", "/-/konto", ""); w.Code != http.StatusSeeOther {
		t.Error("nach dem Abmelden noch angemeldet:", w.Code)
	}
	// Eine Seite im Zwischenspeicher zeigt nicht mehr die alte Anmeldung.
	if w := s.do("GET", "/Ada", "", "If-None-Match", etag); w.Code != 200 {
		t.Error(w.Code)
	}
	if w := s.do("POST", "/-/anmelden", form("email", "frei@example.com", "passwort", "falsch")); w.Code != 422 || !strings.Contains(w.Body.String(), "ist falsch") {
		t.Error(w.Code)
	}
	if w := s.do("POST", "/-/anmelden", form("email", "frei@example.com", "passwort", "geheim-frei"), "Origin", "https://boese.example"); w.Code != 403 {
		t.Error("Anmeldung von fremder Seite:", w.Code)
	}
}

func TestDrafts(t *testing.T) {
	s := newSite(t)
	page := s.save("Ada", "eins")
	id := strconv.FormatInt(page, 10)
	draft := func(body string) {
		t.Helper()
		if w := s.do("POST", "/-/api/entwurf", body); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	open := func(path string) *draftData {
		t.Helper()
		body := s.do("GET", "/-/bearbeiten/"+path, "").Body.String()
		_, rest, _ := strings.Cut(body, `id="w-editor-daten">`)
		raw, _, _ := strings.Cut(rest, "</script>")
		var d editorData
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err, raw)
		}
		return d.Draft
	}
	s.who = "frei"
	draft(`{"id":` + id + `,"base":1,"path":"egal","text":"zwei <b>","cursor":3}`)
	d := open("Ada")
	if d == nil || d.Text != "zwei <b>" || d.Cursor != 3 || d.Stale || !strings.Contains(d.Diff, "&lt;b&gt;") {
		t.Fatal(d)
	}
	// Nur der Besitzer sieht ihn.
	s.who = "admin"
	if open("Ada") != nil || strings.Contains(s.do("GET", "/-/entwuerfe", "").Body.String(), `name="entwurf"`) {
		t.Error("fremder Entwurf sichtbar")
	}
	// Er übersteht Umbenennen und nennt spätere Änderungen.
	if w := s.do("GET", "/-/umbenennen/Ada", ""); !strings.Contains(w.Body.String(), "einen ungespeicherten Entwurf") {
		t.Error("Entwurf nicht gemeldet")
	}
	s.do("POST", "/-/umbenennen/Ada", form("id", id, "name", "Ada L"))
	s.who = "frei"
	if d := open("Ada%20L"); d == nil || !d.Stale {
		t.Error(d)
	}
	// Auch bei einer gelöschten Seite ist er noch da.
	s.who = "admin"
	s.do("POST", "/-/loeschen/x", form("id", id))
	s.who = "frei"
	if d := open("Ada%20L"); d == nil || d.ID != page || !d.Stale {
		t.Error(d)
	}
	// Nach dem Speichern verschwindet er.
	if w := s.do("POST", "/-/api/speichern", `{"id":`+id+`,"base":3,"path":"Ada L","text":"fertig"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if d := open("Ada%20L"); d != nil {
		t.Error(d)
	}
	// Neue Seite, die inzwischen jemand anderes anlegt: Der Text wird gesichert.
	draft(`{"path":"Neu","text":"meins"}`)
	s.save("Neu", "deins")
	if d := open("Neu"); d == nil || d.ID != 0 || !d.Stale {
		t.Error(d)
	}
	if w := s.do("POST", "/-/api/speichern", `{"path":"Neu","text":"meins 2"}`); w.Code != 409 {
		t.Error(w.Code)
	}
	if d := open("Neu"); d == nil || d.Text != "meins 2" {
		t.Error(d)
	}
	if w := s.do("GET", "/-/entwuerfe", ""); !strings.Contains(w.Body.String(), `name="entwurf" value="0/Neu"`) {
		t.Error("Liste unvollständig")
	}
	s.do("POST", "/-/entwuerfe", form("entwurf", "0/Neu"))
	if d := open("Neu"); d != nil {
		t.Error(d)
	}
}

func TestAdminPages(t *testing.T) {
	s := newSite(t)
	s.who = "frei"
	s.do("POST", "/-/api/speichern", `{"path":"P","text":"eins"}`)
	s.do("POST", "/-/api/speichern", `{"id":1,"base":1,"text":"zwei"}`)
	s.do("POST", "/-/api/speichern", `{"id":1,"base":2,"text":"drei"}`)
	s.who = "reg"
	s.do("POST", "/-/konto", form("tun", "rechte"))
	s.who = "admin"
	want := func(w *httptest.ResponseRecorder, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(w.Body.String(), p) {
				t.Errorf("%q fehlt (%d) in\n%s", p, w.Code, w.Body)
			}
		}
	}
	want(s.do("GET", "/-/benutzer/2/bearbeitungen", ""), "3 Änderungen zusammengefasst", "<ins>drei</ins>")
	want(s.do("GET", "/", ""), "Rechteanfragen: 1")
	want(s.do("GET", "/-/anfragen", ""), "reg@example.com")
	s.do("POST", "/-/anfragen", form("anfrage", "1", "tun", "ablehnen", "grund", "Bitte <erst> vorstellen"))
	want(s.do("POST", "/-/anfragen", form("anfrage", "1", "tun", "annehmen")), "schon beantwortet")
	s.who = "reg"
	want(s.do("GET", "/-/konto", ""), "Rechteanfrage abgelehnt", "Bitte &lt;erst&gt; vorstellen", "Bearbeitungsrechte anfordern")
	s.who = "admin"
	want(s.do("POST", "/-/benutzer/1/loeschen", form("sicher", "ja")), "Dein eigenes Konto")
	want(s.do("POST", "/-/benutzer/2/loeschen", ""), "bestätige das Löschen")
	want(s.do("POST", "/-/api/benutzer/1", `{"field":"admin","on":false}`), "Mindestens ein Admin")
	want(s.do("POST", "/-/api/benutzer/1", `{"field":"freigegeben","on":false}`), "Entziehe zuerst")
	s.do("POST", "/-/gruppen", form("name", "Archiv"))
	want(s.do("POST", "/-/gruppen", form("name", "ARCHIV")), "gibt es schon")
	want(s.do("POST", "/-/api/benutzer/2", `{"field":"gruppe","group":1}`), `"group":1`)
	want(s.do("POST", "/-/api/benutzer/2", `{"field":"gruppe","group":9}`), "gibt es nicht mehr")
	want(s.do("GET", "/-/benutzer?sortierung=datum", ""), "Archiv", "Ohne Gruppe")
	want(s.do("POST", "/-/berechtigungen", form("lesen", "0", "schreiben", "2", "hochladen", "2", "bestaetigen", "ja")), "erst bestätigen")
	want(s.do("POST", "/-/mail", form("server", "smtp.example.com", "anschluss", "0", "sicherheit", "tls", "absender", "a@example.com")), "ungültig")
	s.do("POST", "/-/mail", form("server", "smtp.example.com", "anschluss", "587", "sicherheit", "starttls", "absender", "a@example.com", "benutzer", "a", "passwort", "streng-geheim"))
	if w := s.do("GET", "/-/mail", ""); strings.Contains(w.Body.String(), "streng-geheim") || !strings.Contains(w.Body.String(), "Testmail senden") {
		t.Error("Passwort des Postausgangs wird angezeigt oder die Angaben fehlen")
	}
	want(s.do("POST", "/-/mail", form("server", "boese.example.com", "anschluss", "587", "sicherheit", "starttls", "absender", "a@example.com", "benutzer", "a")), "gib das Passwort")
	s.do("POST", "/-/benutzer/2/loeschen", form("sicher", "ja"))
	want(s.do("GET", "/-/verlauf/P", ""), "frei") // sein Name bleibt in den Versionen
	s.who = "frei"
	if w := s.do("POST", "/-/api/speichern", `{"path":"Q","text":"x"}`); w.Code != 401 {
		t.Error("gelöschtes Konto schreibt noch:", w.Code)
	}
}
