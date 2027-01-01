package web

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/legend"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/properties"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

const (
	maxSuggestions = 8
	searchTime     = 2 * time.Second
	matchesPerPage = 50
	maxLinked      = 100 // je Gruppe in der Seitenleiste
)

// suggestion ist ein Vorschlag der Schnellsuche.
type suggestion struct {
	Title string `json:"title"`
	Path  string `json:"path"`
	URL   string `json:"url"`
	Kind  string `json:"kind"`
}

func (s *Server) suggest(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.suggestions(r.URL.Query().Get("suche")))
}

func (s *Server) suggestions(query string) []suggestion {
	out := []suggestion{}
	if n := utf8.RuneCountInString(strings.TrimSpace(query)); n < 2 || n > 200 {
		return out
	}
	for _, p := range s.wiki.Catalog().Suggest(query, maxSuggestions) {
		out = append(out, suggestion{p.Title, p.Path, s.pageURL(p.Path), s.kindName(p.Kind)})
	}
	return out
}

func (s *Server) kindName(nr int) string {
	if nr == catalog.System {
		return "Systemseite"
	}
	return s.cfg().Kinds[nr].Name
}

// pageURL ist die Adresse einer Seite. Die Startseite steht unter /.
func (s *Server) pageURL(path string) string {
	if c := s.cfg(); c.StartView == "" && pages.Key(path) == pages.Key(c.StartPage) {
		return "/"
	}
	return pages.URL(path)
}

type searchData struct {
	Query   catalog.Query
	Asked   bool
	Partial bool
	Names   []suggestion // ähnliche Seitennamen
	Matches []matchView
	Places  int
}

type matchView struct {
	catalog.Match
	Kind string
}

// search ist die Volltextsuche.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	d := searchData{Query: catalog.Query{Text: q.Get("q"), Case: q.Get("gross") != "", Pattern: q.Get("muster") != ""}}
	v := s.newView(r, "Suche")
	v.NoIndex = true
	status := http.StatusOK
	if strings.TrimSpace(d.Query.Text) != "" {
		// Aufwendige Suchen laufen nur einzeln, damit das Lesen schnell bleibt.
		select {
		case s.searching <- struct{}{}:
			defer func() { <-s.searching }()
		case <-r.Context().Done():
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), searchTime)
		defer cancel()
		found, err := s.wiki.Catalog().Search(ctx, d.Query)
		if r.Context().Err() != nil {
			return
		}
		if err != nil {
			text := []rune(err.Error())
			v.Problem, status = strings.ToUpper(string(text[:1]))+string(text[1:])+".", http.StatusUnprocessableEntity
		} else {
			d.Asked, d.Partial = true, found.Partial
			for _, m := range found.Matches {
				d.Places += m.Count
			}
			page := pageNumber(r)
			v.paginateBy(len(found.Matches), page, matchesPerPage)
			v.keepQuery(r)
			from := min((page-1)*matchesPerPage, len(found.Matches))
			for _, m := range found.Matches[from:min(from+matchesPerPage, len(found.Matches))] {
				d.Matches = append(d.Matches, matchView{m, s.kindName(m.Page.Kind)})
			}
			if page == 1 && !d.Query.Pattern {
				d.Names = s.suggestions(d.Query.Text)
			}
		}
		v.Title = "Suche nach „" + clip(d.Query.Text, 60) + "“"
	}
	v.Search = d.Query.Text
	v.Data = d
	s.render(w, r, status, "suche.html", v)
}

func clip(text string, limit int) string {
	if r := []rune(text); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return text
}

// pagingLinks sind alle Adressen zum Blättern, leere eingeschlossen.
func (v *view) pagingLinks() []*string {
	links := []*string{&v.Prev, &v.Next}
	for i := range v.Sheets {
		links = append(links, &v.Sheets[i].URL)
	}
	return links
}

// keepQuery behält beim Blättern die übrigen Angaben der Adresse.
func (v *view) keepQuery(r *http.Request) {
	for _, link := range v.pagingLinks() {
		if *link == "" {
			continue
		}
		q := r.URL.Query()
		q.Set("blatt", strings.TrimPrefix(*link, "?blatt="))
		q.Del("teil")
		*link = "?" + q.Encode()
	}
}

type referenceView struct {
	Page   *catalog.Page
	Kind   string
	Places []placeView
}

