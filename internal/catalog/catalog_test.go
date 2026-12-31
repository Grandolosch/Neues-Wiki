package catalog

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

func kind(path string) (int, bool) {
	switch {
	case pages.IsSystem(path):
		return System, false
	case strings.HasPrefix(path, "Quellen/"):
		return 1, false
	}
	return 0, true
}

func link(path string, nrs ...int) markup.Link {
	l := markup.Link{Target: path, Resolved: path}
	for _, n := range nrs {
		l.Places = append(l.Places, markup.Place{Nr: n, Line: n})
	}
	return l
}

func sample() *Catalog {
	add := func(id int64, path, text string, links ...markup.Link) *Page {
		return NewPage(kind, id, path, text, nil, links)
	}
	return New(kind, []*Page{
		add(1, "Tycho Brahe", "---\nOrt: [Hven, Prag]\nBeruf: Astronom\n---\nBrahe lebte in Prag.\nPrag, prag!", link("Johannes Kepler", 1, 3), link("Quellen/Brief", 2), link("Niemand", 4)),
		add(2, "Johannes Kepler", "---\nOrt: prag\n---\nKepler in Prag", link("Tycho Brahe", 1), link("Johannes Kepler", 2)),
		add(3, "Michael Mästlin", "Lehrer in Tübingen"),
		add(4, "Quellen/Brief", "Über Prag und Brahe", link("Tycho Brahe", 1), link("Nur Anhang")),
		add(5, "_wiki/Startseite", "Prag", link("Tycho Brahe", 1)),
		add(6, "Kaiser Rudolf II.", "---\nOrt: Prag\nBeruf: Kaiser\n---\n"),
	})
}

func names(list []*Page) string {
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = p.Title
	}
	return strings.Join(out, ", ")
}

func TestSuggest(t *testing.T) {
	c := sample()
	for query, want := range map[string]string{
		"brahe":           "Tycho Brahe",
		"Tycho Brahe":     "Tycho Brahe",
		"kep":             "Johannes Kepler",
		"mastlin":         "Michael Mästlin",
		"Mästlin":         "Michael Mästlin",
		"keplr":           "Johannes Kepler", // fehlender Buchstabe
		"Kelper":          "Johannes Kepler", // vertauscht
		"johanes kepller": "Johannes Kepler",
		"kepler joh":      "Johannes Kepler",
		"quellen/br":      "Brief",
		"xyz":             "",
		"  ":              "",
		"br":              "Brief, Tycho Brahe",
	} {
		if got := names(c.Suggest(query, 8)); got != want {
			t.Errorf("%q: %s statt %s", query, got, want)
		}
	}
	// genau, Anfang, Wortanfang, enthalten, ähnlich
	var list []*Page
	for i, n := range []string{"Marie", "Alfmarta", "Marta", "Anna Marta", "Marta Graf"} {
		list = append(list, NewPage(kind, int64(i+1), n, "", nil, nil))
	}
	if got := names(New(kind, list).Suggest("marta", 8)); got != "Marta, Marta Graf, Anna Marta, Alfmarta, Marie" && got != "Marta, Marta Graf, Anna Marta, Alfmarta" {
		t.Error(got)
	}
}

