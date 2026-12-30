package textdiff

import (
	"strings"
	"unicode"
)

// Lines zerlegt einen Text in Zeilen ohne ihre Zeilenenden.
func Lines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

// Part ist ein Stück einer Zeile.
type Part struct {
	Text    string
	Changed bool
}

// Cell ist eine Zeile auf einer Seite der Gegenüberstellung.
type Cell struct {
	Nr    int
	Parts []Part
}

// Row stellt alte und neue Fassung einer Zeile gegenüber.
type Row struct {
	Old, New *Cell
	Same     bool
	Skipped  int // so viele unveränderte Zeilen sind hier ausgelassen
}

// Compare stellt zwei Texte gegenüber und zeigt rund um jede Änderung
// einige unveränderte Zeilen.
func Compare(oldText, newText string, context int) []Row {
	a, b := Lines(oldText), Lines(newText)
	var rows []Row
	i, j := 0, 0
	for _, p := range append(Match(a, b), Pair{len(a), len(b)}) {
		rows = append(rows, changedRows(a, b, i, p.Old, j, p.New)...)
		if p.Old < len(a) && p.New < len(b) {
			parts := []Part{{Text: a[p.Old]}}
			rows = append(rows, Row{Same: true, Old: &Cell{p.Old + 1, parts}, New: &Cell{p.New + 1, parts}})
		}
		i, j = p.Old+1, p.New+1
	}
	return fold(rows, context)
}

func changedRows(a, b []string, i, iEnd, j, jEnd int) []Row {
	var rows []Row
	for i < iEnd || j < jEnd {
		switch {
		case i < iEnd && j < jEnd:
			l, r, similar := words(a[i], b[j])
			if similar {
				rows = append(rows, Row{Old: &Cell{i + 1, l}, New: &Cell{j + 1, r}})
			} else {
				rows = append(rows, Row{Old: whole(a, i)}, Row{New: whole(b, j)})
			}
			i++
			j++
		case i < iEnd:
			rows = append(rows, Row{Old: whole(a, i)})
			i++
		default:
			rows = append(rows, Row{New: whole(b, j)})
			j++
		}
	}
	return rows
}

func whole(lines []string, i int) *Cell {
	return &Cell{i + 1, []Part{{lines[i], true}}}
}

// words markiert innerhalb einer Zeile die geänderten Wörter. Absätze sind
// in Markdown oft eine einzige lange Zeile.
func words(a, b string) (l, r []Part, similar bool) {
	x, y := tokens(a), tokens(b)
	pairs := Match(x, y)
	same := 0
	i, j := 0, 0
	for _, p := range append(pairs, Pair{len(x), len(y)}) {
		l = addPart(l, strings.Join(x[i:p.Old], ""), true)
		r = addPart(r, strings.Join(y[j:p.New], ""), true)
		if p.Old < len(x) {
			t := x[p.Old]
			l, r = addPart(l, t, false), addPart(r, t, false)
			if strings.TrimSpace(t) != "" {
				same += len(t)
			}
		}
		i, j = p.Old+1, p.New+1
	}
	return l, r, same*3 >= min(len(a), len(b)) && same > 0
}

func addPart(parts []Part, text string, changed bool) []Part {
	if text == "" {
		return parts
	}
	if n := len(parts); n > 0 && parts[n-1].Changed == changed {
		parts[n-1].Text += text
		return parts
	}
	return append(parts, Part{text, changed})
}

func tokens(s string) []string {
	var out []string
	start, last := 0, -1
	for i, r := range s {
		class := 2
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			class = 0
		} else if unicode.IsSpace(r) {
			class = 1
		}
		if i > 0 && (class != last || class == 2) {
			out = append(out, s[start:i])
			start = i
		}
		last = class
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func fold(rows []Row, context int) []Row {
	keep := make([]bool, len(rows))
	for i, r := range rows {
		if !r.Same {
			for k := max(0, i-context); k <= min(len(rows)-1, i+context); k++ {
				keep[k] = true
			}
		}
	}
	var out []Row
	skipped := 0
	for i, r := range rows {
		if !keep[i] {
			skipped++
			continue
		}
		if skipped > 0 {
			out = append(out, Row{Skipped: skipped})
			skipped = 0
		}
		out = append(out, r)
	}
	if skipped > 0 {
		out = append(out, Row{Skipped: skipped})
	}
	return out
}
