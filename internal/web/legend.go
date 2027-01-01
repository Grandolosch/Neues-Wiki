package web

import (
	"cmp"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/geo"
	"github.com/Grandolosch/Neues-Wiki/internal/legend"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

const conflictsShown = 30

// newRegion steht in der Auswahl für „Neue Region anlegen“.
const newRegion = "+"

type legendGroup struct{ ID, Title string }

// legendGroups nennt die Gruppen der Legende: alle Orte gemeinsam, dann jede
// weitere Kategorie.
func (s *Server) legendGroups() []legendGroup {
	var out []legendGroup
	var places []string
	for _, c := range s.wiki.Categories() {
		if c.Places {
			places = append(places, c.Name)
		} else {
			out = append(out, legendGroup{c.LegendGroup(), c.Name})
		}
	}
	switch len(places) {
	case 0:
	case 1:
		out = slices.Insert(out, 0, legendGroup{legend.Places, places[0]})
	default:
		out = slices.Insert(out, 0, legendGroup{legend.Places, "Orte"})
	}
	return out
}

func (s *Server) legendGroup(id string) (legendGroup, bool) {
	list := s.legendGroups()
	if i := slices.IndexFunc(list, func(g legendGroup) bool { return g.ID == id }); i >= 0 {
		return list[i], true
	}
	return legendGroup{}, false
}

func legendURL(page, group, value string) string {
	q := url.Values{"gruppe": {group}}
	if value != "" {
		q.Set("wert", value)
	}
	return "/-/legende" + page + "?" + q.Encode()
}

type legendData struct {
	Groups []legendCard
}

// legendCard ist eine Gruppe der Legende als Karte.
type legendCard struct {
	legendGroup
	Places    bool
	Regions   []legendSection // nur bei Orten
	Values    []legendValueView
	Conflicts []conflictView
	More      int // weitere Verwechslungen
}

type legendSection struct {
	Name, Swatch, Edit string
	Values             []legendValueView
}

type legendValueView struct {
	Name, Swatch, Also  string
	Mark                string // Sprungziel in der Legende
	Color, Pattern      string
	Uses, Region, Place string
	Count               int
	Who                 string // Mehrzahl der Seitenart
	Pages, Edit         string
}

type conflictView struct {
	A, B legendValueView
	Same bool
}

// shared nennt die Seitenart, wenn es nur eine ist.
func (s *Server) shared(list []*catalog.Page) config.Kind {
	if len(list) > 0 && !slices.ContainsFunc(list, func(p *catalog.Page) bool { return p.Kind != list[0].Kind }) {
		return s.cfg().Kinds[list[0].Kind]
	}
	return config.Kind{Name: "Seite", Plural: "Seiten"}
}

func (s *Server) counted(list []*catalog.Page) string {
	kind := s.shared(list)
	if len(list) == 1 {
		return "1 " + kind.Name
	}
	return strconv.Itoa(len(list)) + " " + kind.Plural
}

func legendMark(group, key string) string { return "wert-" + group + "-" + key }

// legend zeigt alle Gruppen untereinander. Seiten und Formulare eines Werts
// lädt der Browser erst beim Aufklappen.
func (s *Server) legend(w http.ResponseWriter, r *http.Request) {
	admin := s.allowed(r, adminOnly)
	var d legendData
	for _, g := range s.legendGroups() {
		d.Groups = append(d.Groups, s.legendCard(g, admin))
	}
	v := s.newView(r, "Globale Legende")
	v.Data = d
	s.render(w, r, http.StatusOK, "legende.html", v)
}

func (s *Server) legendCard(g legendGroup, admin bool) legendCard {
	d := legendCard{legendGroup: g, Places: g.ID == legend.Places}
	at := map[string]int{}
	if d.Places {
		for _, reg := range s.wiki.Legend().Regions {
			sec := legendSection{Name: reg.Name, Swatch: swatch(legend.Style{Hue: reg.Hue})}
			if admin {
				sec.Edit = "/-/legende/region?name=" + url.QueryEscape(reg.Name)
			}
			at[pages.Key(reg.Name)] = len(d.Regions)
			d.Regions = append(d.Regions, sec)
		}
		at[""] = len(d.Regions)
		d.Regions = append(d.Regions, legendSection{})
	}
	values := map[string]legendValueView{}
	for _, v := range s.wiki.LegendValues(g.ID) {
		vv := legendValueView{
			Name: v.Name, Swatch: swatch(v.Style), Also: strings.Join(v.Aliases, ", "), Mark: legendMark(g.ID, v.Key),
			Color: v.Hex(), Pattern: legend.PatternNames[v.Pattern], Uses: strings.Join(v.Uses, ", "), Region: v.Region,
			Count: len(v.Pages), Who: s.shared(v.Pages).Plural, Pages: legendURL("/seiten", g.ID, v.Key),
		}
		if v.At != nil {
			vv.Place = number(v.At.Lat) + ", " + number(v.At.Lon)
		}
		if admin {
			vv.Edit = legendURL("/wert", g.ID, v.Key)
		}
		values[v.Key] = vv
		if d.Places {
			i := at[pages.Key(v.Region)]
			d.Regions[i].Values = append(d.Regions[i].Values, vv)
		} else {
			d.Values = append(d.Values, vv)
		}
	}
	// Regionen ohne Orte sieht nur, wer sie füllen kann.
	d.Regions = slices.DeleteFunc(d.Regions, func(sec legendSection) bool { return len(sec.Values) == 0 && (sec.Name == "" || !admin) })
	if admin {
		list, total := s.wiki.LegendConflicts(g.ID, conflictsShown)
		for _, c := range list {
			d.Conflicts = append(d.Conflicts, conflictView{values[c.A], values[c.B], c.Same})
		}
		d.More = total - len(list)
	}
	return d
}

func (s *Server) solveLegend(w http.ResponseWriter, r *http.Request) {
	id := r.PostFormValue("gruppe")
	if _, ok := s.legendGroup(id); !ok {
		s.notFound(w, r, "")
		return
	}
	if err := s.wiki.SolveLegend(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.redirect(w, r, "/-/legende", "geaendert")
}

func (s *Server) findLegendValue(id, key string) (legendGroup, wiki.LegendValue, bool) {
	g, ok := s.legendGroup(id)
	if !ok {
		return g, wiki.LegendValue{}, false
	}
	list := s.wiki.LegendValues(id)
	i := slices.IndexFunc(list, func(v wiki.LegendValue) bool { return v.Key == key })
	if i < 0 {
		return g, wiki.LegendValue{}, false
	}
	return g, list[i], true
}

// legendPages nennt alle Seiten mit einem Wert.
func (s *Server) legendPages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	g, value, ok := s.findLegendValue(q.Get("gruppe"), q.Get("wert"))
	if !ok {
		s.notFound(w, r, "")
		return
	}
	v := s.newView(r, value.Name)
	v.NoIndex = true
	page := pageNumber(r)
	from := min((page-1)*pageSize, len(value.Pages))
	var list []navItem
	for _, p := range value.Pages[from:min(from+pageSize, len(value.Pages))] {
		list = append(list, navItem{Title: p.Title, URL: s.pageURL(p.Path)})
	}
	v.paginateBy(len(value.Pages), page, pageSize)
	v.keepQuery(r)
	v.Data = map[string]any{"Swatch": swatch(value.Style), "Count": s.counted(value.Pages), "Back": "/-/legende#" + url.PathEscape(legendMark(g.ID, value.Key)), "List": list}
	s.render(w, r, http.StatusOK, "legendeseiten.html", v)
}

type styleChoice struct {
	Value, Swatch, Title string
	On                   bool
}

type legendForm struct {
	Group    legendGroup
	Back     string
	Action   string // Ziel der Formulare, sie stehen auch in der Legende selbst
	Name     string
	Swatch   string
	Places   bool
	Manual   bool
	Colors   [][]styleChoice // je Abstufung eine Reihe
	Patterns []styleChoice
	Clashes  []string
	Suggest  []styleChoice
	Region   string
	Regions  []legend.Region
	Zones    []styleChoice // Farben für eine neue Region
	Lat, Lon string
	Source   string
	Aliases  string
	Service  string // Rechnername des Suchdiensts, leer: aus
	Query    string
	Asked    bool
	Found    []geoView
}

// geoView ist ein Fund der geografischen Suche.
type geoView struct {
	Name, Lat, Lon string
	Regions        []regionChoice
}

type regionChoice struct {
	Name string
	New  bool
}

func number(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func parseNumber(text string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(text), ",", ".", 1), 64)
	return f, err == nil
}

