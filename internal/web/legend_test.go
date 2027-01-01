package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/geo"
	"github.com/Grandolosch/Neues-Wiki/internal/legend"
)

func (s *site) post(path string, status int, pairs ...string) string {
	s.t.Helper()
	w := s.do("POST", path, form(pairs...))
	if w.Code != status {
		s.t.Errorf("%s %v: %d statt %d\n%s", path, pairs, w.Code, status, w.Body)
	}
	return w.Body.String()
}

func TestLegend(t *testing.T) {
	s := newSite(t)
	s.save("Tycho", "---\nHerkunftsort: Hven\nSchauplatz: [Prag, praha]\nBeruf: Astronom\n---\n[[Kepler]]")
	s.save("Kepler", "---\nHerkunftsort: Graz\nSchauplatz: PRAG\nBeruf: [Astronom, Lehrer]\n---\n")
	entry := func(key string) legend.Entry { return s.svc.Legend().Groups[legend.Places][key] }
	value := func(key string) string { return legendURL("/wert", legend.Places, key) }

	// Zwei Kategorien mit Orten bilden eine Gruppe, gleiche Schreibweisen einen Wert.
	s.expect("/-/legende", 200, "<h2>Orte</h2>", "<h2>Beruf</h2>", "<strong>Hven</strong>", "<strong>Prag</strong>", "!<strong>PRAG", "<dd>Schauplatz</dd>", "<h3>Zugeordnete ", "<strong>Astronom</strong>", "Neue Region", "Bearbeiten")
	if body := s.do("GET", "/-/legende", "").Body.String(); strings.Count(body, "<strong>Prag</strong>") != 1 || strings.Count(body, `class="zahl">2<`) != 2 {
		t.Error(body)
	}
	s.expect(legendURL("/seiten", legend.Places, "prag"), 200, ">Tycho</a>", ">Kepler</a>")
	s.who = "frei"
	s.expect("/-/legende", 200, "!Bearbeiten", "!Neue Region")
	s.post(value("prag"), 403, "tun", "speichern")
	s.who = "admin"

	// Regionen färben ihre Orte, und das Verzeichnis filtert nach ihnen.
	s.post("/-/legende/region", 303, "name", "Böhmen", "farbe", "30")
	s.post("/-/legende/region", 422, "name", "böhmen", "farbe", "60")
	s.post("/-/legende/region", 422, "name", "Mähren", "farbe", "7")
	s.post(value("prag"), 303, "tun", "speichern", "vergabe", "automatisch", "region", "Böhmen", "auch", "Praha\n", "breite", "50,0875", "laenge", "14.4214")
	if e := entry("prag"); e.Region != "Böhmen" || e.At == nil || e.At.Lat != 50.0875 || e.Hue < 25 || e.Hue > 35 || e.Aliases[0] != "Praha" {
		t.Errorf("%+v", e)
	}
	s.expect("/-/legende", 200, "Böhmen", "<dd>Praha</dd>", "!<strong>praha", "geografisch zugeordnet", "Zonenfarbe bearbeiten")
	s.expect("/-/alle/1?r=Schauplatz:B%C3%B6hmen&werte=Schauplatz", 200, ">Tycho</a>", ">Kepler</a>", `class="region"`)
	s.expect("/-/alle/1?r=Herkunftsort:B%C3%B6hmen", 200, "0 Einträge")
	s.expect("/-/alle/1?e=Schauplatz:Praha", 200, "2 Einträge")
	s.expect("/-/alle/1?r=Beruf:B%C3%B6hmen&r=Schauplatz:Nirgends", 200, "2 Einträge")
	s.post(value("prag"), 422, "tun", "speichern", "breite", "x")
	s.post(value("prag"), 422, "tun", "speichern", "breite", "91", "laenge", "0")
	s.post(value("hven"), 422, "tun", "speichern", "auch", "praha")

	s.post(value("prag"), 422, "tun", "speichern", "name", "Wien")
	s.post(value("hven"), 303, "tun", "speichern", "name", "HVEN")
	s.expect("/-/legende", 200, "<strong>HVEN</strong>")
	s.post(value("hven"), 303, "tun", "speichern", "name", "Hven")

	// Feste Wahl, Verwechslung, Vorschlag und automatische Lösung
	s.post(value("hven"), 303, "tun", "speichern", "vergabe", "fest", "farbe", "90-1", "muster", "2")
	s.post(value("graz"), 303, "tun", "speichern", "vergabe", "fest", "farbe", "90-1", "muster", "2")
	s.expect("/-/legende", 200, "1 Paar sieht", "Automatisch lösen")
	s.expect(value("graz"), 200, "genauso aus wie „Hven“")
	s.post("/-/legende", 303, "gruppe", legend.Places)
	s.expect("/-/legende", 200, "!Automatisch lösen")
	s.post(value("graz"), 303, "tun", "vorschlag:210-1-3")
	if e := entry("graz"); !e.Manual || e.Style != (legend.Style{Hue: 210, Tone: 1, Pattern: 3}) {
		t.Errorf("%+v", e)
	}
	s.post(value("graz"), 422, "tun", "vorschlag:211-1-3")
	s.post(value("graz"), 303, "tun", "speichern", "region", "+", "neue-region", "Steiermark", "regionsfarbe", "210")
	if e := entry("graz"); e.Region != "Steiermark" || !e.Manual {
		t.Errorf("%+v", e)
	}
	s.post(value("graz"), 303, "tun", "speichern", "vergabe", "automatisch")
	if entry("graz").Manual {
		t.Error("nicht zurückgesetzt")
	}

	// Geändertes erscheint sofort auf den Seiten, und nichts geht verloren.
	etag := s.do("GET", "/Kepler", "").Header().Get("ETag")
	s.post("/-/legende/region?name=B%C3%B6hmen", 303, "farbe", "120")
	if w := s.do("GET", "/Kepler", "", "If-None-Match", etag); w.Code != 200 {
		t.Error("alte Farbe bleibt stehen")
	}
	s.post("/-/legende/region?name=B%C3%B6hmen", 303, "tun", "loeschen")
	if e := entry("prag"); e.Region != "" || e.At == nil {
		t.Errorf("%+v", e)
	}
}

