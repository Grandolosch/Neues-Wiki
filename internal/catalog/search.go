package catalog

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"regexp/syntax"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

const (
	maxQuery    = 500  // Zeichen
	maxProgram  = 5000 // Schritte eines Suchmusters
	maxHits     = 10_000
	maxExcerpts = 3
	before      = 60 // Zeichen vor der Fundstelle
	after       = 100
)

// Query ist eine Volltextsuche.
type Query struct {
	Text    string
	Case    bool // Groß- und Kleinschreibung beachten
	Pattern bool // Text ist ein regulärer Ausdruck
}

// Match ist eine gefundene Seite.
type Match struct {
	Page     *Page
	InTitle  bool
	Count    int
	Excerpts []Excerpt
}

// Excerpt ist ein Stück Text mit markierten Fundstellen.
type Excerpt struct {
	Line  int
	Parts []Part
	Start bool // beginnt am Zeilenanfang
	End   bool
}

// Part ist ein Teil davon.
type Part struct {
	Text string
	Mark bool
}

// Found ist das Ergebnis einer Suche.
type Found struct {
	Matches []Match
	Partial bool // die Zeit reichte nicht für alle Seiten
}

// finder liefert die nächste Fundstelle ab from oder -1.
type finder func(text, lower string, from int) (start, end int)

// compile macht aus der Eingabe eine Liste von Bedingungen, die alle
// zutreffen müssen.
func (q Query) compile() ([]finder, error) {
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return nil, errors.New("bitte gib etwas ein")
	}
	if utf8.RuneCountInString(text) > maxQuery {
		return nil, errors.New("die Eingabe ist zu lang, erlaubt sind 500 Zeichen")
	}
	if !q.Pattern {
		var out []finder
		for _, term := range terms(text) {
			if !q.Case {
				term = lower(term)
			}
			out = append(out, func(text, low string, from int) (int, int) {
				if !q.Case {
					text = low
				}
				i := strings.Index(text[from:], term)
				if i < 0 {
					return -1, -1
				}
				return from + i, from + i + len(term)
			})
		}
		if out == nil {
			return nil, errors.New("bitte gib etwas ein")
		}
		return out, nil
	}
	flags := "(?m)"
	if !q.Case {
		flags = "(?mi)"
	}
	parsed, err := syntax.Parse(flags+text, syntax.Perl)
	if err == nil {
		var prog *syntax.Prog
		if prog, err = syntax.Compile(parsed.Simplify()); err == nil && len(prog.Inst) > maxProgram {
			return nil, errors.New("dieses Suchmuster ist zu aufwendig")
		}
	}
	if err != nil {
		var se *syntax.Error
		if errors.As(err, &se) && (se.Code == syntax.ErrInvalidRepeatSize || se.Code == syntax.ErrLarge) {
			return nil, errors.New("dieses Suchmuster ist zu aufwendig")
		}
		return nil, errors.New("dieses Suchmuster ist nicht gültig")
	}
	re, err := regexp.Compile(flags + text)
	if err != nil {
		return nil, errors.New("dieses Suchmuster ist nicht gültig")
	}
	return []finder{func(text, _ string, from int) (int, int) {
		for from <= len(text) {
			loc := re.FindStringIndex(text[from:])
			if loc == nil {
				break
			}
			if loc[1] > loc[0] {
				return from + loc[0], from + loc[1]
			}
			from += loc[1] + 1 // leere Treffer sagen nichts aus
			for from < len(text) && !utf8.RuneStart(text[from]) {
				from++
			}
		}
		return -1, -1
	}}, nil
}

