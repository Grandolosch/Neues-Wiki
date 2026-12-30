package config

import (
	"os"
	"path/filepath"
	"testing"
)

func load(t *testing.T, text string) (Config, error) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "wiki.yaml")
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(f)
}

func TestKindOf(t *testing.T) {
	c, err := load(t, "seitenarten:\n- {name: Person, ordner: ''}\n- {name: Quelle, ordner: Quellen}\n- {name: Brief, ordner: Quellen/Briefe}\n")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"Ada": "Person", "quellen/x": "Quelle", "Quellen/Briefe/x": "Brief", "Quellenkunde": "Person", "_wiki/x": "",
	} {
		if k, _ := c.KindOf(path); k.Name != want {
			t.Errorf("KindOf(%q) = %q, erwartet %q", path, k.Name, want)
		}
	}
}

func TestMistakesAreReported(t *testing.T) {
	for _, text := range []string{
		"nmae: X", // Tippfehler
		"name: ''",
		"seitenarten: [{name: A, ordner: X}]", // nichts auf oberster Ebene
		"seitenarten: [{name: A, ordner: ''}, {name: B, ordner: ''}]",
		"seitenarten: [{name: A, ordner: ''}, {name: B, ordner: _wiki/b}]",
	} {
		if _, err := load(t, text); err == nil {
			t.Errorf("kein Fehler bei %q", text)
		}
	}
	if _, err := Load(filepath.Join(t.TempDir(), "fehlt.yaml")); err != nil {
		t.Errorf("ohne Datei gelten die Voreinstellungen: %v", err)
	}
}
