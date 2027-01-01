package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/layout"
	"github.com/Grandolosch/Neues-Wiki/internal/legend"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

const (
	maxLevels   = 5
	maxNetNodes = 1500 // im Netz einer Seite
)

// netWidth liest, ob und wie breit die Netzspalte offen ist.
func netWidth(r *http.Request) int {
	c, err := r.Cookie("netz")
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(c.Value)
	if err != nil || n < 20 || n > 70 {
		return 0
	}
	return n / 2 * 2 // das Stylesheet kennt gerade Zahlen
}

type netKind struct {
	Name   string `json:"name"`
	Plural string `json:"plural"`
	Main   bool   `json:"main,omitempty"` // Seitenart ohne eigenen Ordner
}

func (s *Server) netKinds() []netKind {
	var out []netKind
	for _, k := range s.cfg().Kinds {
		out = append(out, netKind{k.Name, k.Plural, k.Folder == ""})
	}
	return out
}

// mainKind ist die Seitenart ohne eigenen Ordner.
func (s *Server) mainKind() netKind {
	kinds := s.netKinds()
	return kinds[max(0, slices.IndexFunc(kinds, func(k netKind) bool { return k.Main }))]
}

type netNode struct {
	Title   string              `json:"title"`
	URL     string              `json:"url"`
	Kind    int                 `json:"kind"`
	Missing bool                `json:"missing,omitempty"`
	Level   int                 `json:"level"`
	Degree  int                 `json:"degree"`
	X       int                 `json:"x"`
	Y       int                 `json:"y"`
	Props   map[string][]string `json:"props,omitempty"`
}

type netChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type netAnswer struct {
	Nodes  []netNode                          `json:"nodes"` // zuerst die Hauptseite
	Edges  [][3]int32                         `json:"edges"` // von, nach, 1 bei beiden Richtungen
	Left   int                                `json:"left"`
	Kinds  []netKind                          `json:"kinds"`
	Colors []string                           `json:"colors"` // Kategorien, die als Farbmodus taugen
	Styles map[string]map[string]legend.Style `json:"styles"` // Kategorie -> Wert -> Darstellung
	Models []netChoice                        `json:"models"`
}

func (s *Server) netModels(r *http.Request) []netChoice {
	n := 1
	if s.allowed(r, adminOnly) && session(r).Display.Models {
		n = len(layout.Models)
	}
	var out []netChoice
	for _, m := range layout.Models[:n] {
		out = append(out, netChoice{m.ID, m.Name})
	}
	return out
}

// netData liefert das Netz rund um eine Seite mit fertiger Anordnung.
func (s *Server) netData(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	levels, err := strconv.Atoi(q.Get("umkreis"))
	if err != nil {
		levels = 1
	}
	out := netAnswer{Nodes: []netNode{}, Edges: [][3]int32{}, Kinds: s.netKinds(), Colors: []string{}, Styles: map[string]map[string]legend.Style{}, Models: s.netModels(r)}
	part, ok := s.wiki.Catalog().Net().Around(r.PathValue("path"), catalog.Scope{Levels: min(max(levels, 1), maxLevels), Limit: maxNetNodes, Skip: func(n *catalog.Node) bool {
		return n.Page == nil && q.Get("fehlende") == "" || !out.Kinds[n.Kind].Main && q.Get("arten") == ""
	}})
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Zu dieser Seite gibt es kein Netz."})
		return
	}
	model := q.Get("anordnung")
	if !slices.ContainsFunc(out.Models, func(m netChoice) bool { return m.ID == model }) {
		model = out.Models[0].ID
	}
	pos, err := wiki.ArrangeSection(r.Context(), model, part)
	if err != nil {
		return // die Anfrage ist abgebrochen
	}
	out.Left = part.Left
	cats := s.wiki.Categories()
	for _, c := range cats {
		if c.Color {
			out.Colors = append(out.Colors, c.Name)
		}
	}
	for i, n := range part.Nodes {
		node := netNode{Title: n.Title, URL: s.pageURL(n.Path), Kind: n.Kind, Missing: n.Page == nil, Level: part.Levels[i], Degree: n.Degree, X: int(pos[i].X), Y: int(pos[i].Y)}
		if n.Page != nil {
			for _, prop := range n.Page.Props {
				k := slices.IndexFunc(cats, func(c wiki.Category) bool { return pages.Key(c.Name) == pages.Key(prop.Name) })
				if k < 0 || len(prop.Values) == 0 {
					continue
				}
				if node.Props == nil {
					node.Props = map[string][]string{}
				}
				c := cats[k]
				for _, value := range prop.Values {
					e, ok := s.wiki.Legend().Find(c.LegendGroup(), catalog.ValueKey(value))
					if ok && c.Color {
						value = e.Name // eine Schreibweise für alle
						if out.Styles[c.Name] == nil {
							out.Styles[c.Name] = map[string]legend.Style{}
						}
						out.Styles[c.Name][value] = e.Style
					}
					node.Props[c.Name] = append(node.Props[c.Name], value)
				}
			}
		}
		out.Nodes = append(out.Nodes, node)
	}
	for _, e := range part.Edges {
		both := int32(0)
		if e.Both {
			both = 1
		}
		out.Edges = append(out.Edges, [3]int32{e.From, e.To, both})
	}
	writeJSON(w, http.StatusOK, out)
}

