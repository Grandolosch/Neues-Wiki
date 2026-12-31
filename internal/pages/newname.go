package pages

import (
	"errors"
	"strings"
	"unicode"
)

// Sanitize macht aus einer Eingabe einen Namen, der auf jedem Betriebssystem
// als Datei taugt und sich verlinken lässt. Unzulässige Zeichen entfallen.
func Sanitize(input string) (string, error) {
	kept := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == unicode.ReplacementChar:
			return -1
		case strings.ContainsRune(`\:*?"<>|#[]`, r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(input, ""))
	parts := strings.Split(Clean(kept), "/")
	for i, p := range parts {
		p = strings.TrimLeft(p, ". ") // solche Dateien gelten als versteckt
		if i < len(parts)-1 {
			p = strings.TrimRight(p, ". ") // Windows verschluckt den Punkt am Ordnernamen
		}
		if len(p) > 200 {
			return "", errors.New("der Name ist zu lang")
		}
		if reserved(p) {
			return "", errors.New("der Name „" + p + "“ ist unter Windows nicht erlaubt")
		}
		parts[i] = p
	}
	path := Clean(strings.Join(parts, "/"))
	switch {
	case path == "":
		return "", errors.New("bitte einen Namen eingeben, der Buchstaben oder Ziffern enthält")
	case path == "-" || strings.HasPrefix(path, "-/"):
		return "", errors.New("der Name - ist für das Wiki selbst reserviert")
	case Key(path) == SystemFolder:
		return "", errors.New("dieser Name ist für die Systemseiten reserviert")
	case Key(path) == "favicon.ico" || Key(path) == "robots.txt" || Key(path) == "sitemap.xml":
		return "", errors.New("dieser Name ist reserviert")
	case InFiles(path):
		return "", errors.New("die Endung " + FilesSuffix + " ist für Anhänge reserviert")
	case len(path) > 800:
		return "", errors.New("der Name ist zu lang")
	}
	return path, nil
}

// FilesSuffix beendet den Namen der Ordner, in denen neben den
// Markdown-Dateien die Anhänge liegen.
const FilesSuffix = ".dateien"

// InFiles meldet, ob ein Pfad in einem Ordner mit Anhängen läge.
func InFiles(path string) bool {
	return strings.Contains(strings.ToLower(path)+"/", FilesSuffix+"/")
}

// SanitizeFile macht aus einer Eingabe den Namen eines Anhangs.
func SanitizeFile(input string) (string, error) {
	name, err := Sanitize("x/" + strings.ReplaceAll(input, "/", " "))
	if err != nil {
		return "", err
	}
	name, ok := strings.CutPrefix(name, "x/")
	if name = strings.TrimRight(name, ". "); !ok || name == "" {
		return "", errors.New("bitte einen Dateinamen eingeben")
	}
	return name, nil
}

func reserved(name string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9'
}
