package properties

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	for in, want := range map[string]string{
		"---\na: b\n---\nText":     "---\na: b\n---\n",
		"---\r\na: b\r\n--- \r\nT": "---\r\na: b\r\n--- \r\n",
		"\ufeff---\na: b\n---":     "\ufeff---\na: b\n---",
		"---\nkein Ende":           "",
		"Text\n---\na\n---\n":      "",
		"":                         "",
		"---":                      "",
		"---\n---\nText":           "---\n---\n",
	} {
		head, body := Split(in)
		if head != want || head+body != in {
			t.Errorf("Split(%q) = %q, %q", in, head, body)
		}
	}
}

func TestRead(t *testing.T) {
	got, err := Read("---\nProfession: Astronom\nSchauplatz: [Hven,  \"Prag, Burg\"]\nJahr: 1571\nOrt:\n  - A/B\nLeer:\nHerkunft: Unbelegt\nX: no\n---\n")
	want := []Property{{"Profession", []string{"Astronom"}}, {"Schauplatz", []string{"Hven", "Prag, Burg"}}, {"Jahr", []string{"1571"}},
		{"Ort", []string{"A/B"}}, {"Leer", nil}, {"Herkunft", nil}, {"X", []string{"no"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v\n%v", got, err)
	}
	if got, err := Read("---\n---\n"); got != nil || err != nil {
		t.Error(got, err)
	}
	for in, part := range map[string]string{
		"a: b\nA: c":                    "doppelt",
		"a: [x, X]":                     "doppelt",
		"a: [unbelegt, x]":              "schließen sich",
		"a: {b: c}":                     "einfache Wörter",
		"a: [x":                         "nicht lesbar",
		"nur Text":                      "erwartet",
		strings.Repeat("n", 61) + ": x": "60 Zeichen",
	} {
		if _, err := Read("---\n" + in + "\n---\n"); err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("%q: %v", in, err)
		}
	}
	if Plain("---\na: b # c\n---\n") || !Plain("---\na: C#\n---\n") {
		t.Error("Plain")
	}
}
