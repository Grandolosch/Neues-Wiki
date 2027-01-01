package web

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/talk"
)

func (s *site) as(who string) *site { s.who = who; return s }

func (s *site) has(path string, yes bool, parts ...string) {
	s.t.Helper()
	w := s.do("GET", path, "")
	for _, p := range parts {
		if strings.Contains(w.Body.String(), p) != yes {
			s.t.Errorf("%s als %q: %q vorhanden=%t, erwartet %t (Status %d)", path, s.who, p, !yes, yes, w.Code)
		}
	}
}

// write schreibt einen Kommentar und liefert seine Nummer.
func (s *site) write(page, answers int64, text string) string {
	s.t.Helper()
	target, what := "/-/kommentar/neu", ""
	if answers != 0 {
		target, what = "/-/kommentar/"+itoa(answers), "antworten"
	}
	w := s.do("POST", target, form("seite", itoa(page), "tun", what, "text", text))
	_, id, ok := strings.Cut(w.Header().Get("Location"), "#k-")
	if w.Code != 303 || !ok {
		s.t.Fatalf("Kommentar als %q: %d %q", s.who, w.Code, w.Header().Get("Location"))
	}
	return id
}

func num(id string) int64 { n, _ := strconv.ParseInt(id, 10, 64); return n }

func TestComments(t *testing.T) {
	s := newSite(t)
	page := s.save("Ada", "Text") // von admin
	s.save("Quellen/Brief", "x")
	s.as("").has("/Ada", true, "Melde dich an")
	s.has("/Ada", false, "<textarea")
	etag := s.do("GET", "/Ada", "").Header().Get("ETag")

	first := s.as("reg").write(page, 0, "Hallo <b>Welt</b>\r\nsiehe [[brief|den Brief]], [[Fehlt#A b]] und https://example.com/a?b=1&c=2.")
	if again := s.write(page, 0, "Hallo <b>Welt</b>\nsiehe [[brief|den Brief]], [[Fehlt#A b]] und https://example.com/a?b=1&c=2."); again != first {
		t.Error("doppelter Klick ergab zwei Kommentare")
	}
	s.as("")
	if w := s.do("GET", "/Ada", "", "If-None-Match", etag); w.Code != 200 {
		t.Error("alter Stand trotz neuem Kommentar:", w.Code)
	}
	s.has("/Ada", true, "Hallo &lt;b&gt;Welt&lt;/b&gt;\nsiehe", `<a href="/Quellen/Brief">den Brief</a>`, `href="/Fehlt#a-b" class="fehlt"`,
		`<a href="https://example.com/a?b=1&amp;c=2" rel="nofollow ugc noopener" target="_blank">https://example.com/a?b=1&amp;c=2</a>.`, `Kommentare <span>1</span>`)
	s.has("/Ada", false, "Antworten", "Ändern")

	// admin hat die Seite geschrieben und erfährt davon, frei nicht.
	s.as("admin").has("/", true, "Neue Kommentare: 1")
	s.as("frei").has("/", false, "Neue Kommentare")
	s.as("admin").has("/-/meine-aenderungen", true, "Hallo &lt;b&gt;", `class="nachricht neu"`, `<a href="/Ada">Ada</a>`)
	s.has("/", false, "Neue Kommentare")
	s.has("/-/meine-aenderungen", false, `class="nachricht neu"`)

	// Antworten: der Beantwortete und der Erste der Gruppe erfahren davon.
	second := s.as("frei").write(page, num(first), "Antwort eins")
	third := s.as("admin").write(page, num(second), "Antwort auf Antwort")
	c, err := s.srv.talk.Comment(context.Background(), num(third))
	if err != nil || c.Parent != num(first) || c.Answers != num(second) {
		t.Error(c, err)
	}
	s.as("reg").has("/", true, "Neue Antworten: 2", `<b>2</b>`)
	s.as("frei").has("/", true, "Neue Antworten: 1")
	s.has("/-/meine-kommentare", true, "Antwort auf Antwort", `class="marke-neu"`)
	s.has("/-/meine-kommentare", false, `class="marke-neu"`)
	s.has("/", false, "Neue Antworten")
	// Auch der Sprung zu einem Kommentar zählt als gelesen.
	s.as("reg")
	if w := s.do("GET", "/-/kommentar/"+second, ""); w.Header().Get("Location") != "/Ada#k-"+second {
		t.Error(w.Code, w.Header())
	}
	s.has("/", true, "Neue Antworten: 1")

	// Ändern und löschen: eigene, Admins alle.
	post := func(id string, fields ...string) *httptest.ResponseRecorder {
		return s.do("POST", "/-/kommentar/"+id, form(fields...))
	}
	if w := post(second, "tun", "aendern", "text", "gekapert"); w.Code != 422 || !strings.Contains(w.Body.String(), "gekapert") {
		t.Error("fremden Kommentar geändert oder Text verloren:", w.Code)
	}
	if w := post(second, "tun", "loeschen", "sicher", "ja"); w.Code != 422 {
		t.Error("fremden Kommentar gelöscht:", w.Code)
	}
	post(first, "tun", "aendern", "text", "Neuer Text")
	s.has("/Ada", true, "Neuer Text", "(bearbeitet)")
	if w := post("neu", "seite", itoa(page), "text", strings.Repeat("ä", talk.MaxText+1)); w.Code != 422 || !strings.Contains(w.Body.String(), "zu lang") {
		t.Error(w.Code)
	}
	if w := post("neu", "seite", itoa(page), "text", " \n "); w.Code != 422 {
		t.Error(w.Code)
	}
	if w := post(first, "tun", "loeschen"); w.Code != 422 {
		t.Error("ohne Bestätigung gelöscht")
	}
	post(first, "tun", "loeschen", "sicher", "ja")
	s.has("/Ada", true, "Dieser Kommentar wurde gelöscht", "Antwort eins", `Kommentare <span>2</span>`)
	s.has("/Ada", false, "Neuer Text")
	if w := post(first, "tun", "antworten", "text", "x"); w.Code != 422 {
		t.Error("Antwort auf gelöschten Kommentar:", w.Code)
	}
	// Die neue Antwort bleibt erreichbar, auch wenn der eigene Kommentar weg ist.
	s.has("/", true, "Neue Antworten: 1")
	s.has("/-/meine-kommentare", true, "Antwort auf Antwort")
	s.has("/", false, "Neue Antworten")
	s.as("admin")
	post(second, "tun", "aendern", "text", "vom Admin geändert")
	s.has("/Ada", true, "vom Admin geändert")

	// Systemseiten und abgeschaltete Arten haben keine Kommentare.
	sys := s.save("_wiki/Startseite", "Hallo")
	s.has("/", false, `id="kommentare"`)
	if w := post("neu", "seite", itoa(sys), "text", "x"); w.Code != 422 {
		t.Error(w.Code)
	}
	s.srv.cfg().Kinds[1].NoComments = true
	s.has("/Quellen/Brief", false, `id="kommentare"`)
}