// terms teilt an Leerzeichen, außer zwischen Anführungszeichen.
func terms(text string) []string {
	text = strings.NewReplacer("„", `"`, "“", `"`, "”", `"`).Replace(text)
	var out []string
	for i, part := range strings.Split(text, `"`) {
		if i%2 == 1 {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
			continue
		}
		out = append(out, strings.Fields(part)...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Search durchsucht Namen und Texte aller Seiten. Läuft ctx ab, enthält das
// Ergebnis nur, was bis dahin gefunden wurde.
func (c *Catalog) Search(ctx context.Context, q Query) (Found, error) {
	find, err := q.compile()
	if err != nil {
		return Found{}, err
	}
	var out Found
	var mu sync.Mutex
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 8) {
		wg.Go(func() {
			var mine []Match
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(c.pages) {
					break
				}
				if m, ok := c.pages[i].search(ctx, find); ok {
					mine = append(mine, m)
				}
			}
			mu.Lock()
			out.Matches = append(out.Matches, mine...)
			mu.Unlock()
		})
	}
	wg.Wait()
	out.Partial = ctx.Err() != nil
	slices.SortFunc(out.Matches, func(a, b Match) int {
		if (a.Page.Kind == System) != (b.Page.Kind == System) {
			return b.Page.Kind - a.Page.Kind // Systemseiten stehen hinten
		}
		if a.InTitle != b.InTitle {
			if a.InTitle {
				return -1
			}
			return 1
		}
		return cmp.Or(b.Count-a.Count, compare(a.Page, b.Page))
	})
	return out, nil
}

type span struct{ start, end int }

func (p *Page) search(ctx context.Context, find []finder) (Match, bool) {
	m := Match{Page: p}
	var spots []span
	for _, f := range find {
		found := 0
		for at := 0; ; {
			start, end := f(p.Title, p.lowerTitle, at)
			if start < 0 {
				break
			}
			m.InTitle = true
			found++
			at = end
		}
		kept := 0
		for at := 0; found < maxHits; {
			start, end := f(p.Text, p.lower, at)
			if start < 0 {
				break
			}
			found++
			if kept < 20 { // mehr braucht kein Auszug
				spots = append(spots, span{start, end})
				kept++
			}
			at = end
			if found%1000 == 0 && ctx.Err() != nil {
				break
			}
		}
		if found == 0 {
			return m, false
		}
		m.Count += found
	}
	slices.SortFunc(spots, func(a, b span) int { return cmp.Or(a.start-b.start, b.end-a.end) })
	m.Excerpts = excerpts(p.Text, spots)
	return m, true
}

func excerpts(text string, spots []span) []Excerpt {
	var out []Excerpt
	line, counted := 1, 0
	for len(spots) > 0 && len(out) < maxExcerpts {
		first := spots[0]
		from, to := window(text, first)
		line += strings.Count(text[counted:first.start], "\n")
		counted = first.start
		e := Excerpt{Line: line, Start: from == 0 || text[from-1] == '\n', End: to == len(text) || text[to] == '\n'}
		at := from
		for len(spots) > 0 && spots[0].start < to {
			s := spots[0]
			spots = spots[1:]
			if s.start < at { // Fundstellen können sich überschneiden
				s.start = at
			}
			s.end = min(s.end, to)
			if s.end <= s.start {
				continue
			}
			if s.start > at {
				e.Parts = append(e.Parts, Part{Text: text[at:s.start]})
			}
			e.Parts = append(e.Parts, Part{Text: text[s.start:s.end], Mark: true})
			at = s.end
		}
		if at < to {
			e.Parts = append(e.Parts, Part{Text: text[at:to]})
		}
		out = append(out, e)
	}
	return out
}

// window ist der Ausschnitt um eine Fundstelle innerhalb ihrer Zeile.
func window(text string, s span) (from, to int) {
	from = s.start
	for n := 0; from > 0 && text[from-1] != '\n' && n < before; n++ {
		_, size := utf8.DecodeLastRuneInString(text[:from])
		from -= size
	}
	if from > 0 && text[from-1] != '\n' { // nicht mitten im Wort beginnen
		if i := strings.IndexFunc(text[from:s.start], unicode.IsSpace); i >= 0 {
			from += i
		}
	}
	to = min(s.end, s.start+500)
	for to < len(text) && !utf8.RuneStart(text[to]) {
		to++
	}
	stop := to
	for n := 0; to < len(text) && text[to] != '\n' && n < after; n++ {
		_, size := utf8.DecodeRuneInString(text[to:])
		to += size
	}
	if to < len(text) && text[to] != '\n' {
		if i := strings.LastIndexFunc(text[stop:to], unicode.IsSpace); i >= 0 {
			to = stop + i
		}
	}
	return from, to
}

// LineAt liefert die Umgebung einer Zeile, für die Liste der Verlinkungen.
func (p *Page) LineAt(nr int) string {
	rest := p.Text
	for ; nr > 1; nr-- {
		i := strings.IndexByte(rest, '\n')
		if i < 0 {
			return ""
		}
		rest = rest[i+1:]
	}
	line, _, _ := strings.Cut(rest, "\n")
	return line
}
