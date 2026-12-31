package catalog

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Suggest schlägt Seiten zu einem angefangenen Namen vor: zuerst den genauen
// Treffer, dann Namensanfang, Wortanfang, enthalten und zuletzt ähnlich.
func (c *Catalog) Suggest(query string, limit int) []*Page {
	q := strings.Join(strings.Fields(pages.Fold(query)), " ")
	if q == "" || limit <= 0 {
		return nil
	}
	words := splitWords(q)
	type hit struct {
		page *Page
		rank int
	}
	var hits []hit
	add := func(p *Page, rank int) {
		if p.Kind == System {
			rank += 1000 // Systemseiten stehen immer hinten
		}
		hits = append(hits, hit{p, rank})
	}
	near := 0
	for _, p := range c.pages {
		if rank, ok := p.rank(q, words); ok {
			add(p, rank)
			near++
		}
	}
	if near < limit && len(words) > 0 {
		for _, p := range c.pages {
			if _, ok := p.rank(q, words); ok {
				continue
			}
			if d, ok := similar(words, p.words); ok {
				add(p, 10+d)
			}
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		return cmp.Or(a.rank-b.rank, compare(a.page, b.page))
	})
	hits = hits[:min(limit, len(hits))]
	out := make([]*Page, len(hits))
	for i, h := range hits {
		out[i] = h.page
	}
	return out
}

func (p *Page) rank(q string, words []string) (int, bool) {
	switch {
	case p.fold == q:
		return 0, true
	case strings.HasPrefix(p.fold, q):
		return 1, true
	case len(words) > 0 && allPrefixes(words, p.words):
		return 2, true
	case strings.Contains(p.fold, q):
		return 3, true
	}
	if strings.ContainsRune(p.Key, '/') && strings.Contains(pages.Fold(p.Key), q) {
		return 4, true // auch mit Ordner davor
	}
	for _, w := range words {
		if !strings.Contains(p.fold, w) {
			return 0, false
		}
	}
	return 4, len(words) > 0
}

// allPrefixes meldet, ob jedes gesuchte Wort ein Wort des Namens beginnt.
func allPrefixes(words, name []string) bool {
	for _, w := range words {
		if !slices.ContainsFunc(name, func(n string) bool { return strings.HasPrefix(n, w) }) {
			return false
		}
	}
	return true
}

// similar verzeiht je nach Länge des Worts einen oder zwei Tippfehler.
func similar(words, name []string) (total int, ok bool) {
	for _, w := range words {
		a := []rune(w)
		allowed := 0
		switch {
		case len(a) >= 8:
			allowed = 2
		case len(a) >= 4:
			allowed = 1
		}
		best := allowed + 1
		for _, n := range name {
			if strings.HasPrefix(n, w) {
				best = 0
				break
			}
			if allowed > 0 {
				best = min(best, distance(a, []rune(n), allowed))
			}
		}
		if best > allowed {
			return 0, false
		}
		total += best
	}
	return total, true
}

// distance zählt die Tippfehler zwischen a und dem Anfang von b: fehlende,
// überflüssige, falsche und vertauschte Buchstaben. Ab limit+1 bricht sie ab.
func distance(a, b []rune, limit int) int {
	if len(b) > len(a)+limit {
		b = b[:len(a)+limit]
	}
	if len(a)-len(b) > limit {
		return limit + 1
	}
	before, last, row := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range last {
		last[j] = j
	}
	for i := 1; i <= len(a); i++ {
		row[0] = i
		low := i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			row[j] = min(last[j]+1, row[j-1]+1, last[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				row[j] = min(row[j], before[j-2]+1)
			}
			low = min(low, row[j])
		}
		if low > limit {
			return limit + 1
		}
		before, last, row = last, row, before
	}
	return slices.Min(last) // der Rest von b ist noch nicht getippt
}