// Kommentare hängen an der Seite, nicht an ihrem Namen.
func TestCommentsFollowTheirPage(t *testing.T) {
	s := newSite(t)
	page, other := s.save("Ada", "Text"), s.save("Ziel", "Text")
	id := s.as("reg").write(page, 0, "bleibt")
	s.as("admin")
	s.do("POST", "/-/umbenennen/Ada", form("id", itoa(page), "name", "Ordner/Ada L"))
	s.has("/Ordner/Ada%20L", true, "bleibt")
	s.as("reg").has("/-/meine-kommentare", true, "Ordner/Ada L", "bleibt")
	if w := s.do("GET", "/-/kommentar/"+id, ""); w.Header().Get("Location") != "/Ordner/Ada%20L#k-"+id {
		t.Error(w.Header())
	}
	s.as("admin").has("/-/kommentare", true, "Ohne Zielseite (0)")
	s.do("POST", "/-/loeschen/x", form("id", itoa(page)))
	head := s.svc.Versions.Head()
	s.has("/-/kommentare?ohne-seite", true, "Ohne Zielseite (1)", "Ordner/Ada L")
	s.as("reg").has("/-/meine-kommentare", true, "Seite gibt es nicht mehr", "bleibt")
	if w := s.do("GET", "/-/kommentar/"+id, ""); w.Code != 404 {
		t.Error(w.Code)
	}
	// Wiederhergestellt sind sie von selbst wieder da.
	s.as("admin").do("POST", "/-/aenderung/"+strconv.Itoa(head), "")
	s.has("/Ordner/Ada%20L", true, "bleibt")
	if w := s.do("POST", "/-/kommentare", form("von", itoa(page), "ziel", "Ziel")); w.Code != 422 {
		t.Error("Kommentare einer vorhandenen Seite verschoben")
	}
	s.do("POST", "/-/loeschen/x", form("id", itoa(page)))
	if w := s.do("POST", "/-/kommentare", form("von", itoa(page), "ziel", "Gibt es nicht")); w.Code != 422 || !strings.Contains(w.Body.String(), `value="Gibt es nicht"`) {
		t.Error(w.Code)
	}
	s.do("POST", "/-/kommentare", form("von", itoa(page), "ziel", "ziel"))
	s.has("/Ziel", true, "bleibt")
	s.has("/-/kommentare", true, "Ohne Zielseite (0)")
	if n := s.srv.talk.State(other).Count; n != 1 {
		t.Error(n)
	}
	// Ohne Konto bleibt der Kommentar mit seinem Namen stehen.
	s.do("POST", "/-/benutzer/3/loeschen", form("sicher", "ja"))
	s.has("/Ziel", true, "<strong>reg</strong>", "bleibt")
	s.as("frei").has("/Ziel", false, "Ändern</summary>")
}

