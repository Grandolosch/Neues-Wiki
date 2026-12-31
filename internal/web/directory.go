package web

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/properties"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

const (
	pageSize      = 500
	valuesPerTab  = 200 // mehr findet die Suche im Reiter
	maxConditions = 50
)

// directoryData ist das Verzeichnis einer Seitenart.
type directoryData struct {
	Nr       int
	Tabs     []navItem
	Any      bool
	Letters  []letterView
	Filtered bool // nach Buchstaben gefiltert
	Filters  []filterView
	Chosen   []chosenView
	Groups   []entryGroup
	Shown    int // Einträge auf diesem Blatt
	Headings bool
	Missing  bool // zeigt nicht angelegte Seiten
	Offer    bool // Schalter dafür anbieten
	Blocked  bool // bei aktivem Eigenschaftsfilter ausgeblendet
	Reset    string
}

type letterView struct {
	Letter string
	Count  int
	URL    string
	On     bool
}

type filterView struct {
	Nr      int
	Name    string
	Chosen  int
	Search  string
	Values  []valueView
	Hidden  int // weitere Werte, die nur die Suche zeigt
	Show    bool
	Reset   string
	Matches int
}

type valueView struct {
	Name, Value string // Value steht in der Adresse
	Count       int
	On          bool
}

type chosenView struct{ Label, URL string }

type entryGroup struct {
	Letter  string
	Entries []entryView
}

type entryView struct {
	catalog.Entry
	URL, Backlinks string
	Values         []string
}