func TestSearch(t *testing.T) {
	c := sample()
	run := func(q Query) string {
		t.Helper()
		f, err := c.Search(context.Background(), q)
		if err != nil {
			return "Fehler: " + err.Error()
		}
		var out []string
		for _, m := range f.Matches {
			out = append(out, fmt.Sprint(m.Page.Title, " ", m.Count))
		}
		return strings.Join(out, ", ")
	}
	for _, x := range []struct {
		q    Query
		want string
	}{
		{Query{Text: "prag"}, "Tycho Brahe 4, Johannes Kepler 2, Brief 1, Kaiser Rudolf II. 1, Startseite 1"},
		{Query{Text: "prag", Case: true}, "Tycho Brahe 1, Johannes Kepler 1"},
		{Query{Text: "brahe prag"}, "Tycho Brahe 6, Brief 2"},
		{Query{Text: `"in prag"`}, "Tycho Brahe 1, Johannes Kepler 1"},
		{Query{Text: "ÜBER"}, "Brief 1"},
		{Query{Text: `pr[aä]g[,!]`, Pattern: true}, "Tycho Brahe 2"},
		{Query{Text: `^Kepler`, Pattern: true}, "Johannes Kepler 1"},
		{Query{Text: `x*`, Pattern: true}, ""},
		{Query{Text: `(`, Pattern: true}, "Fehler: dieses Suchmuster ist nicht gültig"},
		{Query{Text: `(a{900}){900}`, Pattern: true}, "Fehler: dieses Suchmuster ist zu aufwendig"},
		{Query{Text: `((\pL{30}){30}){9}`, Pattern: true}, "Fehler: dieses Suchmuster ist zu aufwendig"},
		{Query{Text: strings.Repeat("ä", 501)}, "Fehler: die Eingabe ist zu lang, erlaubt sind 500 Zeichen"},
		{Query{Text: `""`}, "Fehler: bitte gib etwas ein"},
	} {
		if got := run(x.q); got != x.want {
			t.Errorf("%+v:\n%s\nstatt\n%s", x.q, got, x.want)
		}
	}
	f, _ := c.Search(context.Background(), Query{Text: "prag brahe"})
	e := f.Matches[0].Excerpts
	if len(e) != 3 || e[1].Line != 5 || e[1].Parts[0] != (Part{"Brahe", true}) || !e[1].Start || e[2].Line != 6 {
		t.Errorf("%+v", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if f, err := c.Search(ctx, Query{Text: "prag"}); err != nil || !f.Partial {
		t.Error("abgebrochene Suche ist nicht als unvollständig gekennzeichnet", err)
	}
}

// Auszüge aus sehr langen Zeilen dürfen Zeichen nicht zerschneiden.
func TestExcerptsInLongLines(t *testing.T) {
	text := strings.Repeat("ÄÖÜ€ ", 500) + "Treffer" + strings.Repeat("ß", 900) + "Treffer"
	c := New(kind, []*Page{NewPage(kind, 1, "A", text, nil, nil)})
	f, _ := c.Search(context.Background(), Query{Text: "treffer"})
	for _, e := range f.Matches[0].Excerpts {
		whole := ""
		for _, p := range e.Parts {
			whole += p.Text
		}
		if !strings.Contains(text, whole) || strings.ToValidUTF8(whole, "") != whole || len(whole) > 1500 {
			t.Errorf("%q", whole)
		}
	}
}

func TestList(t *testing.T) {
	c := sample()
	show := func(l Listing) string {
		var out []string
		for _, e := range l.Entries {
			out = append(out, e.Initial+":"+e.Title)
		}
		return strings.Join(out, ", ")
	}
	cats := []string{"Ort", "Beruf"}
	prag, astro, none := Condition{Category: "ort", Value: "prag"}, Condition{Category: "beruf", Value: "astronom"}, Condition{Category: "beruf"}
	for _, x := range []struct {
		f    Filter
		want string
	}{
		{Filter{}, "B:Tycho Brahe, K:Johannes Kepler, M:Michael Mästlin, R:Kaiser Rudolf II."},
		{Filter{Missing: true}, "B:Tycho Brahe, K:Johannes Kepler, M:Michael Mästlin, N:Niemand, R:Kaiser Rudolf II."},
		{Filter{Kind: 1}, "B:Brief"},
		{Filter{Letters: []string{"K", "M"}}, "K:Johannes Kepler, M:Michael Mästlin"},
		{Filter{Conditions: []Condition{prag}, Missing: true}, "B:Tycho Brahe, K:Johannes Kepler, R:Kaiser Rudolf II."},
		{Filter{Conditions: []Condition{prag, none}}, "K:Johannes Kepler"},
		{Filter{Conditions: []Condition{astro, none}, Any: true}, "B:Tycho Brahe, K:Johannes Kepler, M:Michael Mästlin"},
	} {
		if got := show(c.List(x.f, cats)); got != x.want {
			t.Errorf("%+v: %s statt %s", x.f, got, x.want)
		}
	}
	l := c.List(Filter{Conditions: []Condition{prag}}, cats)
	if l.Counts[astro] != 1 || l.Counts[none] != 1 || l.Counts[prag] != 3 || l.Counts[Condition{Category: "ort", Value: "hven"}] != 1 {
		t.Errorf("%v", l.Counts)
	}
	if l := c.List(Filter{Conditions: []Condition{prag}, Any: true}, cats); l.Counts[none] != 2 {
		t.Errorf("%v", l.Counts)
	}
	if v := c.Values("ort"); len(v) != 2 || v[1].Name != "Prag" || v[1].Count != 3 {
		t.Errorf("%+v", v)
	}
	if u := c.UsedCategories(); len(u) != 2 || u[0].Name != "Ort" || u[0].Pages != 3 {
		t.Errorf("%+v", u)
	}
}

func TestLinks(t *testing.T) {
	c := sample()
	var in []string
	for _, r := range c.References("tycho brahe") {
		in = append(in, r.From.Title)
	}
	if strings.Join(in, ", ") != "Brief, Johannes Kepler, Startseite" {
		t.Error(in)
	}
	got := fmt.Sprintf("%v", func() (out []string) {
		for _, n := range c.Neighbors("Tycho Brahe") {
			out = append(out, fmt.Sprintf("%s %t %t %t", n.Title, n.Out, n.In, n.Missing))
		}
		return out
	}())
	if got != "[Brief true true false Johannes Kepler true true false Niemand true false true]" {
		t.Error(got)
	}
	if m := c.Missing(); len(m) != 1 || m[0].Title != "Niemand" {
		t.Errorf("%+v", m)
	}
	// Entsteht die Seite, fehlt sie nicht mehr. Der alte Stand bleibt, wie er war.
	next := c.With([]*Page{NewPage(kind, 7, "Niemand", "", nil, nil)}, []int64{2})
	if len(next.Missing()) != 1 || next.Missing()[0].Title != "Johannes Kepler" || len(c.Missing()) != 1 || c.Find("niemand") != nil || next.Find("niemand") == nil {
		t.Error("neuer Stand stimmt nicht")
	}
	if got := names(next.Pages()); got != "Tycho Brahe, Brief, Michael Mästlin, Niemand, Kaiser Rudolf II., Startseite" {
		t.Error(got)
	}
	if !slices.IsSortedFunc(next.Pages(), compare) {
		t.Error("nicht sortiert")
	}
}

func big(n int) *Catalog {
	first := strings.Fields("Anna Berta Carl Dora Emil Frieda Georg Hanna Ida Jakob")
	var list []*Page
	for i := range n {
		name := fmt.Sprintf("%s %c%s %d", first[i%10], 'A'+i/10%26, strings.Repeat("er", i%4+1), i)
		list = append(list, NewPage(kind, int64(i+1), name, "---\nOrt: Ort "+fmt.Sprint(i%300)+"\n---\n"+strings.Repeat("Ein Satz über "+name+" und Prag. ", 60), nil, []markup.Link{link(fmt.Sprintf("%s X %d", first[i%10], i/2), 1)}))
	}
	return New(kind, list)
}

// Die Ziele aus dem Plan mit reichlich Abstand, damit ein langsamer Rechner
// den Test nicht scheitern lässt.
func TestSpeed(t *testing.T) {
	c := big(10_000)
	for name, job := range map[string]func(){
		"Schnellsuche":         func() { c.Suggest("Berta Aer", 8) },
		"mit Tippfehler":       func() { c.Suggest("Jokab Xeerr", 8) },
		"Verzeichnis":          func() { c.List(Filter{Conditions: []Condition{{Category: "ort", Value: "ort 7"}}}, []string{"Ort"}) },
		"Volltext":             func() { _, _ = c.Search(context.Background(), Query{Text: "satz prag 77"}) },
		"nach dem Speichern":   func() { c.With([]*Page{c.Pages()[5]}, nil) },
		"Verlinkungen aufbaun": func() { c.With(nil, nil).Missing() },
	} {
		begin := time.Now()
		job()
		took := time.Since(begin)
		t.Log(name, took)
		if took > time.Second {
			t.Errorf("%s dauerte %s", name, took)
		}
	}
}
