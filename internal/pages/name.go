// Package pages enthält die Regeln für Seitennamen und Adressen.
package pages

import (
	"net/url"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// SystemFolder enthält Startseite, Impressum und Ähnliches.
const SystemFolder = "_wiki"

// Clean bringt einen Seitenpfad in die Schreibweise, in der er gespeichert
// wird: einheitliche Umlaute (macOS zerlegt sie in Dateinamen), keine leeren
// oder verweisenden Teile und keine doppelten Leerzeichen.
func Clean(path string) string {
	parts := strings.Split(norm.NFC.String(path), "/")
	out := parts[:0]
	for _, p := range parts {
		p = strings.Join(strings.Fields(p), " ")
		if p == "" || p == "." || p == ".." {
			continue
		}
		out = append(out, p)
	}
	return strings.Join(out, "/")
}

// Key ist die Vergleichsform eines Pfads. Seiten, die sich nur in der Groß-
// und Kleinschreibung unterscheiden, gelten als dieselbe Seite, weil Windows
// und macOS ihre Dateien nicht auseinanderhalten könnten.
func Key(path string) string { return strings.ToLower(Clean(path)) }

// Base ist der letzte Teil eines Pfads, also der Name ohne Ordner.
func Base(path string) string { return path[strings.LastIndexByte(path, '/')+1:] }

// Folder ist der Pfad ohne den letzten Teil.
func Folder(path string) string {
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return path[:i]
	}
	return ""
}

// URL liefert die Webadresse zu einem Seitenpfad.
func URL(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/" + strings.Join(parts, "/")
}

// IsSystem meldet, ob ein Pfad im Bereich der Systemseiten liegt.
func IsSystem(path string) bool {
	k := Key(path)
	return k == SystemFolder || strings.HasPrefix(k, SystemFolder+"/")
}
