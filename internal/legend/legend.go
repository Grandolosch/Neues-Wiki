// Package legend gibt jedem Eigenschaftswert eine dauerhafte Kombination aus
// Farbe und Muster und ordnet Orte zu Regionen.
package legend

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Places ist die gemeinsame Gruppe aller Kategorien mit Orten. Alle anderen
// Kategorien bilden je eine eigene Gruppe mit ihrer Vergleichsform als Namen.
const Places = ":orte"

const (
	Tones    = 4  // Abstufungen je Farbton, siehe farben.css
	Patterns = 6  // ohne, waagerecht, senkrecht, zwei Diagonalen, Punkte
	HueStep  = 15 // Schritt der wählbaren Farbtöne in Grad
	shade    = 5  // so weit weichen Orte vom Farbton ihrer Region ab
)

// PatternNames benennt die Muster in ihrer Reihenfolge.
var PatternNames = [Patterns]string{"ohne Muster", "waagerechte Streifen", "senkrechte Streifen", "diagonale Streifen 45°", "diagonale Streifen 135°", "Punkte"}

// Style ist eine Darstellung. Die eigentlichen Farben für helles und dunkles
// Design stehen im Stylesheet.
type Style struct {
	Hue     int `json:"h"` // 0 bis 359
	Tone    int `json:"t"`
	Pattern int `json:"m"`
}

// Valid meldet, ob das Stylesheet die Darstellung kennt.
func (s Style) Valid() bool {
	return validHue(s.Hue) && s.Tone >= 0 && s.Tone < Tones && s.Pattern >= 0 && s.Pattern < Patterns
}

func validHue(h int) bool { return h >= 0 && h < 360 && h%shade == 0 }

// Point ist ein Ort auf der Erde.
type Point struct {
	Lat float64 `json:"breite"`
	Lon float64 `json:"laenge"`
}

// Entry ist ein Wert in der Legende.
type Entry struct {
	Name string `json:"name"` // Schreibweise beim ersten Auftreten
	Style
	Manual  bool     `json:"fest,omitempty"` // von Hand gewählt
	Region  string   `json:"region,omitempty"`
	At      *Point   `json:"ort,omitempty"`
	Source  string   `json:"quelle,omitempty"` // Herkunft der Koordinaten
	Aliases []string `json:"auch,omitempty"`   // andere Schreibweisen
}

// Region fasst Orte zusammen. Ihre Orte haben verwandte Farben.
type Region struct {
	Name string `json:"name"`
	Hue  int    `json:"h"`
}

// Legend ist ein unveränderlicher Stand. Jede Änderung ergibt einen neuen.
type Legend struct {
	Groups  map[string]map[string]Entry `json:"gruppen"` // Gruppe -> Vergleichsform -> Wert
	Regions []Region                    `json:"regionen"`

	alias map[string]map[string]string
}

// Prepare macht einen gelesenen Stand benutzbar.
func (l *Legend) Prepare() *Legend {
	out := &Legend{Groups: l.Groups, Regions: l.Regions, alias: map[string]map[string]string{}}
	if out.Groups == nil {
		out.Groups = map[string]map[string]Entry{}
	}
	for g, values := range out.Groups {
		for key, e := range values {
			for _, a := range e.Aliases {
				if out.alias[g] == nil {
					out.alias[g] = map[string]string{}
				}
				out.alias[g][catalog.ValueKey(a)] = key
			}
		}
	}
	return out
}

// Resolve nennt zu einer Vergleichsform den gemeinten Wert. Das ist fast
// immer derselbe, außer bei einer anderen Schreibweise eines Ortes.
func (l *Legend) Resolve(group, key string) string {
	if to, ok := l.alias[group][key]; ok {
		return to
	}
	return key
}

// Find sucht einen Wert.
func (l *Legend) Find(group, key string) (Entry, bool) {
	e, ok := l.Groups[group][l.Resolve(group, key)]
	return e, ok
}

// Region sucht eine Region.
func (l *Legend) Region(name string) (Region, bool) {
	i := slices.IndexFunc(l.Regions, func(r Region) bool { return pages.Key(r.Name) == pages.Key(name) })
	if i < 0 {
		return Region{}, false
	}
	return l.Regions[i], true
}

func (l *Legend) copy(group string) *Legend {
	out := &Legend{Groups: maps.Clone(l.Groups), Regions: slices.Clone(l.Regions), alias: l.alias}
	if out.Groups == nil {
		out.Groups = map[string]map[string]Entry{}
	}
	if out.Groups[group] = maps.Clone(l.Groups[group]); out.Groups[group] == nil {
		out.Groups[group] = map[string]Entry{}
	}
	return out
}

