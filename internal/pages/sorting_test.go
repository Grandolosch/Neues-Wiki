package pages

import (
	"strings"
	"testing"
)

func TestSortKey(t *testing.T) {
	for in, want := range map[string]string{
		"Tycho Brahe": "brahe", "Rudolf II.": "rudolf", "Karl V": "karl", "Götz von Berlichingen": "berlichingen",
		"Friedrich (Kurfürst von der Pfalz)": "friedrich", "Hans Müller der Ältere": "muller", "N.N., Vogt zu Anholt": "anholt", "Heinrich IV., König von England": "england", "Alart Zeghers soen": "zeghers", "Andries Peters (soen van Naerde)": "peters", "N.N., Knecht des Hans Menreke": "menreke",
		"Émile Zola": "zola", "X": "x", "von der": "von der", "Łukasz Ørsted": "orsted", "Anna 1571": "anna", "(Unbekannt)": "unbekannt)",
	} {
		if got, _, _ := strings.Cut(SortKey(in, true), "\x00"); got != want {
			t.Errorf("%q: %q, erwartet %q", in, got, want)
		}
	}
	if got := SortKey("„Über den Äther“", false); got != "uber den ather“" {
		t.Error(got)
	}
	for in, want := range map[string]string{"ather": "A", "12 a": "#", "": "#", "жук": "Ж"} {
		if got := Initial(in); got != want {
			t.Errorf("Initial(%q) = %q", in, got)
		}
	}
}
