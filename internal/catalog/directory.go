package catalog

import (
	"slices"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Condition verlangt einen Wert in einer Kategorie. Ein leerer Wert steht
// für „unbelegt“. Beides sind Vergleichsformen.
type Condition struct {
	Category, Value string
	Region          string // statt eines Werts: irgendein Ort dieser Region
}

// Resolver nennt zu einem Wert die gemeinte Schreibweise und seine Region,
// alles in Vergleichsform.
type Resolver func(category, value string) (key, region string)

// Filter wählt Seiten für ein Verzeichnis aus.
type Filter struct {
	Kind       int
	Conditions []Condition
	Any        bool     // eine Bedingung genügt
	Letters    []string // leer: alle
	Missing    bool     // auch noch nicht angelegte Seiten
	Resolve    Resolver // darf fehlen
}

// Entry ist eine Zeile im Verzeichnis. Page fehlt bei nicht angelegten Seiten.
type Entry struct {
	Path, Title, Initial string
	Page                 *Page
}

// Listing ist ein gefiltertes Verzeichnis.
type Listing struct {
	Entries []Entry
	Letters map[string]int    // Einträge je Buchstabe, ohne Rücksicht auf gewählte Buchstaben
	Counts  map[Condition]int // Seiten, die eine weitere Bedingung träfe
}

// List stellt ein Verzeichnis zusammen. Für jede der Kategorien zählt es, zu
// wie vielen Seiten jeder Wert passt.
func (c *Catalog) List(f Filter, categories []string) Listing {
	out := Listing{Letters: map[string]int{}, Counts: map[Condition]int{}}
	keys := make([]string, len(categories))
	for i, name := range categories {
		keys[i] = pages.Key(name)
	}
	var have []Condition
	for _, p := range c.pages {
		if p.Kind != f.Kind {
			continue
		}
		have = p.conditions(have[:0], keys, f.Resolve)
		match := len(f.Conditions) == 0
		if !match {
			hits := 0
			for _, want := range f.Conditions {
				if slices.Contains(have, want) || !slices.Contains(keys, want.Category) && slices.Contains(p.conditions(nil, []string{want.Category}, f.Resolve), want) {
					hits++
				}
			}
			match = hits == len(f.Conditions) || f.Any && hits > 0
		}
		letter := len(f.Letters) == 0 || slices.Contains(f.Letters, p.Initial)
		if letter && (match || f.Any) {
			for _, h := range have {
				out.Counts[h]++
			}
		}
		if !match {
			continue
		}
		out.Letters[p.Initial]++
		if letter {
			out.Entries = append(out.Entries, Entry{p.Path, p.Title, p.Initial, p})
		}
	}
	if !f.Missing || len(f.Conditions) > 0 {
		return out
	}
	// Beide Listen sind schon geordnet und müssen nur verzahnt werden.
	existing := out.Entries
	out.Entries = nil
	for _, m := range c.Missing() {
		if m.Kind != f.Kind {
			continue
		}
		out.Letters[m.Initial]++
		if len(f.Letters) > 0 && !slices.Contains(f.Letters, m.Initial) {
			continue
		}
		for len(existing) > 0 && existing[0].Page.Sort <= m.Sort {
			out.Entries, existing = append(out.Entries, existing[0]), existing[1:]
		}
		out.Entries = append(out.Entries, Entry{Path: m.Path, Title: m.Title, Initial: m.Initial})
	}
	out.Entries = append(out.Entries, existing...)
	return out
}

func (p *Page) conditions(into []Condition, keys []string, resolve Resolver) []Condition {
	for _, k := range keys {
		values := p.Values(k)
		first := len(into)
		add := func(c Condition) { // zwei Orte einer Region zählen die Seite nur einmal
			if !slices.Contains(into[first:], c) {
				into = append(into, c)
			}
		}
		for _, v := range values {
			key, region := ValueKey(v), ""
			if resolve != nil {
				key, region = resolve(k, key)
			}
			add(Condition{Category: k, Value: key})
			if region != "" {
				add(Condition{Category: k, Region: region})
			}
		}
		if len(values) == 0 {
			into = append(into, Condition{Category: k})
		}
	}
	return into
}

// Values nennt die Werte einer Seite in einer Kategorie (Vergleichsform).
func (p *Page) Values(category string) []string {
	for _, prop := range p.Props {
		if pages.Key(prop.Name) == category {
			return prop.Values
		}
	}
	return nil
}
