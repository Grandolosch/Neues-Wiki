package legend

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
)

func keysOf(l *Legend, group string) []string {
	var out []string
	for k := range l.Groups[group] {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func names(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("Wert %03d", i)
	}
	return out
}

func TestAutomatic(t *testing.T) {
	l := (&Legend{}).Prepare().Add("beruf", names(200))
	if _, total := l.Conflicts("beruf", keysOf(l, "beruf"), 10); total != 0 {
		t.Errorf("%d Verwechslungen unter 200 Werten", total)
	}
	before := l.Groups["beruf"]["wert 007"]
	more := l.Add("beruf", []string{" WERT  007 ", "Neu"})
	if len(more.Groups["beruf"]) != 201 || !same(more.Groups["beruf"]["wert 007"], before) {
		t.Error("vorhandene Werte müssen gleich bleiben")
	}
	if len(l.Groups["beruf"]) != 200 {
		t.Error("der alte Stand wurde verändert")
	}
	if l.Add("beruf", []string{"wert 001"}) != l {
		t.Error("ohne Neues darf kein neuer Stand entstehen")
	}
	many := l.Add("beruf", names(2000))
	for _, e := range many.Groups["beruf"] {
		if !e.Valid() {
			t.Fatal(e)
		}
	}
}

func same(a, b Entry) bool { return a.Name == b.Name && a.Style == b.Style }

func TestRegions(t *testing.T) {
	l := (&Legend{}).Prepare().Add(Places, []string{"Prag", "Pilsen", "Brünn", "Graz"})
	l = l.SetRegion(Region{"Böhmen", 30})
	for _, k := range []string{"prag", "pilsen"} {
		e := l.Groups[Places][k]
		e.Region = "Böhmen"
		l = l.Set(Places, k, e)
	}
	if a, b := l.Groups[Places]["prag"], l.Groups[Places]["pilsen"]; hueDistance(a.Hue, 30) > shade || hueDistance(b.Hue, 30) > shade || a.Style == b.Style {
		t.Error(a, b)
	}
	e := l.Groups[Places]["pilsen"]
	e.Manual, e.Style = true, Style{200, 1, 1}
	l = l.Set(Places, "pilsen", e)
	l = l.SetRegion(Region{"böhmen", 90})
	if a, b := l.Groups[Places]["prag"], l.Groups[Places]["pilsen"]; hueDistance(a.Hue, 90) > shade || b.Hue != 200 || len(l.Regions) != 1 || l.Regions[0].Name != "Böhmen" {
		t.Error(a, b, l.Regions)
	}
	if hues := l.RegionHues("", 3); hueDistance(hues[0], 90) < 170 {
		t.Error(hues)
	}
	l = l.RemoveRegion("Böhmen")
	if e := l.Groups[Places]["prag"]; e.Region != "" || len(l.Regions) != 0 {
		t.Error(e)
	}

	// 70 Orte einer Region bleiben unterscheidbar.
	l = l.SetRegion(Region{"Viel", 0})
	for _, n := range names(70) {
		l = l.Set(Places, catalog.ValueKey(n), Entry{Name: n, Region: "Viel", Style: Style{}, Manual: false})
	}
	l = l.Solve(Places, keysOf(l, Places))
	if _, total := l.Conflicts(Places, keysOf(l, Places), 1); total != 0 {
		t.Error(total)
	}
}

func TestConflictsAndAliases(t *testing.T) {
	l := (&Legend{}).Prepare().Add("x", []string{"A", "B", "C"})
	a := l.Groups["x"]["a"]
	b := Entry{Name: "B", Style: a.Style, Manual: true}
	l = l.Set("x", "b", b)
	list, total := l.Conflicts("x", keysOf(l, "x"), 10)
	if total != 1 || !list[0].Same || l.Clashes("x", "b", b)[0] != "A" {
		t.Error(list, total)
	}
	fixed := l.Solve("x", keysOf(l, "x"))
	if _, n := fixed.Conflicts("x", keysOf(l, "x"), 10); n != 0 || fixed.Groups["x"]["b"].Style != a.Style {
		t.Error("die feste Wahl muss bleiben", fixed.Groups["x"])
	}
	for _, s := range l.Suggest("x", "b", 4) {
		b.Style = s
		if c := l.Clashes("x", "b", b); len(c) > 0 {
			t.Error(s, c)
		}
	}
	e := l.Groups["x"]["c"]
	e.Aliases = []string{"Zeh", "See"}
	l = l.Set("x", "c", e)
	raw, _ := json.Marshal(l)
	var back Legend
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	l = back.Prepare()
	if got, ok := l.Find("x", "zeh"); !ok || got.Name != "C" || l.Add("x", []string{"See"}) != l {
		t.Error(got)
	}
}

func TestNear(t *testing.T) {
	l := (&Legend{}).Prepare().Set(Places, "prag", Entry{Name: "Prag", Region: "Böhmen", At: &Point{50.0875, 14.4214}})
	if d := Distance(Point{50.0875, 14.4214}, Point{48.2083, 16.3725}); d < 245 || d > 260 {
		t.Error(d)
	}
	if l.Near(Point{49.7475, 13.3776}, 150) != "Böhmen" || l.Near(Point{48.2, 16.37}, 150) != "" {
		t.Error("nächste Region")
	}
}