// legendValue ändert Farbe, Muster und Ort eines Werts.
func (s *Server) legendValue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	g, value, ok := s.findLegendValue(q.Get("gruppe"), q.Get("wert"))
	if !ok {
		s.notFound(w, r, "")
		return
	}
	d := legendForm{
		Group: g, Back: "/-/legende#" + url.PathEscape(legendMark(g.ID, value.Key)), Action: r.URL.RequestURI(), Name: value.Name, Places: g.ID == legend.Places,
		Service: s.geo.Host(), Query: value.Name,
	}
	e := value.Entry
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		do, rest, _ := strings.Cut(r.PostFormValue("tun"), ":")
		var err error
		save := func() error { return s.wiki.SetLegendEntry(r.Context(), g.ID, value.Key, e) }
		switch do {
		case "speichern":
			// Jedes Formular speichert nur seinen Teil.
			has := r.PostForm.Has
			if has("vergabe") {
				e.Manual = r.PostFormValue("vergabe") == "fest"
			}
			if name := r.PostFormValue("name"); name != "" {
				e.Name = name
			}
			if color, ok := parseStyle(r.PostFormValue("farbe") + "-" + r.PostFormValue("muster")); ok {
				e.Style = color
			} else if has("vergabe") && e.Manual {
				err = wiki.UserError("Wähle eine Farbe und ein Muster aus.")
			}
			if d.Places && has("region") {
				e.Region = r.PostFormValue("region")
				if e.Region == newRegion {
					e.Region = strings.Join(strings.Fields(r.PostFormValue("neue-region")), " ")
					hue, bad := strconv.Atoi(r.PostFormValue("regionsfarbe"))
					if bad != nil {
						hue = s.wiki.Legend().RegionHues("", 1)[0]
					}
					err = s.wiki.SetRegion(r.Context(), e.Region, hue, true)
				}
			}
			if d.Places && has("auch") {
				e.Aliases = strings.Split(r.PostFormValue("auch"), "\n")
			}
			if d.Places && has("breite") {
				lat, okLat := parseNumber(r.PostFormValue("breite"))
				lon, okLon := parseNumber(r.PostFormValue("laenge"))
				switch {
				case okLat && okLon:
					if e.At == nil || e.At.Lat != lat || e.At.Lon != lon {
						e.At, e.Source = &legend.Point{Lat: lat, Lon: lon}, "von Hand eingetragen"
					}
				case strings.TrimSpace(r.PostFormValue("breite")+r.PostFormValue("laenge")) == "":
					e.At = nil
				default:
					err = wiki.UserError("Trage Breite und Länge als Zahlen ein, zum Beispiel 50,0875 und 14,4214.")
				}
			}
			if err == nil {
				err = save()
			}
		case "vorschlag":
			style, ok := parseStyle(rest)
			if !ok {
				err = wiki.UserError("Diesen Vorschlag gibt es nicht.")
				break
			}
			e.Style, e.Manual = style, true
			err = save()
		case "suchen":
			d.Query, d.Asked = r.PostFormValue("ort"), true
			var found []geo.Place
			if found, err = s.geo.Search(r.Context(), clip(d.Query, 200)); err != nil {
				slog.Warn("Ortssuche fehlgeschlagen", "dienst", s.geo.Host(), "fehler", err)
				err = wiki.UserError("Der geografische Suchdienst antwortet gerade nicht. Versuche es später noch einmal oder trage die Koordinaten von Hand ein.")
			}
			for _, p := range found {
				d.Found = append(d.Found, s.foundPlace(p))
			}
		case "ort":
			lat, ok1 := parseNumber(r.PostFormValue("breite"))
			lon, ok2 := parseNumber(r.PostFormValue("laenge"))
			if !d.Places || !ok1 || !ok2 {
				err = wiki.UserError("Dieser Ort hat keine gültigen Koordinaten.")
				break
			}
			e.At, e.Source = &legend.Point{Lat: lat, Lon: lon}, geo.Source
			if name := r.PostFormValue("region"); name != "" {
				if _, known := s.wiki.Legend().Region(name); !known {
					if err = s.wiki.SetRegion(r.Context(), name, s.wiki.Legend().RegionHues("", 1)[0], true); err != nil {
						break
					}
				}
				e.Region = strings.Join(strings.Fields(name), " ")
			}
			err = save()
		default:
			err = wiki.UserError("Diese Aktion gibt es nicht.")
		}
		if err == nil && !d.Asked {
			s.redirect(w, r, d.Back, "geaendert")
			return
		}
		if err != nil {
			trouble, status = problem(r, err)
		}
	}

	l := s.wiki.Legend()
	d.Swatch, d.Manual = swatch(e.Style), e.Manual
	for t := range legend.Tones {
		var row []styleChoice
		for h := 0; h < 360; h += legend.HueStep {
			row = append(row, styleChoice{strconv.Itoa(h) + "-" + strconv.Itoa(t), swatch(legend.Style{Hue: h, Tone: t}), "Farbton " + strconv.Itoa(h) + ", Abstufung " + strconv.Itoa(t+1), h == nearestHue(e.Hue) && t == e.Tone})
		}
		d.Colors = append(d.Colors, row)
	}
	for m, name := range legend.PatternNames {
		d.Patterns = append(d.Patterns, styleChoice{strconv.Itoa(m), swatch(legend.Style{Hue: e.Hue, Tone: e.Tone, Pattern: m}), name, m == e.Pattern})
	}
	used := map[string]bool{}
	for _, v := range s.wiki.LegendValues(g.ID) {
		used[v.Name] = true
	}
	d.Clashes = slices.DeleteFunc(l.Clashes(g.ID, value.Key, e), func(n string) bool { return !used[n] })
	for _, st := range l.Suggest(g.ID, value.Key, 6) {
		d.Suggest = append(d.Suggest, styleChoice{Value: strings.Join([]string{strconv.Itoa(st.Hue), strconv.Itoa(st.Tone), strconv.Itoa(st.Pattern)}, "-"), Swatch: swatch(st), Title: "Muster: " + legend.PatternNames[st.Pattern]})
	}
	d.Region, d.Regions, d.Source, d.Aliases = e.Region, l.Regions, e.Source, strings.Join(e.Aliases, "\n")
	if e.At != nil {
		d.Lat, d.Lon = number(e.At.Lat), number(e.At.Lon)
	}
	if d.Places {
		free := l.RegionHues("", 1)[0]
		for h := 0; h < 360; h += legend.HueStep {
			d.Zones = append(d.Zones, styleChoice{strconv.Itoa(h), swatch(legend.Style{Hue: h}), "Farbton " + strconv.Itoa(h), h == free})
		}
	}
	s.form(w, r, status, value.Name, trouble, "legendewert.html", d)
}

