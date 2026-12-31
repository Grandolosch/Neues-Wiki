// Package properties liest die Angaben am Anfang einer Seite, zum Beispiel
//
//	---
//	Profession: Astronom
//	Schauplatz: [Hven, Prag]
//	---
package properties

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// None steht für eine fehlende Angabe.
const None = "unbelegt"

const (
	maxName   = 60
	maxValue  = 200
	maxValues = 500 // je Kategorie
)

// Property ist eine Kategorie mit ihren Werten auf einer Seite.
type Property struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// Split trennt die Angaben vom Text. head enthält auch die Zeilen mit ---.
func Split(text string) (head, body string) {
	start := 0
	if strings.HasPrefix(text, "\ufeff") {
		start = len("\ufeff")
	}
	for at, first := start, true; at < len(text); first = false {
		line, next := text[at:], len(text)
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line, next = line[:i], at+i+1
		} else if first {
			break
		}
		end := strings.TrimRight(line, " \r") == "---"
		if first && !end {
			break
		}
		if !first && end {
			return text[:next], text[next:]
		}
		at = next
	}
	return "", text
}

// Read liest die Angaben aus dem Kopf, den Split liefert.
func Read(head string) ([]Property, error) {
	if head == "" {
		return nil, nil
	}
	inner := strings.TrimPrefix(head, "\ufeff")
	inner = inner[strings.IndexByte(inner, '\n')+1:]
	inner = strings.TrimRight(inner, " \r\n")
	inner = strings.TrimSuffix(inner, "---")
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(inner), &doc); err != nil {
		return nil, errors.New(translate(err.Error()))
	}
	if doc.Kind == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		return nil, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("erwartet werden Zeilen der Form „Kategorie: Wert“")
	}
	var out []Property
	seen := map[string]bool{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i], root.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("Zeile %d enthält keinen gültigen Namen einer Kategorie", key.Line+1)
		}
		name, err := CheckName(key.Value)
		if err != nil {
			return nil, err
		}
		if seen[pages.Key(name)] {
			return nil, fmt.Errorf("die Kategorie „%s“ kommt doppelt vor", name)
		}
		seen[pages.Key(name)] = true
		p := Property{Name: name}
		list := []*yaml.Node{value}
		if value.Kind == yaml.SequenceNode {
			list = value.Content
		}
		for _, n := range list {
			if n.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("die Werte von „%s“ müssen einfache Wörter oder eine Liste sein", name)
			}
			v := strings.Join(strings.Fields(pages.Clean(strings.ReplaceAll(n.Value, "/", "\x01"))), " ")
			v = strings.ReplaceAll(v, "\x01", "/")
			if v == "" || n.Tag == "!!null" && n.Value != "" {
				continue
			}
			if utf8.RuneCountInString(v) > maxValue {
				return nil, fmt.Errorf("ein Wert von „%s“ ist länger als %d Zeichen", name, maxValue)
			}
			if slices.ContainsFunc(p.Values, func(o string) bool { return pages.Key(o) == pages.Key(v) }) {
				return nil, fmt.Errorf("der Wert „%s“ steht bei „%s“ doppelt", v, name)
			}
			p.Values = append(p.Values, v)
		}
		if len(p.Values) > maxValues {
			return nil, fmt.Errorf("„%s“ hat mehr als %d Werte", name, maxValues)
		}
		if slices.ContainsFunc(p.Values, IsNone) {
			if len(p.Values) > 1 {
				return nil, fmt.Errorf("bei „%s“ schließen sich „%s“ und andere Werte aus", name, None)
			}
			p.Values = nil
		}
		out = append(out, p)
	}
	return out, nil
}

// IsNone meldet, ob ein Wert „keine Angabe“ bedeutet.
func IsNone(value string) bool { return pages.Key(value) == None }

// Plain meldet, ob sich ein Kopf ohne Verlust als Formular zeigen lässt.
// Anmerkungen gingen dabei verloren.
func Plain(head string) bool { return !comment.MatchString(head) }

var comment = regexp.MustCompile(`(?m)(^|\s)#`)

// CheckName prüft den Namen einer Kategorie.
func CheckName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if n := utf8.RuneCountInString(name); n < 1 || n > maxName {
		return "", fmt.Errorf("der Name einer Kategorie muss 1 bis %d Zeichen lang sein", maxName)
	}
	if strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || strings.ContainsRune(`:/[]{}"`, r) }) {
		return "", fmt.Errorf("der Name der Kategorie „%s“ enthält unzulässige Zeichen", name)
	}
	return name, nil
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

func translate(msg string) string {
	if m := yamlLine.FindStringSubmatch(msg); m != nil {
		return "sie sind in der Nähe von Zeile " + m[1] + " nicht lesbar"
	}
	return "sie sind nicht lesbar"
}