// directory zeigt alle Seiten einer Art von A bis Z.
func (s *Server) directory(w http.ResponseWriter, r *http.Request) {
	nr, err := strconv.Atoi(r.PathValue("nr"))
	if err != nil || nr < 1 || nr > len(s.cfg.Kinds) {
		s.notFound(w, r, "")
		return
	}
	kind := s.cfg.Kinds[nr-1]
	q := r.URL.Query()
	display := session(r).Display
	c := s.wiki.Catalog()

	var cats []wiki.Category
	for _, cat := range s.wiki.Categories() {
		if cat.Filter && cat.For(kind.Folder) && !slices.ContainsFunc(display.Hidden, func(h string) bool { return pages.Key(h) == pages.Key(cat.Name) }) {
			cats = append(cats, cat)
		}
	}
	names := make([]string, len(cats))
	for i, cat := range cats {
		names[i] = cat.Name
	}

	d := directoryData{Nr: nr, Headings: q.Get("ueberschriften") != "", Offer: display.Missing}
	switch q.Get("verknuepfung") {
	case "oder":
		d.Any = true
	case "und":
	default:
		if cookie, err := r.Cookie("verknuepfung"); err == nil {
			d.Any = cookie.Value == "oder"
		}
	}
	f := catalog.Filter{Kind: nr - 1, Any: d.Any}
	for _, e := range q["e"] {
		name, value, _ := strings.Cut(e, ":")
		i := slices.IndexFunc(cats, func(c wiki.Category) bool { return pages.Key(c.Name) == pages.Key(name) })
		if i < 0 || len(f.Conditions) == maxConditions {
			continue
		}
		want := catalog.Condition{Category: pages.Key(name), Value: catalog.ValueKey(value)}
		if properties.IsNone(value) {
			want.Value = ""
		}
		if !slices.Contains(f.Conditions, want) {
			f.Conditions = append(f.Conditions, want)
		}
	}
	for _, b := range q["b"] {
		if b = strings.ToUpper(b); b != "" && !slices.Contains(f.Letters, b) {
			f.Letters = append(f.Letters, b)
		}
	}
	d.Blocked = len(f.Conditions) > 0
	d.Missing = d.Offer && q.Get("fehlende") != ""
	f.Missing = d.Missing
	list := c.List(f, names)

	// Links behalten die übrige Auswahl.
	with := func(change func(url.Values)) string {
		n := url.Values{}
		for k, v := range q {
			if k != "blatt" && k != "hinweis" && !strings.HasPrefix(k, "s.") {
				n[k] = slices.Clone(v)
			}
		}
		change(n)
		return "?" + n.Encode()
	}

	page := pageNumber(r)
	page = min(page, max(1, (len(list.Entries)+pageSize-1)/pageSize))
	first := map[string]int{}
	for i, e := range list.Entries {
		if _, ok := first[e.Initial]; !ok {
			first[e.Initial] = i/pageSize + 1
		}
	}
	d.Filtered = len(f.Letters) > 0
	for _, l := range alphabet(list.Letters, f.Letters) {
		lv := letterView{Letter: l, Count: list.Letters[l], On: slices.Contains(f.Letters, l)}
		if at, ok := first[l]; ok {
			lv.URL = "#b-" + l
			if at != page {
				lv.URL = with(func(n url.Values) { n.Set("blatt", strconv.Itoa(at)) }) + lv.URL
			}
		}
		d.Letters = append(d.Letters, lv)
	}

	show := map[int]bool{}
	for i, name := range names {
		fv := filterView{Nr: i, Name: name, Search: strings.TrimSpace(q.Get("s." + strconv.Itoa(i))), Show: slices.Contains(q["werte"], name)}
		show[i] = fv.Show
		key := pages.Key(name)
		add := func(label, value string) {
			cond := catalog.Condition{Category: key, Value: value}
			on := slices.Contains(f.Conditions, cond)
			v := valueView{Name: label, Value: name + ":" + label, Count: list.Counts[cond], On: on}
			if on {
				fv.Chosen++
				d.Chosen = append(d.Chosen, chosenView{name + ": " + label, with(func(n url.Values) {
					n["e"] = slices.DeleteFunc(n["e"], func(e string) bool {
						c, val, _ := strings.Cut(e, ":")
						return pages.Key(c) == key && (catalog.ValueKey(val) == value || value == "" && properties.IsNone(val))
					})
				})})
			}
			if on || (fv.Search == "" || strings.Contains(pages.Fold(label), pages.Fold(fv.Search))) && (v.Count > 0 || fv.Search != "") {
				fv.Values = append(fv.Values, v)
			}
		}
		for _, v := range c.Values(name) {
			add(v.Name, v.Key)
		}
		fv.Values, fv.Hidden = busiest(fv.Values, valuesPerTab)
		add(properties.None, "")
		if fv.Chosen > 0 {
			fv.Reset = with(func(n url.Values) {
				n["e"] = slices.DeleteFunc(n["e"], func(e string) bool { c, _, _ := strings.Cut(e, ":"); return pages.Key(c) == key })
			})
		}
		d.Filters = append(d.Filters, fv)
	}
	if len(f.Conditions) > 0 || d.Filtered {
		d.Reset = with(func(n url.Values) { n.Del("e"); n.Del("b") })
	}

	from := (page - 1) * pageSize
	shown := list.Entries[min(from, len(list.Entries)):min(from+pageSize, len(list.Entries))]
	d.Shown = len(shown)
	for _, e := range shown {
		ev := entryView{Entry: e, URL: s.pageURL(e.Path), Backlinks: "/-/verweise" + pages.URL(e.Path)}
		if e.Page != nil {
			for i, name := range names {
				if show[i] {
					ev.Values = append(ev.Values, e.Page.Values(pages.Key(name))...)
				}
			}
		}
		if n := len(d.Groups); n == 0 || d.Groups[n-1].Letter != e.Initial {
			d.Groups = append(d.Groups, entryGroup{Letter: e.Initial})
		}
		g := &d.Groups[len(d.Groups)-1]
		g.Entries = append(g.Entries, ev)
	}

	v := s.newView(r, kind.Plural)
	for i, k := range s.cfg.Kinds {
		d.Tabs = append(d.Tabs, navItem{k.Plural, "/-/alle/" + strconv.Itoa(i+1), i == nr-1})
	}
	v.paginateBy(len(list.Entries), page, pageSize)
	v.keepQuery(r)
	v.Data = d
	s.render(w, r, http.StatusOK, "verzeichnis.html", v)
}

// alphabet zeigt immer A bis Z und dazu, was sonst noch vorkommt.
func alphabet(found map[string]int, chosen []string) []string {
	var out []string
	for l := 'A'; l <= 'Z'; l++ {
		out = append(out, string(l))
	}
	var more []string
	add := func(l string) {
		if !slices.Contains(out, l) && !slices.Contains(more, l) && (l == "#" || found[l] > 0) {
			more = append(more, l)
		}
	}
	for l := range found {
		add(l)
	}
	for _, l := range chosen {
		add(l)
	}
	slices.Sort(more)
	return append(out, more...)
}