// nearestHue ordnet auch den Zwischentönen von Regionen ein Feld der Auswahl zu.
func nearestHue(h int) int {
	return (h + legend.HueStep/2) / legend.HueStep * legend.HueStep % 360
}

func parseStyle(text string) (legend.Style, bool) {
	parts := strings.Split(text, "-")
	if len(parts) != 3 {
		return legend.Style{}, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return legend.Style{}, false
		}
		n[i] = v
	}
	st := legend.Style{Hue: n[0], Tone: n[1], Pattern: n[2]}
	return st, st.Valid()
}

// foundPlace schlägt zu einem Fund Regionen vor: zuerst eine vorhandene, die
// passt oder in der Nähe liegt, danach neue nach Bundesland oder Staat.
func (s *Server) foundPlace(p geo.Place) geoView {
	l := s.wiki.Legend()
	out := geoView{Name: p.Name, Lat: number(p.Lat), Lon: number(p.Lon)}
	seen := map[string]bool{}
	add := func(name string) {
		if name == "" || seen[pages.Key(name)] {
			return
		}
		seen[pages.Key(name)] = true
		r, known := l.Region(name)
		if known {
			name = r.Name
		}
		out.Regions = append(out.Regions, regionChoice{name, !known})
	}
	for _, name := range p.Regions {
		add(name)
	}
	add(l.Near(legend.Point{Lat: p.Lat, Lon: p.Lon}, 150))
	slices.SortStableFunc(out.Regions, func(a, b regionChoice) int {
		n := func(c regionChoice) int {
			if c.New {
				return 1
			}
			return 0
		}
		return cmp.Compare(n(a), n(b))
	})
	return out
}

