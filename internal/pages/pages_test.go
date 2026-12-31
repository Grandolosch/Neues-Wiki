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
	r := NewResolver([]string{"Rom", "Quellen/Rom", "Quellen/Brief", "Fälle/Doppelt", "Quellen/Doppelt", "_wiki/Hilfe"}, false)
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

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{
		" Rudolf  II. ":       "Rudolf II.",
		`a:b*c?"<d>|#[e]\f`:   "abcdef",
		"../.versteckt/x":     "versteckt/x",
		"Ordner./Seite":       "Ordner/Seite",
		"\u200bUn\u202esicht": "Unsicht",
		"Zeile\nzwei":         "Zeile zwei",
	} {
		got, err := Sanitize(in)
		if err != nil || got != want {
			t.Errorf("Sanitize(%q) = %q, %v", in, got, err)
		}
		if again, _ := Sanitize(got); again != got {
			t.Errorf("Sanitize ist nicht stabil: %q wird %q", got, again)
		}
	}
	for _, in := range []string{"", " ? ", "...", "-", "-/x", "con", "Nul.txt", "Quellen/COM1", "_wiki", "_WIKI/", string(make([]byte, 300))} {
		if got, err := Sanitize(in); err == nil {
			t.Errorf("Sanitize(%q) = %q, erwartet einen Fehler", in, got)
		}
	}
}

func TestSanitizeFile(t *testing.T) {
	for in, want := range map[string]string{
		"bild.png": "bild.png", " a/b .png": "a b .png", "..x": "x", "x": "x", "": "", "/": "", "CON.txt": "", "a?.pdf": "a.pdf", "Ü.PNG.": "Ü.PNG", "x.png": "x.png",
	} {
		got, err := SanitizeFile(in)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, p := range []string{"A.dateien/b", "a/B.DATEIEN"} {
		if _, err := Sanitize(p); err == nil {
			t.Errorf("%q angenommen", p)
		}
	}
}
