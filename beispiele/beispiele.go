// Package beispiele enthält die Seiten und Einstellungen für ein neues Wiki.
package beispiele

import (
	"embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed wiki.yaml all:seiten
var files embed.FS

// Fill legt in einem neuen Datenordner fehlende Teile an. Vorhandenes bleibt
// unberührt, Beispielseiten kommen nur in ein Wiki ohne Seiten.
func Fill(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dataDir, "wiki.yaml")); errors.Is(err, fs.ErrNotExist) {
		raw, err := files.ReadFile("wiki.yaml")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dataDir, "wiki.yaml"), raw, 0o644); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	for _, used := range []string{"seiten", "versionen"} {
		entries, err := os.ReadDir(filepath.Join(dataDir, used))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if len(entries) > 0 {
			return nil
		}
	}
	return fs.WalkDir(files, "seiten", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dataDir, filepath.FromSlash(name))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o644)
	})
}

// Formatting liefert die Seite über Formatierung in zwei Teilen: erst Text
// und Blöcke, dann Bilder, Anhänge und Einbettungen.
func Formatting() (text, embeds string, err error) {
	raw, err := files.ReadFile("seiten/_wiki/Formatierung.md")
	if err != nil {
		return "", "", err
	}
	const second = "\n## Bilder und Anhänge\n"
	text, rest, ok := strings.Cut(string(raw), second)
	if !ok {
		return text, "", errors.New("der Abschnitt über Bilder und Anhänge fehlt")
	}
	embeds, sources, _ := strings.Cut(rest, "\n## Einzelnachweise\n")
	return text + "\n## Einzelnachweise\n" + sources, second[1:] + embeds, nil
}