// busiest behält bei sehr vielen Werten die häufigsten und alle gewählten.
func busiest(list []valueView, limit int) (kept []valueView, hidden int) {
	if len(list) <= limit {
		return list, 0
	}
	counts := make([]int, len(list))
	for i, v := range list {
		counts[i] = v.Count
	}
	slices.SortFunc(counts, func(a, b int) int { return b - a })
	least := counts[limit-1]
	above := 0
	for _, n := range counts {
		if n > least {
			above++
		}
	}
	free := limit - above
	for _, v := range list {
		switch {
		case v.On || v.Count > least:
		case v.Count == least && free > 0:
			free--
		default:
			hidden++
			continue
		}
		kept = append(kept, v)
	}
	return kept, hidden
}

// missing zeigt für einen Ordner dessen Inhalt und sonst den Hinweis auf
// eine fehlende Seite.
func (s *Server) missing(w http.ResponseWriter, r *http.Request, path string) {
	children := s.wiki.Children(path)
	if len(children) == 0 {
		s.notFound(w, r, path)
		return
	}
	v := s.newView(r, pages.Base(path))
	page := pageNumber(r)
	from := min((page-1)*pageSize, len(children))
	v.Data = children[from:min(from+pageSize, len(children))]
	v.paginateBy(len(children), page, pageSize)
	s.render(w, r, http.StatusOK, "liste.html", v)
}

type categoryView struct {
	wiki.Category
	Nr     int
	Pages  int
	Values int
}

// categories verwaltet die Kategorien der Eigenschaften.
func (s *Server) categories(w http.ResponseWriter, r *http.Request) {
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		ctx := r.Context()
		notice := "geaendert"
		var err error
		do, name, _ := strings.Cut(r.PostFormValue("tun"), ":")
		switch do {
		case "speichern":
			err = s.wiki.UpdateCategories(ctx, func(c *wiki.Category) {
				if !slices.Contains(r.PostForm["bekannt"], c.Name) {
					return // inzwischen von jemand anderem angelegt
				}
				c.Filter = r.PostForm.Has("filter:" + c.Name)
				c.Kinds = r.PostForm["art:"+c.Name]
			})
		case "anlegen":
			notice = "angelegt"
			err = s.wiki.AddCategory(ctx, wiki.Category{Name: r.PostFormValue("name"), Kinds: r.PostForm["art"], Filter: r.PostForm.Has("filter")})
		case "aufnehmen":
			notice = "angelegt"
			err = s.wiki.AddCategory(ctx, wiki.Category{Name: name, Filter: true})
		case "loeschen":
			notice = "entfernt"
			err = s.wiki.RemoveCategory(ctx, name)
		default:
			err = wiki.UserError("Diese Aktion gibt es nicht.")
		}
		if err == nil {
			s.redirect(w, r, "/-/eigenschaften", notice)
			return
		}
		trouble, status = problem(r, err)
	}
	used := map[string]int{}
	for _, u := range s.wiki.Catalog().UsedCategories() {
		used[pages.Key(u.Name)] = u.Pages
	}
	var list []categoryView
	for i, c := range s.wiki.Categories() {
		list = append(list, categoryView{c, i, used[pages.Key(c.Name)], len(s.wiki.Catalog().Values(c.Name))})
	}
	s.form(w, r, status, "Eigenschaften", trouble, "eigenschaften.html", map[string]any{
		"List": list, "Unknown": s.wiki.UnknownCategories(), "Name": r.PostFormValue("name"),
	})
}

// display speichert die persönlichen Anzeigeoptionen aus „Mein Konto“.
func (s *Server) display(r *http.Request) accounts.Display {
	d := accounts.Display{Missing: r.PostFormValue("fehlende") != "", Merge: r.PostFormValue("zusammen") != ""}
	for _, name := range r.PostForm["bekannt"] {
		if !slices.Contains(r.PostForm["filter"], name) {
			d.Hidden = append(d.Hidden, name)
		}
	}
	return d
}

type filterChoice struct {
	Name string
	On   bool
}

func (s *Server) filterChoices(d accounts.Display) []filterChoice {
	var out []filterChoice
	for _, c := range s.wiki.Categories() {
		if c.Filter {
			out = append(out, filterChoice{c.Name, !slices.Contains(d.Hidden, c.Name)})
		}
	}
	slices.SortStableFunc(out, func(a, b filterChoice) int { return cmp.Compare(pages.Fold(a.Name), pages.Fold(b.Name)) })
	return out
}
