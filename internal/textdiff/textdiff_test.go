package textdiff

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func lcs(a, b []string) int {
	t := make([][]int, len(a)+1)
	for i := range t {
		t[i] = make([]int, len(b)+1)
	}
	for i := range a {
		for j := range b {
			if a[i] == b[j] {
				t[i+1][j+1] = t[i][j] + 1
			} else {
				t[i+1][j+1] = max(t[i][j+1], t[i+1][j])
			}
		}
	}
	return t[len(a)][len(b)]
}

func randomLines(r *rand.Rand, n, letters int) []string {
	out := make([]string, r.IntN(n))
	for i := range out {
		out[i] = string(rune('a' + r.IntN(letters)))
	}
	return out
}

func TestMatchIsValid(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	for range 20000 {
		a, b := randomLines(r, 14, 6), randomLines(r, 14, 6)
		last := Pair{-1, -1}
		for _, p := range Match(a, b) {
			if p.Old <= last.Old || p.New <= last.New || a[p.Old] != b[p.New] {
				t.Fatalf("ungültig: %v %v %v", a, b, Match(a, b))
			}
			last = p
		}
		// Myers allein muss das Bestmögliche finden.
		m := matcher{a: a, b: b}
		m.myers(0, len(a), 0, len(b))
		if len(m.out) != lcs(a, b) {
			t.Fatalf("nicht kürzest: %v %v: %d statt %d", a, b, len(m.out), lcs(a, b))
		}
	}
}

func TestMergeProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(2, 2))
	text := func() string { return strings.Join(randomLines(r, 8, 4), "\n") }
	merged := 0
	for range 20000 {
		o, a, b := text(), text(), text()
		if got, ok := Merge(o, a, o); !ok || got != a {
			t.Fatalf("ohne fremde Änderung: %q %q -> %q", o, a, got)
		}
		if got, ok := Merge(o, o, b); !ok || got != b {
			t.Fatalf("ohne eigene Änderung: %q %q -> %q", o, b, got)
		}
		x, ok1 := Merge(o, a, b)
		y, ok2 := Merge(o, b, a)
		if ok1 != ok2 || x != y {
			t.Fatalf("Reihenfolge zählt: %q %q %q", o, a, b)
		}
		if ok1 {
			merged++
		}
	}
	if merged < 1000 {
		t.Error("kaum etwas zusammengeführt:", merged)
	}
}

func TestMergeExamples(t *testing.T) {
	base := "a\nb\nc\nd\n"
	if got, ok := Merge(base, "A\nb\nc\nd\n", "a\nb\nc\nD\n"); !ok || got != "A\nb\nc\nD\n" {
		t.Errorf("%q %t", got, ok)
	}
	if _, ok := Merge(base, "a\nX\nc\nd\n", "a\nY\nc\nd\n"); ok {
		t.Error("Widerspruch nicht erkannt")
	}
}

func TestCompare(t *testing.T) {
	rows := Compare("eins\ngleich\nDer rote Hund bellt laut.\n", "gleich\r\nDer blaue Hund bellt laut.\nneu\n", 3)
	var kinds []string
	for _, r := range rows {
		k := ""
		if r.Old != nil {
			k += "alt"
		}
		if r.New != nil {
			k += "neu"
		}
		if r.Same {
			k = "="
		}
		kinds = append(kinds, k)
	}
	if !slices.Equal(kinds, []string{"alt", "=", "altneu", "neu"}) {
		t.Fatal(kinds)
	}
	if p := rows[2].New.Parts; len(p) != 3 || p[1] != (Part{"blaue", true}) {
		t.Errorf("%+v", p)
	}
	if rows := Compare(strings.Repeat("x\n", 50), strings.Repeat("x\n", 50)+"y", 3); rows[0].Skipped != 47 {
		t.Errorf("%+v", rows[0])
	}
}

func TestLargeTextsStayFast(t *testing.T) {
	a := strings.Repeat("a\nb\n", 60000)
	b := strings.Repeat("b\nc\na\n", 40000)
	Compare(a, b, 3)
}