type placeView struct {
	Line int
	Text string
	URL  string
}

type backlinksData struct {
	Exists    bool
	URL       string
	Register  navItem // Verzeichnis der Seitenart
	CreateURL string
	List      []referenceView
	Places    int
	Pages     int
}

const referencesPerPage = 100

// backlinks zeigt, wo überall auf eine Seite verwiesen wird. Die Seite muss
// es dafür noch nicht geben.
func (s *Server) backlinks(w http.ResponseWriter, r *http.Request) {
	path := pages.Clean(r.PathValue("path"))
	if path == "" {
		s.notFound(w, r, "")
		return
	}
	c := s.wiki.Catalog()
	d := backlinksData{}
	if kind, ok := s.cfg().KindOf(path); ok {
		at := slices.Index(s.cfg().Kinds, kind)
		d.Register = navItem{Title: "Zum Register: " + kind.Plural, URL: "/-/alle/" + strconv.Itoa(at+1)}
	}
	if p := c.Find(path); p != nil {
		path, d.Exists, d.URL = p.Path, true, s.pageURL(p.Path)
	} else if s.mayEdit(r, path) {
		if clean, err := pages.Sanitize(path); err == nil && clean == path {
			d.CreateURL = "/-/bearbeiten" + pages.URL(path)
		}
	}
	refs := c.References(path)
	d.Pages = len(refs)
	for _, ref := range refs {
		d.Places += len(ref.Places)
	}
	page := pageNumber(r)
	from := min((page-1)*referencesPerPage, len(refs))
	for _, ref := range refs[from:min(from+referencesPerPage, len(refs))] {
		rv := referenceView{Page: ref.From, Kind: s.kindName(ref.From.Kind)}
		for _, pl := range ref.Places {
			rv.Places = append(rv.Places, placeView{pl.Line, around(ref.From.LineAt(pl.Line), nth(ref.From, pl.Line, pl.Nr)), s.pageURL(ref.From.Path) + "#verweis-" + strconv.Itoa(pl.Nr)})
		}
		d.List = append(d.List, rv)
	}
	v := s.newView(r, "Verlinkungen auf „"+pages.Base(path)+"“")
	v.NoIndex = true
	v.paginateBy(len(refs), page, referencesPerPage)
	v.Data = d
	s.render(w, r, http.StatusOK, "verweise.html", v)
}

// nth zählt, der wievielte Link seiner Zeile eine Fundstelle ist.
func nth(p *catalog.Page, line, nr int) int {
	n := 0
	for _, l := range p.Links {
		for _, pl := range l.Places {
			if pl.Line == line && pl.Nr < nr {
				n++
			}
		}
	}
	return n
}

// around kürzt eine lange Zeile auf die Umgebung ihres n-ten Links.
func around(line string, n int) string {
	const side = 110
	line = strings.TrimSpace(line)
	if utf8.RuneCountInString(line) <= 2*side {
		return line
	}
	at := 0
	for i := 0; ; i++ {
		next := strings.Index(line[at:], "[[")
		if next < 0 {
			break
		}
		at += next
		if i == n {
			break
		}
		at += 2
	}
	start := utf8.RuneCountInString(line[:at])
	r := []rune(line)
	from, to := max(0, start-side), min(len(r), start+side)
	out := string(r[from:to])
	if from > 0 {
		out = "…" + out
	}
	if to < len(r) {
		out += "…"
	}
	return out
}

// linkGroup ist ein Abschnitt der verlinkten Seiten in der Seitenleiste.
type linkGroup struct {
	Title string
	Total int
	List  []linkView
	More  string // Adresse der vollständigen Liste
}

type linkView struct {
	Title, URL, Mark, Hint string
	Missing                bool
}

