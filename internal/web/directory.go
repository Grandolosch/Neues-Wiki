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
	"github.com/Grandolosch/Neues-Wiki/internal/legend"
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
	Groups  []valueGroup
	Hidden  int // weitere Werte, die nur die Suche zeigt
	Show    bool
	Reset   string
	Matches int
}

// valueGroup sind die Werte einer Region. Alle anderen Werte stehen in einer
// Gruppe ohne Namen.
type valueGroup struct {
	Region valueView
	Values []valueView
}

type valueView struct {
	Name, Value string // Value steht in der Adresse
	Swatch      string
	Count       int
	On          bool

	region string
}

type chosenView struct{ Label, URL string }

type entryGroup struct {
	Letter  string
	Total   int // auch auf anderen Blättern
	Entries []entryView
}

type entryView struct {
	catalog.Entry
	URL, Backlinks string
	Values         []propValue
}

// directory zeigt alle Seiten einer Art von A bis Z.
func (s *Server) directory(w http.ResponseWriter, r *http.Request) {
	nr, err := strconv.Atoi(r.PathValue("nr"))
	if err != nil || nr < 1 || nr > len(s.cfg().Kinds) {
		s.notFound(w, r, "")
		return
	}
	kind := s.cfg().Kinds[nr-1]
	q := r.URL.Query()
	display := session(r).Display
	c := s.wiki.Catalog()

	var cats []wiki.Category
	for _, cat := range s.wiki.Categories() {
		if cat.Filter && cat.For(kind.Folder) && (filterOn(display, cat) || usesFilter(q, cat.Name)) {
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
	leg := s.wiki.Legend()
	places := map[string]bool{}
	for _, cat := range cats {
		places[pages.Key(cat.Name)] = cat.Places
	}
	resolve := func(category, value string) (key, region string) {
		if !places[category] {
			return value, ""
		}
		key = leg.Resolve(legend.Places, value)
		return key, pages.Key(leg.Groups[legend.Places][key].Region)
	}
	f := catalog.Filter{Kind: nr - 1, Any: d.Any, Resolve: resolve}
	for _, e := range q["e"] {
		name, value, _ := strings.Cut(e, ":")
		i := slices.IndexFunc(cats, func(c wiki.Category) bool { return pages.Key(c.Name) == pages.Key(name) })
		if i < 0 || len(f.Conditions) == maxConditions {
			continue
		}
		want := catalog.Condition{Category: pages.Key(name), Value: catalog.ValueKey(value)}
		if properties.IsNone(value) {
			want.Value = ""
		} else {
			want.Value, _ = resolve(want.Category, want.Value)
		}
		if !slices.Contains(f.Conditions, want) {
			f.Conditions = append(f.Conditions, want)
		}
	}
	for _, e := range q["r"] {
		name, region, _ := strings.Cut(e, ":")
		want := catalog.Condition{Category: pages.Key(name), Region: pages.Key(region)}
		if _, ok := leg.Region(region); ok && places[want.Category] && len(f.Conditions) < maxConditions && !slices.Contains(f.Conditions, want) {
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
		drop := func(param string, match func(value string) bool) string {
			return with(func(n url.Values) {
				n[param] = slices.DeleteFunc(n[param], func(e string) bool {
					c, val, _ := strings.Cut(e, ":")
					return pages.Key(c) == key && match(val)
				})
			})
		}
		find := pages.Fold(fv.Search)
		var values []valueView
		add := func(label, value, region string) {
			cond := catalog.Condition{Category: key, Value: value}
			v := valueView{Name: label, Value: name + ":" + label, Count: list.Counts[cond], On: slices.Contains(f.Conditions, cond), region: region}
			if value != "" {
				v.Swatch = s.swatch(cats[i], label)
			}
			if v.On {
				fv.Chosen++
				d.Chosen = append(d.Chosen, chosenView{name + ": " + label, drop("e", func(val string) bool {
					k, _ := resolve(key, catalog.ValueKey(val))
					return k == value || value == "" && properties.IsNone(val)
				})})
			}
			found := find == "" || strings.Contains(pages.Fold(label), find) || region != "" && strings.Contains(pages.Fold(region), find)
			if v.On || found && (v.Count > 0 || find != "") {
				values = append(values, v)
			}
		}
		done := map[string]bool{}
		for _, v := range c.Values(name) {
			label := v.Name
			k, _ := resolve(key, v.Key)
			if done[k] {
				continue
			}
			done[k] = true
			region := ""
			if e, ok := leg.Groups[cats[i].LegendGroup()][k]; ok {
				label, region = e.Name, e.Region
			}
			add(label, k, region)
		}
		values, fv.Hidden = busiest(values, valuesPerTab)
		add(properties.None, "", "")
		fv.Groups = s.grouped(values, func(r legend.Region) valueView {
			cond := catalog.Condition{Category: key, Region: pages.Key(r.Name)}
			v := valueView{Name: r.Name, Value: name + ":" + r.Name, Count: list.Counts[cond], On: slices.Contains(f.Conditions, cond), Swatch: swatch(legend.Style{Hue: r.Hue})}
			if v.On {
				fv.Chosen++
				d.Chosen = append(d.Chosen, chosenView{name + ": " + r.Name, drop("r", func(val string) bool { return pages.Key(val) == cond.Region })})
			}
			return v
		})
		if fv.Chosen > 0 {
			fv.Reset = with(func(n url.Values) {
				for _, param := range []string{"e", "r"} {
					n[param] = slices.DeleteFunc(n[param], func(e string) bool { c, _, _ := strings.Cut(e, ":"); return pages.Key(c) == key })
				}
			})
		}
		d.Filters = append(d.Filters, fv)
	}
	if len(f.Conditions) > 0 || d.Filtered {
		d.Reset = with(func(n url.Values) { n.Del("e"); n.Del("r"); n.Del("b") })
	}

	from := (page - 1) * pageSize
	shown := list.Entries[min(from, len(list.Entries)):min(from+pageSize, len(list.Entries))]
	d.Shown = len(shown)
	for _, e := range shown {
		ev := entryView{Entry: e, URL: s.pageURL(e.Path), Backlinks: "/-/verweise" + pages.URL(e.Path)}
		if e.Page != nil {
			for i, name := range names {
				if show[i] {
					for _, value := range e.Page.Values(pages.Key(name)) {
						ev.Values = append(ev.Values, propValue{Name: value, Swatch: s.swatch(cats[i], value)})
					}
				}
			}
		}
		if n := len(d.Groups); n == 0 || d.Groups[n-1].Letter != e.Initial {
			d.Groups = append(d.Groups, entryGroup{Letter: e.Initial, Total: list.Letters[e.Initial]})
		}
		g := &d.Groups[len(d.Groups)-1]
		g.Entries = append(g.Entries, ev)
	}

	v := s.newView(r, kind.Plural)
	for i, k := range s.cfg().Kinds {
		d.Tabs = append(d.Tabs, navItem{Title: k.Plural, Symbol: kindSymbol(i), URL: "/-/alle/" + strconv.Itoa(i+1), Current: i == nr-1})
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

// grouped teilt Orte nach Regionen auf. Regionen ohne passenden Ort fehlen.
func (s *Server) grouped(values []valueView, region func(legend.Region) valueView) []valueGroup {
	rest := valueGroup{}
	at := map[string]int{}
	var out []valueGroup
	for _, r := range s.wiki.Legend().Regions {
		if slices.ContainsFunc(values, func(v valueView) bool { return pages.Key(v.region) == pages.Key(r.Name) }) {
			at[pages.Key(r.Name)] = len(out)
			out = append(out, valueGroup{Region: region(r)})
		}
	}
	for _, v := range values {
		if i, ok := at[pages.Key(v.region)]; ok && v.region != "" {
			out[i].Values = append(out[i].Values, v)
		} else {
			rest.Values = append(rest.Values, v)
		}
	}
	if len(rest.Values) > 0 {
		out = append(out, rest)
	}
	return out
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
		if target := s.oldPageAddress(path); target != "" {
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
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
				c.Filter, c.Later = r.PostForm.Has("filter:"+c.Name), !r.PostForm.Has("gleich:"+c.Name)
				c.Color, c.Places = r.PostForm.Has("farbe:"+c.Name), r.PostForm.Has("orte:"+c.Name)
				c.Kinds = r.PostForm["art:"+c.Name]
			})
		case "anlegen":
			notice = "angelegt"
			err = s.wiki.AddCategory(ctx, wiki.Category{Name: r.PostFormValue("name"), Kinds: r.PostForm["art"], Filter: r.PostForm.Has("filter"), Later: !r.PostForm.Has("gleich"), Color: r.PostForm.Has("farbe"), Places: r.PostForm.Has("orte")})
		case "aufnehmen":
			notice = "angelegt"
			err = s.wiki.AddCategory(ctx, wiki.Category{Name: name, Filter: true, Later: s.wiki.FiltersLater(), Color: true})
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
		"List": list, "Unknown": s.wiki.UnknownCategories(), "Later": s.wiki.FiltersLater(), "Name": r.PostFormValue("name"),
	})
}

// display speichert die persönlichen Anzeigeoptionen aus „Mein Konto“.
func (s *Server) display(r *http.Request) accounts.Display {
	d := accounts.Display{Missing: r.PostFormValue("fehlende") != "", Merge: r.PostFormValue("zusammen") != "", Models: r.PostFormValue("modelle") != ""}
	for _, name := range r.PostForm["bekannt"] {
		if slices.Contains(r.PostForm["filter"], name) {
			d.Shown = append(d.Shown, name)
		} else {
			d.Hidden = append(d.Hidden, name)
		}
	}
	return d
}

// filterOn meldet, ob jemand den Filter einer Kategorie im Verzeichnis sieht.
// Ohne eigene Wahl gilt, was Admins vorgeben.
func filterOn(d accounts.Display, c wiki.Category) bool {
	in := func(list []string) bool {
		return slices.ContainsFunc(list, func(n string) bool { return pages.Key(n) == pages.Key(c.Name) })
	}
	return !in(d.Hidden) && (!c.Later || in(d.Shown))
}

// usesFilter meldet, ob eine Adresse nach dieser Kategorie filtert. So führt
// ein Klick auf einen Wert auch dann zum Ziel, wenn der Filter sonst fehlt.
func usesFilter(q url.Values, category string) bool {
	return slices.ContainsFunc(append(slices.Clone(q["e"]), q["r"]...), func(e string) bool {
		name, _, _ := strings.Cut(e, ":")
		return pages.Key(name) == pages.Key(category)
	})
}

type filterChoice struct {
	Name string
	On   bool
}

func (s *Server) filterChoices(d accounts.Display) []filterChoice {
	var out []filterChoice
	for _, c := range s.wiki.Categories() {
		if c.Filter {
			out = append(out, filterChoice{c.Name, filterOn(d, c)})
		}
	}
	slices.SortStableFunc(out, func(a, b filterChoice) int { return cmp.Compare(pages.Fold(a.Name), pages.Fold(b.Name)) })
	return out
}

// InRegion meldet für die Vorlage, ob der Wert unter einer Region steht.
func (v valueView) InRegion() bool { return v.region != "" }
