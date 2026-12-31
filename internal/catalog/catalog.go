// Package catalog hält einen Überblick über alle Seiten im Arbeitsspeicher:
// Namen, Texte, Eigenschaften und Links. Daraus entstehen Suche,
// Verzeichnisse und Verlinkungen, ohne die Datenbank zu fragen.
package catalog

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/properties"
)

// System ist die Art der Systemseiten.
const System = -1

// Kind bestimmt zu einem Pfad die Nummer der Seitenart und ob nach dem
// Nachnamen sortiert wird.
type Kind func(path string) (nr int, surname bool)

// Page ist eine Seite im Überblick. Sie wird nach dem Anlegen nicht mehr
// verändert.
type Page struct {
	ID       int64
	Path     string
	Title    string
	Key      string // Vergleichsform des Pfads
	Kind     int
	Sort     string // Schlüssel zum Einsortieren
	Initial  string
	Text     string
	Headings []markup.Heading
	Props    []properties.Property
	Links    []Link

	lower      string // Text in Kleinbuchstaben, gleich lang
	lowerTitle string
	fold       string // Name ohne Akzente
	words      []string
}

// Link ist ein Verweis auf eine andere Seite mit allen Stellen im Text.
type Link struct {
	Path   string // gemeinte Seite, auch wenn sie fehlt
	Key    string
	Places []markup.Place
}

// Catalog ist ein unveränderlicher Stand. Jede Änderung ergibt einen neuen.
type Catalog struct {
	kind  Kind
	pages []*Page // nach Sort geordnet
	byKey map[string]*Page
	byID  map[int64]*Page

	once sync.Once
	in   map[string][]Reference // Ziel -> verweisende Seiten
	gone []Missing              // verlinkt, aber nicht vorhanden

	valuesOnce sync.Once
	values     map[string]*category

	netOnce sync.Once
	net     *Net
}

// Reference ist eine Seite, die auf eine andere verweist.
type Reference struct {
	From   *Page
	Places []markup.Place
}

// Missing ist eine Seite, die es noch nicht gibt.
type Missing struct {
	Path, Title, Key, Sort, Initial string
	Kind                            int
}

// New legt einen Stand an.
func New(kind Kind, list []*Page) *Catalog {
	return (&Catalog{kind: kind}).With(list, nil)
}

// NewPage bereitet eine Seite auf.
func NewPage(kind Kind, id int64, path, text string, headings []markup.Heading, links []markup.Link) *Page {
	nr, surname := kind(path)
	p := &Page{ID: id, Path: path, Title: pages.Base(path), Key: pages.Key(path), Kind: nr, Text: text, Headings: headings}
	p.Sort = pages.SortKey(p.Title, surname)
	p.Initial = pages.Initial(p.Sort)
	p.lower, p.lowerTitle = lower(text), lower(p.Title)
	p.fold = pages.Fold(p.Title)
	p.words = splitWords(p.fold)
	head, _ := properties.Split(text)
	p.Props, _ = properties.Read(head) // fehlerhafte Angaben zählen nicht
	at := map[string]int{}
	for _, l := range links {
		if len(l.Places) == 0 {
			continue // hier geht es nur um einen Anhang der anderen Seite
		}
		key := pages.Key(l.Resolved)
		i, ok := at[key] // [[Brief]] und [[Quellen/Brief]] meinen dasselbe
		if !ok {
			i = len(p.Links)
			at[key] = i
			p.Links = append(p.Links, Link{Path: l.Resolved, Key: key})
		}
		p.Links[i].Places = append(p.Links[i].Places, l.Places...)
	}
	for i := range p.Links {
		slices.SortFunc(p.Links[i].Places, func(a, b markup.Place) int { return a.Nr - b.Nr })
	}
	return p
}

// lower wandelt in Kleinbuchstaben um, ohne eine Stelle zu verschieben.
func lower(s string) string {
	return strings.Map(func(r rune) rune {
		if l := unicode.ToLower(r); utf8.RuneLen(l) == utf8.RuneLen(r) {
			return l
		}
		return r
	}, s)
}

func splitWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func compare(a, b *Page) int {
	return cmp.Or(strings.Compare(a.Sort, b.Sort), strings.Compare(a.Key, b.Key))
}

// With ergibt einen neuen Stand mit geänderten und ohne entfernte Seiten.
func (c *Catalog) With(changed []*Page, removed []int64) *Catalog {
	out := &Catalog{kind: c.kind, byKey: make(map[string]*Page, len(c.pages)+len(changed)), byID: maps.Clone(c.byID)}
	if out.byID == nil {
		out.byID = make(map[int64]*Page, len(changed))
	}
	skip := make(map[int64]bool, len(changed)+len(removed))
	for _, id := range removed {
		skip[id] = true
		delete(out.byID, id)
	}
	for _, p := range changed {
		skip[p.ID] = true
		out.byID[p.ID] = p
	}
	fresh := slices.Clone(changed)
	slices.SortFunc(fresh, compare)
	out.pages = make([]*Page, 0, len(c.pages)+len(fresh))
	for _, p := range c.pages {
		if skip[p.ID] {
			continue
		}
		for len(fresh) > 0 && compare(fresh[0], p) < 0 {
			out.pages, fresh = append(out.pages, fresh[0]), fresh[1:]
		}
		out.pages = append(out.pages, p)
	}
	out.pages = append(out.pages, fresh...)
	for _, p := range out.pages {
		out.byKey[p.Key] = p
	}
	return out
}

// Pages liefert alle Seiten in der Reihenfolge des Verzeichnisses.
func (c *Catalog) Pages() []*Page { return c.pages }

// Find sucht eine Seite nach ihrem Pfad.
func (c *Catalog) Find(path string) *Page { return c.byKey[pages.Key(path)] }

// Page sucht eine Seite nach ihrer Nummer.
func (c *Catalog) Page(id int64) *Page { return c.byID[id] }

func (c *Catalog) connect() {
	c.once.Do(func() {
		c.in = map[string][]Reference{}
		names := map[string]string{}
		for _, p := range c.pages {
			for _, l := range p.Links {
				c.in[l.Key] = append(c.in[l.Key], Reference{p, l.Places})
				if c.byKey[l.Key] == nil && names[l.Key] == "" && p.Kind != System {
					names[l.Key] = l.Path
				}
			}
		}
		for key, path := range names {
			nr, surname := c.kind(path)
			m := Missing{Path: path, Title: pages.Base(path), Key: key, Kind: nr}
			m.Sort = pages.SortKey(m.Title, surname)
			m.Initial = pages.Initial(m.Sort)
			c.gone = append(c.gone, m)
		}
		slices.SortFunc(c.gone, func(a, b Missing) int {
			return cmp.Or(strings.Compare(a.Sort, b.Sort), strings.Compare(a.Key, b.Key))
		})
	})
}

// References nennt alle Seiten mit einem Link auf path.
func (c *Catalog) References(path string) []Reference {
	c.connect()
	return c.in[pages.Key(path)]
}

// Missing nennt alle Seiten, auf die verlinkt wird, die es aber nicht gibt.
// Beispiele in Systemseiten zählen nicht.
func (c *Catalog) Missing() []Missing {
	c.connect()
	return c.gone
}

// Neighbor ist eine Seite, die mit einer anderen verbunden ist.
type Neighbor struct {
	Path, Title string
	Kind        int
	Missing     bool
	Out, In     bool // Link dorthin, Link von dort
	sort        string
}