func TestPlaceSearch(t *testing.T) {
	s := newSite(t)
	s.save("Tycho", "---\nOrt: Pilsen\n---\n")
	answer := `[{"lat":"49.7475","lon":"13.3776","display_name":"Pilsen, <b>Tschechien</b>","address":{"country":"Tschechien"}}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answer == "" {
			w.WriteHeader(500)
		}
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	s.srv.geo = geo.New(srv.URL)
	page := legendURL("/wert", legend.Places, "pilsen")
	body := s.post(page, 200, "tun", "suchen", "ort", "Pilsen")
	if !strings.Contains(body, "Pilsen, &lt;b&gt;") || !strings.Contains(body, "als neue Region") || !strings.Contains(body, "OpenStreetMap") {
		t.Error(body)
	}
	s.post(page, 303, "tun", "ort", "breite", "49.7475", "laenge", "13.3776", "region", "Tschechien")
	if e := s.svc.Legend().Groups[legend.Places]["pilsen"]; e.Region != "Tschechien" || e.Source != geo.Source || len(s.svc.Legend().Regions) != 1 {
		t.Errorf("%+v", e)
	}
	answer = ""
	if body := s.post(page, 422, "tun", "suchen", "ort", "Anderswo"); !strings.Contains(body, "antwortet gerade nicht") {
		t.Error(body)
	}
	s.srv.geo = geo.New("")
	s.expect(page, 200, "!Vorschläge suchen", "Koordinaten: © OpenStreetMap")
}

func TestNetData(t *testing.T) {
	s := newSite(t)
	s.save("Tycho", "---\nOrt: Prag\n---\n[[Kepler]] [[Kepler]] [[Tycho]] [[Niemand]] [[_wiki/Startseite]] `[[Code]]`")
	s.save("Kepler", "[[Tycho]] [[Quellen/Brief]] [[Galilei]]")
	s.save("Galilei", "[[Newton]]")
	s.save("Newton", "x")
	s.save("Quellen/Brief", "x")
	get := func(q string) (out netAnswer) {
		t.Helper()
		w := s.do("GET", "/-/api/netz/"+q, "")
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		return out
	}
	names := func(a netAnswer) string {
		var out []string
		for _, n := range a.Nodes {
			out = append(out, n.Title)
		}
		return strings.Join(out, " ")
	}
	for q, want := range map[string]string{
		"Tycho":                           "Tycho Kepler",
		"Tycho?fehlende=1":                "Tycho Kepler Niemand",
		"Tycho?umkreis=2":                 "Tycho Kepler Galilei",
		"Tycho?umkreis=2&arten=1":         "Tycho Kepler Galilei Brief",
		"Tycho?umkreis=9":                 "Tycho Kepler Galilei Newton",
		"Quellen/Brief":                   "Brief Kepler",
		"Niemand":                         "Niemand Tycho",
		"Newton?umkreis=3&anordnung=xyz":  "Newton Galilei Kepler Tycho",
		"Newton?umkreis=1&anordnung=kern": "Newton Galilei",
	} {
		if got := names(get(q)); got != want {
			t.Errorf("%s: %s statt %s", q, got, want)
		}
	}
	a := get("Tycho")
	if len(a.Edges) != 1 || a.Edges[0][2] != 1 || a.Nodes[0].Degree != 2 || a.Nodes[1].Level != 1 || a.Nodes[0].Props["Ort"][0] != "Prag" || len(a.Styles["Ort"]) != 1 || a.Colors[0] != "Ort" || len(a.Models) != 1 {
		t.Errorf("%+v", a)
	}
	s.expect("/-/api/netz/_wiki/Startseite", 404)
	s.expect("/-/netz/Unbekannt", 404)
	s.expect("/-/netz/Tycho", 200, `data-netz-seite="Tycho"`)

	// Weitere Anordnungen gibt es nur für Admins, die sie eingeschaltet haben.
	s.post("/-/konto", 303, "tun", "anzeige", "modelle", "ja")
	if a := get("Tycho"); len(a.Models) != 10 {
		t.Error(a.Models)
	}
	if _, err := s.svc.Map(context.Background()); err != nil {
		t.Fatal(err)
	}
	w := s.do("GET", "/-/api/netz", "")
	var all mapAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil || len(all.Paths) != 6 || len(all.Missing) != 1 || len(all.Edges) != 10 || len(all.XY) != 12 || len(all.Models) != 3 {
		t.Errorf("%s", w.Body)
	}
	etag := w.Header().Get("ETag")
	if w := s.do("GET", "/-/api/netz", "", "If-None-Match", etag); w.Code != 304 && w.Header().Get("ETag") == etag {
		t.Error(w.Code)
	}
	for _, m := range []string{"kreise", "kernkreise"} {
		if w := s.do("GET", "/-/api/netz?anordnung="+m, ""); w.Code != 200 || w.Header().Get("ETag") == etag {
			t.Error(m, w.Code)
		}
	}
	s.save("Neu", "[["+"Tycho]]")
	if w := s.do("GET", "/-/api/netz", ""); !strings.Contains(w.Body.String(), `"Neu"`) {
		t.Error("eine neue Seite fehlt im globalen Netz")
	}

	// Die Breite der Netzspalte steht im Cookie und verändert die Seite.
	one := s.do("GET", "/Tycho", "")
	two := s.do("GET", "/Tycho", "", "Cookie", "netz=43")
	if !strings.Contains(two.Body.String(), `data-netz="42"`) || one.Header().Get("ETag") == two.Header().Get("ETag") || strings.Contains(one.Body.String(), `data-netz="`) {
		t.Error("Netzspalte")
	}
}