// Add gibt neuen Werten eine Darstellung. Ist nichts neu, bleibt der Stand
// derselbe.
func (l *Legend) Add(group string, names []string) *Legend {
	out := l
	var used *usage
	for _, name := range names {
		key := catalog.ValueKey(name)
		if _, ok := out.Find(group, key); ok || key == "" {
			continue
		}
		if out == l {
			out = l.copy(group)
			used = out.usage(group, "")
		}
		e := Entry{Name: strings.Join(strings.Fields(name), " ")}
		e.Style = used.free(out.candidates(e))
		used.add(e.Style, 1)
		out.Groups[group][key] = e
	}
	return out
}

// Set ändert einen Wert. Ohne feste Wahl bekommt er wieder eine automatische
// Darstellung, die zu seiner Region passt.
func (l *Legend) Set(group, key string, e Entry) *Legend {
	out := l.copy(group)
	old := out.Groups[group][key]
	if !e.Manual {
		e.Style = old.Style
		if old.Manual || old.Region != e.Region {
			e.Style = out.usage(group, key).free(out.candidates(e))
		}
	}
	out.Groups[group][key] = e
	return out.Prepare()
}

// SetRegion legt eine Region an oder gibt ihr eine andere Grundfarbe. Die
// automatischen Farben ihrer Orte ziehen mit.
func (l *Legend) SetRegion(r Region) *Legend {
	out := l.copy(Places)
	i := slices.IndexFunc(out.Regions, func(o Region) bool { return pages.Key(o.Name) == pages.Key(r.Name) })
	if i < 0 {
		out.Regions = append(out.Regions, r)
		slices.SortFunc(out.Regions, func(a, b Region) int { return strings.Compare(pages.Fold(a.Name), pages.Fold(b.Name)) })
		return out
	}
	old := out.Regions[i]
	out.Regions[i].Hue = r.Hue
	if old.Hue != r.Hue {
		out.repaint(Places, func(e Entry) bool { return pages.Key(e.Region) == pages.Key(old.Name) })
	}
	return out
}

// RemoveRegion löscht eine Region. Ihre Orte bleiben ohne Region bestehen.
func (l *Legend) RemoveRegion(name string) *Legend {
	out := l.copy(Places)
	out.Regions = slices.DeleteFunc(out.Regions, func(r Region) bool { return pages.Key(r.Name) == pages.Key(name) })
	var moved []string
	for key, e := range out.Groups[Places] {
		if pages.Key(e.Region) == pages.Key(name) {
			e.Region = ""
			out.Groups[Places][key] = e
			moved = append(moved, key)
		}
	}
	out.repaint(Places, func(e Entry) bool { return slices.Contains(moved, catalog.ValueKey(e.Name)) })
	return out
}

