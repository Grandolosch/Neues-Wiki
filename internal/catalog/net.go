package catalog

import (
	"cmp"
	"hash/fnv"
	"slices"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Node ist ein Punkt im Netz: eine Seite, die es gibt oder die nur verlinkt ist.
type Node struct {
	Path, Title, Key string
	Kind             int
	Page             *Page // fehlt bei nicht angelegten Seiten
	Degree           int   // verbundene Seiten
}

// Edge ist eine Verbindung zweier Seiten. Mehrere Links zählen einmal.
type Edge struct {
	From, To int32
	Both     bool // es gibt auch Links zurück
}

// Net ist das Netz aller Seiten ohne Systemseiten.
type Net struct {
	Nodes []Node
	Edges []Edge

	at   map[string]int32
	near [][]int32 // Nummern der Verbindungen je Punkt
}

// Net baut das Netz beim ersten Zugriff auf.
func (c *Catalog) Net() *Net {
	c.netOnce.Do(func() {
		n := &Net{at: map[string]int32{}}
		add := func(node Node) {
			n.at[node.Key] = int32(len(n.Nodes))
			n.Nodes = append(n.Nodes, node)
		}
		for _, p := range c.pages {
			if p.Kind != System {
				add(Node{Path: p.Path, Title: p.Title, Key: p.Key, Kind: p.Kind, Page: p})
			}
		}
		for _, m := range c.Missing() {
			if !pages.IsSystem(m.Path) {
				add(Node{Path: m.Path, Title: m.Title, Key: m.Key, Kind: m.Kind})
			}
		}
		pairs := map[[2]int32]int32{}
		n.near = make([][]int32, len(n.Nodes))
		for from := range n.Nodes {
			p := n.Nodes[from].Page
			if p == nil {
				continue
			}
			for _, l := range p.Links {
				to, ok := n.at[l.Key]
				a := int32(from)
				if !ok || to == a {
					continue
				}
				if i, ok := pairs[[2]int32{min(a, to), max(a, to)}]; ok {
					n.Edges[i].Both = true // je Seite steht jedes Ziel nur einmal in Links
					continue
				}
				i := int32(len(n.Edges))
				pairs[[2]int32{min(a, to), max(a, to)}] = i
				n.Edges = append(n.Edges, Edge{From: a, To: to})
				n.near[a] = append(n.near[a], i)
				n.near[to] = append(n.near[to], i)
				n.Nodes[a].Degree++
				n.Nodes[to].Degree++
			}
		}
		c.net = n
	})
	return c.net
}

// Print ist eine Prüfsumme über Punkte und Verbindungen.
func (n *Net) Print() uint64 {
	h := fnv.New64a()
	var b [8]byte
	for _, node := range n.Nodes {
		_, _ = h.Write([]byte(node.Key))
		_, _ = h.Write([]byte{0})
	}
	for _, e := range n.Edges {
		for i := range 4 {
			b[i], b[4+i] = byte(e.From>>(8*i)), byte(e.To>>(8*i))
		}
		_, _ = h.Write(b[:])
	}
	return h.Sum64()
}

// Scope bestimmt den Ausschnitt rund um eine Seite.
type Scope struct {
	Levels int              // so viele Schritte von der Seite entfernt
	Skip   func(*Node) bool // diese Punkte fehlen
	Limit  int              // höchstens so viele Punkte
}

// Section ist ein Ausschnitt. Der erste Punkt ist die Seite selbst.
type Section struct {
	Nodes  []Node
	Levels []int
	Edges  []Edge // Nummern beziehen sich auf Nodes
	Left   int    // wegen Limit weggelassen
}

// Around schneidet das Netz rund um eine Seite aus. Zuerst kommen die
// nächsten, bei gleicher Entfernung die am stärksten vernetzten.
func (n *Net) Around(path string, s Scope) (Section, bool) {
	start, ok := n.at[pages.Key(path)]
	if !ok {
		return Section{}, false
	}
	var out Section
	at := map[int32]int32{start: 0}
	order := []int32{start}
	out.Levels = []int{0}
	seen := map[int32]bool{start: true}
	for level, ring := 1, []int32{start}; level <= s.Levels && len(ring) > 0; level++ {
		var next []int32
		for _, p := range ring {
			for _, i := range n.near[p] {
				q := n.Edges[i].From + n.Edges[i].To - p
				if !seen[q] {
					seen[q] = true
					if s.Skip == nil || !s.Skip(&n.Nodes[q]) {
						next = append(next, q)
					}
				}
			}
		}
		slices.SortFunc(next, func(a, b int32) int {
			return cmp.Or(n.Nodes[b].Degree-n.Nodes[a].Degree, cmp.Compare(a, b))
		})
		if room := s.Limit - len(order); len(next) > room {
			out.Left += len(next) - room
			next = next[:room]
		}
		for _, q := range next {
			at[q] = int32(len(order))
			order = append(order, q)
			out.Levels = append(out.Levels, level)
		}
		ring = next
	}
	for _, p := range order {
		out.Nodes = append(out.Nodes, n.Nodes[p])
		for _, i := range n.near[p] {
			e := n.Edges[i]
			if to, ok := at[e.To]; ok && e.From == p {
				out.Edges = append(out.Edges, Edge{at[p], to, e.Both})
			}
		}
	}
	return out, true
}
