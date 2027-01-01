package web

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func (s *site) expect(path string, status int, parts ...string) string {
	s.t.Helper()
	w := s.do("GET", path, "")
	body := w.Body.String()
	if w.Code != status {
		s.t.Errorf("%s: Status %d statt %d", path, w.Code, status)
	}
	main := body[max(0, strings.Index(body, "<main")):]
	for _, p := range parts {
		if want, no := strings.CutPrefix(p, "!"); no == strings.Contains(main, want) {
			s.t.Errorf("%s: %q in\n%s", path, p, main)
		}
	}
	return body
}

func TestFinding(t *testing.T) {
	s := newSite(t)
	s.save("Tycho", "---\nOrt: [Hven, Prag]\n---\nSiehe [[Kepler]] und [[Kepler|ihn]].\n\nAuch [[Quellen/Brief]] und [[Niemand]].")
	s.save("Kepler", "---\nOrt: Prag\nBeruf: \"Astronom: <b>\"\n---\nIn Prag bei [[Tycho]].")
	s.save("Quellen/Brief", "Über [[Tycho]].")

	// Der Admin darf Kategorien über den Text anlegen, andere nicht.
	if c := s.svc.Categories(); len(c) != 2 || c[0].Name != "Ort" || !c[0].Filter || !c[0].For("") || c[0].For("Quellen") {
		t.Errorf("%+v", c)
	}
	s.who = "frei"
	saveAs := func(text string) (int, string) {
		raw, _ := json.Marshal(map[string]any{"path": "Neu", "text": text})
		w := s.do("POST", "/-/api/speichern", string(raw))
		return w.Code, w.Body.String()
	}
	if code, body := saveAs("---\nNeues: x\n---\n"); code != 422 || !strings.Contains(body, "Neue Kategorien legen Admins an") {
		t.Error(code, body)
	}
	if code, body := saveAs("---\nOrt: [Prag, prag]\n---\n"); code != 422 || !strings.Contains(body, "doppelt") {
		t.Error(code, body)
	}
	if code, body := saveAs("---\nort: Graz\n---\n"); code != 200 {
		t.Error(code, body)
	}

	// Schnellsuche und Volltext
	if w := s.do("GET", "/-/api/vorschlaege?suche=keplr", ""); !strings.Contains(w.Body.String(), `"url":"/Kepler"`) {
		t.Error(w.Body)
	}
	if w := s.do("GET", "/-/api/vorschlaege?suche=k", ""); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Error(w.Body)
	}
	s.expect("/-/suche?q=prag", 200, "<mark>Prag</mark>", "2 Seiten mit Treffern", "Zeile 5")
	s.expect("/-/suche?q="+url.QueryEscape("<b>"), 200, "<mark>&lt;b&gt;</mark>", "!<b>&")
	s.expect("/-/suche?muster=1&q=(", 422, "nicht gültig")
	s.expect("/-/suche", 200, "So kannst du suchen", "!Nichts gefunden")

	// Verzeichnis
	s.expect("/-/alle/1", 200, ">Tycho</a>", ">Kepler</a>", "!Brief", "Astronom: &lt;b&gt;", "3 Einträge", "!Noch nicht angelegte")
	s.expect("/-/alle/1?e=Ort:prag&verknuepfung=und", 200, ">Tycho</a>", ">Kepler</a>", "!>Neu</a>", "2 Einträge", `value="Ort:Prag" checked`)
	s.expect("/-/alle/1?e=Ort:Prag&e=Beruf:unbelegt", 200, ">Tycho</a>", "!>Kepler</a>")
	s.expect("/-/alle/1?e=Ort:Graz&e=Beruf:Astronom:+%3Cb%3E&verknuepfung=oder", 200, ">Neu</a>", ">Kepler</a>", "!>Tycho</a>")
	s.expect("/-/alle/1?b=K&werte=Ort", 200, ">Kepler</a>", "!>Tycho</a>", `">Prag</span>`)
	s.expect("/-/alle/2?e=Ort:Prag", 200, ">Brief</a>", "!Bedingung")
	s.expect("/-/alle/1?blatt=99", 200, ">Tycho</a>")

	// Verlinkungen, auch auf fehlende Seiten
	s.expect("/-/verweise/Kepler", 200, "1 verlinkende Seite · 2 Fundstellen", "Zeile 4", `href="/Tycho#verweis-1"`, `href="/Tycho#verweis-2"`)
	s.expect("/-/verweise/"+"Niemand", 200, "1 verlinkende Seite · 1 Fundstelle", "!Artikel öffnen", "Seite anlegen")
	s.expect("/-/verweise/Quellen/Brief", 200, "Artikel öffnen")

	// Seitenansicht: Eigenschaften und Seitenleiste
	body := s.expect("/Tycho", 200, `id="verweis-2"`, "Ort:", `href="/-/alle/1?e=Ort%3AHven"`, `/-/verweise/Tycho`)
	for _, want := range []string{"Ausgehend verlinkte Seiten", "Eingehend verlinkte Seiten", "Quellen", "↔", `class="fehlt"`} {
		if !strings.Contains(body[strings.Index(body, `class="verlinkt"`):strings.Index(body, "<main")], want) {
			t.Errorf("%s fehlt in der Seitenleiste", want)
		}
	}
	etag := s.do("GET", "/Tycho", "").Header().Get("ETag")
	if w := s.do("GET", "/Tycho", "", "If-None-Match", etag); w.Code != 304 {
		t.Error(w.Code)
	}
	s.save("Neu", "[[Tycho]]")
	if w := s.do("GET", "/Tycho", "", "If-None-Match", etag); w.Code != 200 {
		t.Error("neue Verlinkung bleibt unbemerkt")
	}

	// Persönliche Anzeige
	if w := s.do("POST", "/-/wiki-einstellungen", "tun=anzeige&bekannt=Ort&bekannt=Beruf&filter=Beruf&fehlende=ja&zusammen=ja"); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	s.expect("/-/alle/1", 200, "!Ort", "Beruf", "Noch nicht angelegte")
	s.expect("/-/alle/1?fehlende=1", 200, "Niemand", `class="fehlt"`)
	s.expect("/-/alle/1?fehlende=1&e=Beruf:unbelegt", 200, "!Niemand", "deshalb ausgeblendet")
	if body := s.expect("/Tycho", 200); strings.Contains(body, "Ausgehend verlinkte") {
		t.Error("Links sind nicht zusammengefasst")
	}

	// Editor
	body = s.expect("/-/bearbeiten/Kepler", 200)
	if !strings.Contains(body, `"props":[{"name":"Ort","values":["Prag"]}`) || !strings.Contains(body, `"addCategory":false`) {
		t.Error(body)
	}
	if w := s.do("GET", "/-/api/werte?kategorie=ort&suche=a", ""); strings.TrimSpace(w.Body.String()) != `["Prag"]` {
		t.Error(w.Body)
	}
}