// repaint vergibt automatische Darstellungen neu.
func (l *Legend) repaint(group string, which func(Entry) bool) {
	values := l.Groups[group]
	var keys []string
	for key, e := range values {
		if !e.Manual && which(e) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	used := l.usage(group, "")
	for _, key := range keys {
		used.add(values[key].Style, -1)
	}
	for _, key := range keys {
		e := values[key]
		e.Style = used.free(l.candidates(e))
		used.add(e.Style, 1)
		values[key] = e
	}
}

// candidates nennt alle Darstellungen in der Reihenfolge, in der sie vergeben
// werden: erst weit auseinanderliegende Farben, danach Muster.
func (l *Legend) candidates(e Entry) []Style {
	var out []Style
	if r, ok := l.Region(e.Region); ok && e.Region != "" {
		for _, off := range []int{0, shade, -shade} {
			for _, m := range []int{0, 3, 5, 1, 4, 2} {
				for _, t := range []int{0, 2, 1, 3} {
					out = append(out, Style{(r.Hue + off + 360) % 360, t, m})
				}
			}
		}
		return out
	}
	for _, m := range []int{0, 3, 5, 1, 4, 2} {
		for _, t := range []int{0, 2, 1, 3} {
			for i := range 12 {
				out = append(out, Style{(210 + i*150) % 360, t, m})
			}
		}
	}
	return out
}

// Similar meldet, ob zwei Darstellungen leicht zu verwechseln sind.
func Similar(a, b Style) bool {
	return a.Pattern == b.Pattern && a.Tone == b.Tone && hueDistance(a.Hue, b.Hue) <= shade
}

// tooClose berücksichtigt, dass Orte derselben Region verwandte Farben haben
// sollen: Dort stört erst dieselbe Darstellung.
func tooClose(a, b Entry) bool {
	if a.Region != "" && pages.Key(a.Region) == pages.Key(b.Region) {
		return a.Style == b.Style
	}
	return Similar(a.Style, b.Style)
}

func hueDistance(a, b int) int {
	d := (a - b + 360) % 360
	return min(d, 360-d)
}

type usage [Patterns][Tones][360 / shade]int

func (l *Legend) usage(group, except string) *usage {
	u := &usage{}
	for key, e := range l.Groups[group] {
		if key != except && e.Valid() {
			u.add(e.Style, 1)
		}
	}
	return u
}

func (u *usage) add(s Style, n int) { u[s.Pattern][s.Tone][s.Hue/shade] += n }

// free wählt die erste Darstellung, die noch niemand hat, und möglichst eine
// ohne ähnliche Nachbarn. Sind alle vergeben, kommt die seltenste noch einmal.
func (u *usage) free(from []Style) Style {
	best, least := from[0], math.MaxInt
	for _, s := range from {
		row, h, n := &u[s.Pattern][s.Tone], s.Hue/shade, len(u[0][0])
		cost := 100*row[h] + row[(h+1)%n] + row[(h+n-1)%n]
		if cost < least {
			best, least = s, cost
		}
		if cost == 0 {
			break
		}
	}
	return best
}

// Conflict sind zwei Werte, die man verwechseln kann.
type Conflict struct {
	A, B string // Vergleichsformen
	Same bool   // genau gleich
}

// Conflicts sucht gleiche und zu ähnliche Darstellungen unter den Werten in
// keys und nennt höchstens limit davon.
func (l *Legend) Conflicts(group string, keys []string, limit int) (list []Conflict, total int) {
	type place struct{ pattern, tone, hue int }
	at := map[place][]string{}
	for _, key := range keys {
		e, ok := l.Groups[group][key]
		if !ok || !e.Valid() {
			continue
		}
		h, n := e.Hue/shade, 360/shade
		for _, other := range []int{h, (h + 1) % n, (h + n - 1) % n} {
			for _, k := range at[place{e.Pattern, e.Tone, other}] {
				if o := l.Groups[group][k]; tooClose(e, o) {
					if total++; len(list) < limit {
						list = append(list, Conflict{k, key, o.Style == e.Style})
					}
				}
			}
		}
		p := place{e.Pattern, e.Tone, h}
		at[p] = append(at[p], key)
	}
	return list, total
}

// Clashes nennt Werte, die man mit dieser Darstellung verwechseln könnte.
func (l *Legend) Clashes(group, key string, e Entry) []string {
	var out []string
	for k, o := range l.Groups[group] {
		if k != key && tooClose(e, o) {
			out = append(out, o.Name)
		}
	}
	slices.Sort(out)
	return out
}

// Suggest schlägt freie Darstellungen für einen Wert vor.
func (l *Legend) Suggest(group, key string, n int) []Style {
	u := l.usage(group, key)
	from := l.candidates(l.Groups[group][key])
	var out []Style
	for range n {
		s := u.free(from)
		out = append(out, s)
		u.add(s, 1)
	}
	return out
}

// Solve löst Verwechslungen auf. Von Hand gewählte Darstellungen bleiben,
// solange nicht beide Seiten von Hand gewählt sind.
func (l *Legend) Solve(group string, keys []string) *Legend {
	out := l.copy(group)
	values := out.Groups[group]
	list, _ := out.Conflicts(group, keys, math.MaxInt)
	used := out.usage(group, "")
	for _, c := range list {
		if !tooClose(values[c.A], values[c.B]) {
			continue // durch einen früheren Schritt schon gelöst
		}
		key := c.B
		if values[c.B].Manual && !values[c.A].Manual {
			key = c.A
		}
		e := values[key]
		used.add(e.Style, -1)
		e.Style = used.free(out.candidates(e))
		used.add(e.Style, 1)
		values[key] = e
	}
	return out
}

// RegionHues schlägt Grundfarben vor, die von allen anderen Regionen möglichst
// weit entfernt sind, die beste zuerst.
func (l *Legend) RegionHues(except string, n int) []int {
	var taken []int
	for _, r := range l.Regions {
		if pages.Key(r.Name) != pages.Key(except) {
			taken = append(taken, r.Hue)
		}
	}
	var out []int
	for range n {
		best, far := 0, -1
		for h := 0; h < 360; h += HueStep {
			d := 360
			for _, t := range taken {
				d = min(d, hueDistance(h, t))
			}
			if d > far {
				best, far = h, d
			}
		}
		out = append(out, best)
		taken = append(taken, best)
	}
	return out
}

// Near nennt die Region des nächsten Ortes, wenn er höchstens km entfernt ist.
func (l *Legend) Near(p Point, km float64) string {
	name := ""
	for _, e := range sorted(l.Groups[Places]) {
		if e.At == nil || e.Region == "" {
			continue
		}
		if d := Distance(p, *e.At); d <= km {
			name, km = e.Region, d
		}
	}
	return name
}

func sorted(values map[string]Entry) []Entry {
	return slices.SortedFunc(maps.Values(values), func(a, b Entry) int { return cmp.Compare(a.Name, b.Name) })
}

// Distance ist die Entfernung in Kilometern.
func Distance(a, b Point) float64 {
	const rad = math.Pi / 180
	h := math.Pow(math.Sin((b.Lat-a.Lat)*rad/2), 2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Pow(math.Sin((b.Lon-a.Lon)*rad/2), 2)
	return 2 * 6371 * math.Asin(math.Sqrt(math.Min(1, h)))
}