// Neighbors nennt die verbundenen Seiten ohne Systemseiten und ohne path selbst.
func (c *Catalog) Neighbors(path string) []Neighbor {
	c.connect()
	key := pages.Key(path)
	at := map[string]int{}
	var out []Neighbor
	if p := c.byKey[key]; p != nil {
		for _, l := range p.Links {
			if l.Key == key || pages.IsSystem(l.Path) {
				continue
			}
			n := Neighbor{Path: l.Path, Title: pages.Base(l.Path), Out: true}
			if to := c.byKey[l.Key]; to != nil {
				n.Kind, n.sort = to.Kind, to.Sort
			} else {
				var surname bool
				n.Kind, surname = c.kind(l.Path)
				n.Missing, n.sort = true, pages.SortKey(n.Title, surname)
			}
			at[l.Key] = len(out)
			out = append(out, n)
		}
	}
	for _, r := range c.in[key] {
		if r.From.Key == key || r.From.Kind == System {
			continue
		}
		if i, ok := at[r.From.Key]; ok {
			out[i].In = true
			continue
		}
		out = append(out, Neighbor{Path: r.From.Path, Title: r.From.Title, Kind: r.From.Kind, In: true, sort: r.From.Sort})
	}
	slices.SortFunc(out, func(a, b Neighbor) int {
		return cmp.Or(strings.Compare(a.sort, b.sort), strings.Compare(a.Path, b.Path))
	})
	return out
}

type category struct {
	name   string
	kinds  map[int]int // Seitenart -> Zahl der Seiten
	values map[string]*value
	sorted []Value
}

type value struct {
	spellings map[string]int
	count     int
}

// Value ist ein Wert mit seiner häufigsten Schreibweise.
type Value struct {
	Key, Name string
	Count     int
}

func (c *Catalog) collect() {
	c.valuesOnce.Do(func() {
		c.values = map[string]*category{}
		for _, p := range c.pages {
			if p.Kind == System {
				continue
			}
			for _, prop := range p.Props {
				key := pages.Key(prop.Name)
				cat := c.values[key]
				if cat == nil {
					cat = &category{name: prop.Name, kinds: map[int]int{}, values: map[string]*value{}}
					c.values[key] = cat
				}
				cat.kinds[p.Kind]++
				for _, v := range prop.Values {
					k := ValueKey(v)
					val := cat.values[k]
					if val == nil {
						val = &value{spellings: map[string]int{}}
						cat.values[k] = val
					}
					val.count++
					val.spellings[v]++
				}
			}
		}
		for _, cat := range c.values {
			for key, v := range cat.values {
				best := ""
				for s, n := range v.spellings {
					if best == "" || n > v.spellings[best] || n == v.spellings[best] && s < best {
						best = s
					}
				}
				cat.sorted = append(cat.sorted, Value{key, best, v.count})
			}
			slices.SortFunc(cat.sorted, func(a, b Value) int {
				return cmp.Or(strings.Compare(pages.Fold(a.Name), pages.Fold(b.Name)), strings.Compare(a.Key, b.Key))
			})
		}
	})
}

// ValueKey ist die Vergleichsform eines Werts. Groß- und Kleinschreibung
// und zusätzliche Leerzeichen zählen nicht.
func ValueKey(v string) string { return strings.ToLower(strings.Join(strings.Fields(v), " ")) }

// Values nennt alle Werte einer Kategorie, nach Namen geordnet.
func (c *Catalog) Values(name string) []Value {
	c.collect()
	if cat := c.values[pages.Key(name)]; cat != nil {
		return cat.sorted
	}
	return nil
}

// Used ist eine Kategorie, die in Texten vorkommt.
type Used struct {
	Name  string
	Kinds []int
	Pages int
}

// UsedCategories nennt alle Kategorien aus den Texten, die häufigsten zuerst.
func (c *Catalog) UsedCategories() []Used {
	c.collect()
	var out []Used
	for _, cat := range c.values {
		u := Used{Name: cat.name}
		for k, n := range cat.kinds {
			u.Kinds = append(u.Kinds, k)
			u.Pages += n
		}
		slices.Sort(u.Kinds)
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b Used) int { return cmp.Or(b.Pages-a.Pages, strings.Compare(a.Name, b.Name)) })
	return out
}
