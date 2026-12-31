package pages

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var special = strings.NewReplacer("ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "ł", "l", "đ", "d", "ð", "d", "þ", "th", "ı", "i")

// Fold ist die Form zum Sortieren und zum toleranten Suchen: klein
// geschrieben, Akzente und Umlaute zählen wie der Grundbuchstabe.
func Fold(name string) string {
	ascii := true
	for i := range len(name) {
		if name[i] >= 0x80 {
			ascii = false
			break
		}
	}
	name = strings.ToLower(name)
	if ascii {
		return name
	}
	name = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(name))
	return special.Replace(norm.NFC.String(name))
}

// Zusätze, die nicht der Nachname sind.
var fillers = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`von van vom vander der die das den dem des de del della delle di da dal dos du la le les el al
		of the and und zu zum zur ze am im in an auf aus bei d. ten ter
		altere alterer jungere jungerer junior senior jun. sen. jr. sr. jr sr d.a. d.j. a. j.`) {
		fillers[w] = true
	}
}

// SortKey ordnet einen Namen ein. Mit surname zählt zuerst das letzte
// aussagekräftige Wort: „Rudolf II.“ steht unter R, „Tycho Brahe“ unter B.
func SortKey(title string, surname bool) string {
	full := strings.TrimLeftFunc(Fold(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if !surname {
		return full
	}
	name := title
	for {
		open := strings.IndexByte(name, '(')
		if open < 0 {
			break
		}
		if end := strings.IndexByte(name[open:], ')'); end >= 0 {
			name = name[:open] + " " + name[open+end+1:]
		} else {
			name = name[:open]
		}
	}
	if head, _, ok := strings.Cut(name, ","); ok && strings.TrimSpace(head) != "" {
		name = head // Brahe, Tycho
	}
	words := strings.Fields(name)
	for i := len(words) - 1; i >= 0; i-- {
		w := Fold(words[i])
		if fillers[w] || !strings.ContainsFunc(w, unicode.IsLetter) || i > 0 && roman(words[i]) {
			continue
		}
		return strings.TrimLeftFunc(w, func(r rune) bool { return !unicode.IsLetter(r) }) + "\x00" + full
	}
	return full
}

func roman(word string) bool {
	word = strings.TrimRight(word, ".,")
	return word != "" && strings.Trim(word, "IVXLCDM") == ""
}

// Initial ist der Buchstabe, unter dem ein Sortierschlüssel steht.
func Initial(sortKey string) string {
	for _, r := range sortKey {
		if unicode.IsLetter(r) {
			return string(unicode.ToUpper(r))
		}
		break
	}
	return "#"
}