func TestCategories(t *testing.T) {
	s := newSite(t)
	s.save("Ada", "---\nOrt: London\n---\n")
	post := func(status int, pairs ...string) {
		t.Helper()
		if w := s.do("POST", "/-/eigenschaften", form(pairs...)); w.Code != status {
			t.Errorf("%v: %d\n%s", pairs, w.Code, w.Body)
		}
	}
	post(303, "tun", "anlegen", "name", "Beruf", "art", "Quellen", "gleich", "ja")
	post(422, "tun", "anlegen", "name", "beruf")
	post(422, "tun", "anlegen", "name", "a:b")
	post(303, "tun", "speichern", "bekannt", "Ort", "art:Ort", "", "gleich:Ort", "ja")
	c, _ := s.svc.Category("ort")
	b, _ := s.svc.Category("Beruf")
	if c.Filter || !c.For("") || !b.For("Quellen") || b.For("") {
		t.Errorf("%+v %+v", c, b)
	}
	s.expect("/-/alle/1", 200, `!class="filterleiste"`)
	post(303, "tun", "loeschen:Ort")
	s.expect("/-/eigenschaften", 200, "aber nicht festgelegt", "aufnehmen:Ort")
	// Wer die Seite bearbeitet, wird durch die alte Angabe nicht aufgehalten.
	s.who = "frei"
	f, _ := s.svc.Versions.Find("Ada")
	raw, _ := json.Marshal(map[string]any{"id": f.ID, "base": f.Nr, "path": "Ada", "text": "---\nOrt: Paris\n---\n"})
	if w := s.do("POST", "/-/api/speichern", string(raw)); w.Code != 200 {
		t.Error(w.Body)
	}
	s.who = "admin"
	post(303, "tun", "aufnehmen:Ort")
	s.expect("/-/alle/1", 200, `class="filterleiste"`, "Paris")
}

// Ein Filter kann warten, bis ihn jemand für sich einschaltet.
func TestFiltersOnDemand(t *testing.T) {
	s := newSite(t)
	s.save("Ada", "---\nOrt: London\nBeruf: Autorin\n---\n")
	if w := s.do("POST", "/-/eigenschaften", form("tun", "speichern", "art:Ort", "", "art:Beruf", "",
		"filter:Ort", "ja", "filter:Beruf", "ja", "gleich:Beruf", "ja")+"&bekannt=Ort&bekannt=Beruf"); w.Code != 303 {
		t.Fatal(w.Body)
	}
	for _, s.who = range []string{"", "reg"} {
		s.expect("/-/alle/1", 200, ">Beruf<b id", "!>Ort<b id")
		s.expect("/-/alle/1?e=Ort:London", 200, ">Ort<b id", "1 Eintrag") // Klick auf einen Wert
	}
	s.do("POST", "/-/wiki-einstellungen", form("tun", "anzeige", "filter", "Ort")+"&bekannt=Ort&bekannt=Beruf")
	s.expect("/-/alle/1", 200, "!>Beruf<b id", ">Ort<b id")
	if !s.svc.FiltersLater() {
		t.Error("neue Filter müssten warten")
	}
}
