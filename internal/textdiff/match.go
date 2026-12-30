// Package textdiff vergleicht Texte und führt sie zusammen.
package textdiff

import "sort"

// Pair verbindet ein Element des alten mit dem gleichen Element des neuen Texts.
type Pair struct{ Old, New int }

// Ab so vielen Unterschieden innerhalb eines Abschnitts lohnt die genaue
// Suche nicht mehr. Der Abschnitt gilt dann als vollständig ersetzt.
const maxEdits = 1000

// Match findet gleiche Elemente in gleicher Reihenfolge. Zuerst dienen
// Elemente, die in beiden Texten genau einmal vorkommen, als feste Punkte.
// Dazwischen sucht das Verfahren von Myers den kürzesten Unterschied.
func Match(a, b []string) []Pair {
	m := matcher{a: a, b: b}
	m.run(0, len(a), 0, len(b))
	return m.out
}

type matcher struct {
	a, b []string
	out  []Pair
}

func (m *matcher) run(alo, ahi, blo, bhi int) {
	for alo < ahi && blo < bhi && m.a[alo] == m.b[blo] {
		m.out = append(m.out, Pair{alo, blo})
		alo++
		blo++
	}
	tail := 0
	for alo < ahi && blo < bhi && m.a[ahi-1] == m.b[bhi-1] {
		ahi--
		bhi--
		tail++
	}
	if alo < ahi && blo < bhi {
		if anchors := m.anchors(alo, ahi, blo, bhi); len(anchors) > 0 {
			i, j := alo, blo
			for _, p := range anchors {
				m.run(i, p.Old, j, p.New)
				m.out = append(m.out, p)
				i, j = p.Old+1, p.New+1
			}
			m.run(i, ahi, j, bhi)
		} else {
			m.myers(alo, ahi, blo, bhi)
		}
	}
	for i := range tail {
		m.out = append(m.out, Pair{ahi + i, bhi + i})
	}
}

// anchors liefert die längste aufsteigende Folge einmaliger Elemente.
func (m *matcher) anchors(alo, ahi, blo, bhi int) []Pair {
	type count struct{ inA, inB, posB int }
	seen := make(map[string]*count, ahi-alo)
	for _, s := range m.a[alo:ahi] {
		if c := seen[s]; c != nil {
			c.inA++
		} else {
			seen[s] = &count{inA: 1}
		}
	}
	for j := blo; j < bhi; j++ {
		if c := seen[m.b[j]]; c != nil {
			c.inB++
			c.posB = j
		}
	}
	type node struct {
		Pair
		prev int
	}
	var nodes []node
	var piles []int // jeweils das kleinste Ende einer Folge dieser Länge
	for i := alo; i < ahi; i++ {
		c := seen[m.a[i]]
		if c.inA != 1 || c.inB != 1 {
			continue
		}
		k := sort.Search(len(piles), func(k int) bool { return nodes[piles[k]].New > c.posB })
		prev := -1
		if k > 0 {
			prev = piles[k-1]
		}
		nodes = append(nodes, node{Pair{i, c.posB}, prev})
		if k == len(piles) {
			piles = append(piles, len(nodes)-1)
		} else {
			piles[k] = len(nodes) - 1
		}
	}
	if len(piles) == 0 {
		return nil
	}
	out := make([]Pair, len(piles))
	for k, n := len(piles)-1, piles[len(piles)-1]; n >= 0; k, n = k-1, nodes[n].prev {
		out[k] = nodes[n].Pair
	}
	return out
}

func (m *matcher) myers(alo, ahi, blo, bhi int) {
	n, l := ahi-alo, bhi-blo
	limit := min(n+l, maxEdits)
	// v[k] ist die weiteste Stelle in a auf der Diagonalen k.
	v := make([]int, 2*limit+3)
	off := limit + 1
	var trace [][]int
	for d := 0; d <= limit; d++ {
		trace = append(trace, append([]int(nil), v[off-d-1:off+d+2]...))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			for x < n && x-k < l && m.a[alo+x] == m.b[blo+x-k] {
				x++
			}
			v[off+k] = x
			if x >= n && x-k >= l {
				m.walkBack(trace, alo, blo, n, l)
				return
			}
		}
	}
}

func (m *matcher) walkBack(trace [][]int, alo, blo, x, y int) {
	var rev []Pair
	for d := len(trace) - 1; d >= 0; d-- {
		v := func(k int) int { return trace[d][k+d+1] }
		k := x - y
		var prevK int
		if k == -d || (k != d && v(k-1) < v(k+1)) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		px := v(prevK)
		py := px - prevK
		if d == 0 {
			px, py = 0, 0
		}
		for x > px && y > py {
			x--
			y--
			rev = append(rev, Pair{alo + x, blo + y})
		}
		x, y = px, py
	}
	for i := len(rev) - 1; i >= 0; i-- {
		m.out = append(m.out, rev[i])
	}
}