// net ist das Netz einer Seite als eigene Ansicht mit Suche.
func (s *Server) net(w http.ResponseWriter, r *http.Request) {
	path := pages.Clean(r.PathValue("path"))
	part, ok := s.wiki.Catalog().Net().Around(path, catalog.Scope{Limit: 1})
	if !ok {
		s.notFound(w, r, path)
		return
	}
	n := part.Nodes[0]
	v := s.newView(r, "Netz: "+n.Title)
	v.NoIndex = true
	v.Data = map[string]any{"Path": n.Path, "Title": n.Title, "URL": s.pageURL(n.Path), "Linked": "/-/verlinkt" + pages.URL(n.Path), "Kind": s.mainKind()}
	s.render(w, r, http.StatusOK, "netz.html", v)
}

// netMap ist das globale Netz.
func (s *Server) netMap(w http.ResponseWriter, r *http.Request) {
	v := s.newView(r, "Globales Netz")
	v.Data = s.mainKind()
	s.render(w, r, http.StatusOK, "karte.html", v)
}

// mapAnswer ist das globale Netz in knapper Form, denn es enthält alle Seiten.
type mapAnswer struct {
	Paths   []string    `json:"paths"`
	Kind    []int       `json:"kind"`
	Missing []int       `json:"missing"` // Nummern der Punkte ohne Seite
	XY      []int       `json:"xy"`
	Edges   []int32     `json:"edges"` // von, nach, von, nach
	Kinds   []netKind   `json:"kinds"`
	Models  []netChoice `json:"models"`
}

// netCache bewahrt die fertigen Antworten zum heutigen Netz auf.
type netCache struct {
	mu    sync.Mutex
	net   *catalog.Net
	turn  int
	ready map[string][]byte
}

func (s *Server) mapData(w http.ResponseWriter, r *http.Request) {
	model := r.URL.Query().Get("anordnung")
	if !slices.Contains(layout.Global, model) {
		model = layout.Global[0]
	}
	body, etag, err := s.mapBody(r.Context(), model)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.fail(w, r, err)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", etag)
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(body)
}

func (s *Server) mapBody(ctx context.Context, model string) (body []byte, etag string, err error) {
	m, err := s.wiki.Map(ctx)
	if err != nil {
		return nil, "", err
	}
	etag = fmt.Sprintf(`"%s-%s-%x-%d"`, s.look().Shell, model, m.Net.Print(), m.Turn)
	c := &s.globalNet
	c.mu.Lock()
	if c.net != m.Net || c.turn != m.Turn {
		c.net, c.turn, c.ready = m.Net, m.Turn, map[string][]byte{}
	}
	body = c.ready[model]
	c.mu.Unlock()
	if body != nil {
		return body, etag, nil
	}
	pos := m.Pos
	if model != layout.Global[0] {
		if pos, err = layout.Run(ctx, model, wiki.Graph(m.Net, -1)); err != nil {
			return nil, "", err
		}
	}
	out := mapAnswer{Kinds: s.netKinds(), Missing: []int{}, Edges: make([]int32, 0, 2*len(m.Net.Edges))}
	for i, n := range m.Net.Nodes {
		out.Paths = append(out.Paths, n.Path)
		out.Kind = append(out.Kind, n.Kind)
		out.XY = append(out.XY, int(pos[i].X), int(pos[i].Y))
		if n.Page == nil {
			out.Missing = append(out.Missing, i)
		}
	}
	for _, e := range m.Net.Edges {
		out.Edges = append(out.Edges, e.From, e.To)
	}
	for _, id := range layout.Global {
		i := slices.IndexFunc(layout.Models, func(m layout.Model) bool { return m.ID == id })
		out.Models = append(out.Models, netChoice{id, layout.Models[i].Name})
	}
	if body, err = json.Marshal(out); err != nil {
		return nil, "", err
	}
	c.mu.Lock()
	if c.net == m.Net && c.turn == m.Turn {
		c.ready[model] = body
	}
	c.mu.Unlock()
	return body, etag, nil
}
