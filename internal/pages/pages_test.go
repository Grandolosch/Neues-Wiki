package pages

import "testing"

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"  Ada   Lovelace ": "Ada Lovelace",
		"/Quellen//Brief/":  "Quellen/Brief",
		"../../etc/passwd":  "etc/passwd",
		"Fa\u0308lle/A":     "Fälle/A", // so schreibt macOS Umlaute
		"":                  "",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	r := NewResolver([]string{"Rom", "Quellen/Rom", "Quellen/Brief", "Fälle/Doppelt", "Quellen/Doppelt", "_wiki/Hilfe"})
	for _, c := range []struct {
		target, path string
		exists       bool
	}{
		{"rom", "Rom", true}, // der vollständige Pfad geht vor
		{"Brief", "Quellen/Brief", true},
		{"Doppelt", "Doppelt", false},
		{"fälle/doppelt", "Fälle/Doppelt", true},
		{"Hilfe", "Hilfe", false}, // Systemseiten nur mit Ordner
		{"_wiki/Hilfe", "_wiki/Hilfe", true},
		{"Fälle/Brief", "Fälle/Brief", false}, // falscher Ordner
	} {
		if path, ok := r.Resolve(c.target); path != c.path || ok != c.exists {
			t.Errorf("Resolve(%q) = %q, %t", c.target, path, ok)
		}
	}
}

func TestURL(t *testing.T) {
	if got := URL("Quellen/Was? 50% #1"); got != "/Quellen/Was%3F%2050%25%20%231" {
		t.Error(got)
	}
}