// placesIn zählt die Orte einer Region, die auf Seiten vorkommen.
func (s *Server) placesIn(region string) int {
	n := 0
	for _, v := range s.wiki.LegendValues(legend.Places) {
		if v.Region == region {
			n++
		}
	}
	return n
}

// legendRegion legt eine Region an, ändert ihre Grundfarbe oder löscht sie.
func (s *Server) legendRegion(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	l := s.wiki.Legend()
	reg, known := l.Region(name)
	if name != "" && !known {
		s.notFound(w, r, "")
		return
	}
	back := "/-/legende"
	trouble, status := "", http.StatusOK
	typed := reg.Name
	hue := reg.Hue
	if !known {
		hue = l.RegionHues("", 1)[0]
	}
	if r.Method == http.MethodPost {
		var err error
		if h, e := strconv.Atoi(r.PostFormValue("farbe")); e == nil {
			hue = h
		}
		notice := "geaendert"
		switch {
		case r.PostFormValue("tun") == "loeschen" && known:
			notice = "entfernt"
			err = s.wiki.RemoveRegion(r.Context(), reg.Name)
		case known:
			err = s.wiki.SetRegion(r.Context(), reg.Name, hue, false)
		default:
			notice = "angelegt"
			typed = r.PostFormValue("name")
			err = s.wiki.SetRegion(r.Context(), typed, hue, true)
		}
		if err == nil {
			s.redirect(w, r, back, notice)
			return
		}
		trouble, status = problem(r, err)
	}
	best := l.RegionHues(reg.Name, 6)
	var colors []styleChoice
	for h := 0; h < 360; h += legend.HueStep {
		c := styleChoice{Value: strconv.Itoa(h), Swatch: swatch(legend.Style{Hue: h}), Title: "Farbton " + strconv.Itoa(h), On: h == hue}
		for _, o := range l.Regions {
			if o.Hue == h && pages.Key(o.Name) != pages.Key(reg.Name) {
				c.Title += ", schon bei " + o.Name
			}
		}
		colors = append(colors, c)
	}
	var good []styleChoice
	for _, h := range best {
		good = append(good, colors[h/legend.HueStep])
	}
	title := "Neue Region"
	if known {
		title = reg.Name
	}
	s.form(w, r, status, title, trouble, "legenderegion.html", map[string]any{
		"Known": known, "Name": typed, "Back": back, "Action": r.URL.RequestURI(), "Count": s.placesIn(reg.Name), "Colors": colors, "Good": good,
	})
}