func TestManyComments(t *testing.T) {
	s := newSite(t)
	page := s.save("Ada", "Text")
	var ids []string
	for i := range threadsPerPage + 5 {
		ids = append(ids, s.write(page, 0, "Nummer "+strconv.Itoa(i)+"."))
	}
	s.has("/Ada", true, "Nummer 54.", "Nummer 35.", `href="/-/kommentare/Ada"`)
	s.has("/Ada", false, "Nummer 34.")
	s.has("/-/kommentare/Ada", true, "Nummer 5.", "?blatt=2")
	s.has("/-/kommentare/Ada?blatt=2", true, "Nummer 4.")
	for i, want := range map[int]string{54: "/Ada", 35: "/Ada", 34: "/-/kommentare/Ada?blatt=1", 5: "/-/kommentare/Ada?blatt=1", 4: "/-/kommentare/Ada?blatt=2"} {
		if l := s.do("GET", "/-/kommentar/"+ids[i], "").Header().Get("Location"); l != want+"#k-"+ids[i] {
			t.Error(i, l)
		}
	}
}

// Kommentieren setzt voraus, dass jemand die Seite lesen darf.
func TestCommentsNeedReading(t *testing.T) {
	s := newSite(t)
	page := s.save("Ada", "Text")
	id := s.as("reg").write(page, 0, "geheim genug")
	set := s.users.Settings()
	set.Read = accounts.Approved
	if err := s.users.SetSettings(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/-/kommentar/" + id, "/-/kommentare/Ada", "/-/meine-kommentare", "/-/meine-aenderungen"} {
		if w := s.do("GET", path, ""); w.Code != 403 {
			t.Error(path, w.Code)
		}
	}
	if w := s.do("POST", "/-/kommentar/neu", form("seite", itoa(page), "text", "x")); w.Code != 403 {
		t.Error(w.Code)
	}
	if w := s.do("GET", "/-/tickets", ""); w.Code != 200 { // Hilfe bekommt trotzdem jeder
		t.Error(w.Code)
	}
}