// linked stellt die verlinkten Seiten zusammen. Die Seitenart ohne eigenen
// Ordner ist nach Richtung getrennt, alle anderen bilden je eine Gruppe.
func (s *Server) linked(path string, merge bool, limit int) []linkGroup {
	main := slices.IndexFunc(s.cfg().Kinds, func(k config.Kind) bool { return k.Folder == "" })
	type groupKey struct {
		kind int
		in   bool
	}
	groups := map[groupKey]*linkGroup{}
	add := func(k groupKey, title string, n catalog.Neighbor) {
		g := groups[k]
		if g == nil {
			g = &linkGroup{Title: title}
			groups[k] = g
		}
		g.Total++
		if len(g.List) >= limit {
			g.More = "/-/verlinkt" + pages.URL(path)
			return
		}
		l := linkView{Title: n.Title, URL: s.pageURL(n.Path), Missing: n.Missing}
		switch {
		case n.Kind == main && !merge: // die Richtung steht in der Überschrift
		case n.In && n.Out:
			l.Mark, l.Hint = "↔", "Verlinkung in beide Richtungen"
		case n.Out:
			l.Mark, l.Hint = "→", "Diese Seite verlinkt dorthin"
		default:
			l.Mark, l.Hint = "←", "Von dort verlinkt"
		}
		g.List = append(g.List, l)
	}
	for _, n := range s.wiki.Catalog().Neighbors(path) {
		title := s.cfg().Kinds[n.Kind].Plural
		if n.Kind != main || merge {
			add(groupKey{kind: n.Kind}, title, n)
			continue
		}
		if n.Out {
			add(groupKey{kind: n.Kind}, "Ausgehend verlinkte "+title, n)
		}
		if n.In {
			add(groupKey{n.Kind, true}, "Eingehend verlinkte "+title, n)
		}
	}
	var out []linkGroup
	order := []int{main}
	for i := range s.cfg().Kinds {
		if i != main {
			order = append(order, i)
		}
	}
	for _, kind := range order {
		for _, in := range []bool{false, true} {
			if g := groups[groupKey{kind, in}]; g != nil {
				out = append(out, *g)
			}
		}
	}
	return out
}

// linkedPages ist die vollständige Liste zur Seitenleiste.
func (s *Server) linkedPages(w http.ResponseWriter, r *http.Request) {
	p := s.wiki.Catalog().Find(r.PathValue("path"))
	if p == nil {
		s.notFound(w, r, pages.Clean(r.PathValue("path")))
		return
	}
	v := s.newView(r, "Verlinkt mit „"+p.Title+"“")
	v.NoIndex = true
	v.Path = p.Path
	v.Data = s.linked(p.Path, session(r).Display.Merge, math.MaxInt)
	s.render(w, r, http.StatusOK, "verlinkt.html", v)
}

// propView ist eine Kategorie über dem Text einer Seite.
type propView struct {
	Name   string
	Values []propValue
}

type propValue struct {
	Name, URL string
	Swatch    string // Klassen für Farbe und Muster der Legende
}

// swatch nennt die Klassen, mit denen das Stylesheet einen Wert darstellt.
func swatch(st legend.Style) string {
	return fmt.Sprintf("h%d t%d m%d", st.Hue, st.Tone, st.Pattern)
}

func (s *Server) swatch(c wiki.Category, value string) string {
	if e, ok := s.wiki.Legend().Find(c.LegendGroup(), catalog.ValueKey(value)); ok {
		return swatch(e.Style)
	}
	return ""
}

func (s *Server) propViews(r *http.Request, kind int, list []properties.Property) []propView {
	var out []propView
	for _, p := range list {
		if len(p.Values) == 0 {
			continue
		}
		pv := propView{Name: p.Name}
		c, ok := s.wiki.Category(p.Name)
		link := ok && c.Filter && kind >= 0 && s.allowed(r, toRead)
		for _, value := range p.Values {
			v := propValue{Name: value}
			if ok {
				v.Swatch = s.swatch(c, value)
			}
			if link {
				v.URL = "/-/alle/" + strconv.Itoa(kind+1) + "?" + url.Values{"e": {c.Name + ":" + value}}.Encode()
			}
			pv.Values = append(pv.Values, v)
		}
		out = append(out, pv)
	}
	return out
}

// usedValues schlägt im Editor Werte vor, die es in einer Kategorie schon gibt.
func (s *Server) usedValues(w http.ResponseWriter, r *http.Request) {
	q := pages.Fold(strings.TrimSpace(r.URL.Query().Get("suche")))
	var first, second []string
	for _, v := range s.wiki.Catalog().Values(r.URL.Query().Get("kategorie")) {
		name := pages.Fold(v.Name)
		switch {
		case strings.HasPrefix(name, q):
			first = append(first, v.Name)
		case strings.Contains(name, q):
			second = append(second, v.Name)
		}
	}
	all := append(append([]string{}, first...), second...)
	writeJSON(w, http.StatusOK, all[:min(len(all), 12)])
}