func TestTickets(t *testing.T) {
	s := newSite(t)
	post := func(path string, fields ...string) *httptest.ResponseRecorder {
		t.Helper()
		return s.do("POST", path, form(fields...))
	}
	w := s.as("reg").do("POST", "/-/tickets/neu", form("betreff", "Zugang <x>", "text", "Vertraulich: 4711"))
	if w.Header().Get("Location") != "/-/tickets/1?hinweis=gesendet" {
		t.Fatal(w.Code, w.Header())
	}
	if w := post("/-/tickets/neu", "betreff", "Zugang <x>", "text", "Vertraulich: 4711"); w.Header().Get("Location") != "/-/tickets/1?hinweis=gesendet" {
		t.Error("doppelter Klick ergab zwei Tickets")
	}
	s.has("/-/tickets", true, "Zugang &lt;x&gt;", "offen")
	s.has("/-/tickets/1", true, "4711", "Ticket zurückziehen")

	// Ein anderes Konto sieht und kann nichts, auch nicht über die Adresse.
	s.as("frei").has("/-/tickets", false, "Zugang")
	s.has("/", false, "Support-Tickets: ")
	for _, id := range []string{"1", "99"} { // vorhanden und nicht vorhanden sehen gleich aus
		if w := s.do("GET", "/-/tickets/"+id, ""); w.Code != 404 || strings.Contains(w.Body.String(), "4711") {
			t.Error(id, w.Code)
		}
		for _, what := range []string{"antworten", "notiz", "beenden", "loeschen"} {
			if w := post("/-/tickets/"+id, "tun", what, "text", "Störung", "sicher", "ja"); w.Code != 404 {
				t.Error(id, what, w.Code)
			}
		}
	}
	if w := post("/-/tickets/neu", "konto", "3", "betreff", "x", "text", "y"); w.Code != 403 {
		t.Error("Gespräch mit fremdem Konto begonnen:", w.Code)
	}

	// Admins bekommen es angezeigt und schreiben eine Notiz.
	s.as("admin").has("/", true, "Support-Tickets: 1")
	s.has("/-/tickets", true, "Zugang &lt;x&gt;", "reg", `<b class="marke-neu">1</b>`)
	s.has("/-/tickets/1", true, "4711", "Interne Notiz speichern")
	s.has("/", false, "Support-Tickets: ")
	post("/-/tickets/1", "tun", "notiz", "text", "Vorsicht, intern")
	s.has("/-/tickets/1", true, "Vorsicht, intern")
	s.as("reg").has("/", false, "Support-Tickets: ")
	s.has("/-/tickets/1", false, "intern", "Störung")
	s.has("/-/tickets/1", true, "Ticket zurückziehen") // eine Notiz ist keine Antwort
	if w := post("/-/tickets/1", "tun", "notiz", "text", "x"); w.Code != 422 {
		t.Error("Besitzer schreibt Notiz:", w.Code)
	}

	// Antwort, erledigt, wieder geöffnet, geschlossen, gelöscht.
	s.as("admin").do("POST", "/-/tickets/1", form("tun", "antworten", "text", "Gern geholfen"))
	if w := post("/-/tickets/1", "tun", "loeschen", "sicher", "ja"); w.Code != 422 {
		t.Error("offenes Ticket gelöscht:", w.Code)
	}
	post("/-/tickets/1", "tun", "beenden")
	s.has("/-/tickets", false, "Zugang")
	s.has("/-/tickets?archiv", true, "Zugang", "erledigt")
	s.as("reg").has("/", true, "Support-Tickets: 2")
	s.has("/-/tickets/1", true, "Gern geholfen", "als erledigt archiviert")
	post("/-/tickets/1", "tun", "antworten", "text", "Doch noch etwas")
	s.has("/-/tickets/1", true, "wieder geöffnet", "Ticket schließen")
	s.as("admin").has("/", true, "Support-Tickets: 2")
	s.as("reg").do("POST", "/-/tickets/1", form("tun", "beenden"))
	s.as("admin").has("/", false, "Support-Tickets: ")
	s.as("reg")
	if w := post("/-/tickets/1", "tun", "loeschen", "sicher", "ja"); w.Code != 422 {
		t.Error("Besitzer löscht:", w.Code)
	}
	s.as("admin").has("/-/tickets?archiv", true, "geschlossen")
	post("/-/tickets/1", "tun", "loeschen", "sicher", "ja")
	s.has("/-/tickets?archiv", false, "Zugang")

	// Admin beginnt ein Gespräch. Nummern werden nicht neu vergeben.
	if w := post("/-/tickets/neu", "konto", "2", "betreff", "Frage an dich", "text", "Hallo"); w.Header().Get("Location") != "/-/tickets/2?hinweis=gesendet" {
		t.Error(w.Code, w.Header())
	}
	s.as("frei").has("/", true, "Support-Tickets: 1")
	s.has("/-/tickets/2", true, "Hallo", "Ticket schließen")
	s.as("reg").has("/-/tickets", false, "Frage an dich")

	// Wer Admin war, sieht fremde Tickets danach nicht mehr. Wer es wird,
	// sieht Notizen zum eigenen Ticket nicht.
	s.as("admin").do("POST", "/-/tickets/2", form("tun", "notiz", "text", "intern zwei"))
	s.do("POST", "/-/api/benutzer/2", `{"field":"admin","on":true}`)
	s.as("frei").has("/-/tickets/2", false, "intern zwei")
	s.do("POST", "/-/tickets/2", form("tun", "beenden"))
	s.has("/-/tickets/2", true, "geschlossen")
}
