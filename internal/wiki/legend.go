package wiki

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/legend"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

const (
	legendSetting = "legende"
	maxRegions    = 200
	maxAliases    = 30
)

// Legend ist der aktuelle Stand der Legende.
func (s *Service) Legend() *legend.Legend { return s.legend.Load() }

// LegendGroup nennt die Gruppe der Legende, zu der eine Kategorie gehört.
func (c Category) LegendGroup() string {
	if c.Places {
		return legend.Places
	}
	return pages.Key(c.Name)
}

func (s *Service) loadLegend(ctx context.Context) error {
	l := &legend.Legend{}
	found, err := s.db.Setting(ctx, legendSetting, l)
	if err != nil {
		return err
	}
	s.legend.Store(l.Prepare())
	if !found {
		// Kategorien aus der Zeit vor der Legende bekommen die Vorgaben.
		list := slices.Clone(s.Categories())
		for i := range list {
			list[i].Color, list[i].Places = list[i].Filter, soundsLikePlaces(list[i].Name)
		}
		if err := s.db.SetSetting(ctx, legendSetting, s.Legend()); err != nil {
			return err
		}
		if len(list) > 0 {
			return s.storeCategories(ctx, list)
		}
		return nil
	}
	return s.growLegend(ctx, s.Catalog().Pages())
}

// growLegend gibt neuen Werten aus diesen Seiten Farbe und Muster.
func (s *Service) growLegend(ctx context.Context, list []*catalog.Page) error {
	groups := map[string]string{}
	for _, c := range s.Categories() {
		groups[pages.Key(c.Name)] = c.LegendGroup()
	}
	fresh := map[string][]string{}
	for _, p := range list {
		if p.Kind == catalog.System {
			continue
		}
		for _, prop := range p.Props {
			if g, ok := groups[pages.Key(prop.Name)]; ok {
				fresh[g] = append(fresh[g], prop.Values...)
			}
		}
	}
	old := s.Legend()
	l := old
	for _, c := range s.Categories() { // feste Reihenfolge, damit gleiche Daten gleiche Farben ergeben
		g := c.LegendGroup()
		l = l.Add(g, fresh[g])
		delete(fresh, g)
	}
	if l == old {
		return nil
	}
	return s.storeLegend(ctx, l)
}

func (s *Service) storeLegend(ctx context.Context, l *legend.Legend) error {
	if err := s.db.SetSetting(ctx, legendSetting, l); err != nil {
		return err
	}
	s.legend.Store(l.Prepare())
	return nil
}

func (s *Service) changeLegend(ctx context.Context, change func(*legend.Legend) (*legend.Legend, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, err := change(s.Legend())
	if err != nil {
		return err
	}
	return s.storeLegend(ctx, l)
}

// SetLegendEntry ändert Farbe, Muster, Region, Koordinaten und andere
// Schreibweisen eines Werts.
func (s *Service) SetLegendEntry(ctx context.Context, group, key string, e legend.Entry) error {
	return s.changeLegend(ctx, func(l *legend.Legend) (*legend.Legend, error) {
		old, ok := l.Groups[group][key]
		if !ok {
			return nil, UserError("Diesen Wert gibt es nicht mehr.")
		}
		if e.Name = strings.Join(strings.Fields(e.Name), " "); catalog.ValueKey(e.Name) != catalog.ValueKey(old.Name) {
			return nil, UserError("Bei der Schreibweise lässt sich hier nur Groß- und Kleinschreibung ändern. Einen anderen Namen trägst du in den Seiten ein.")
		}
		if e.Manual && !e.Valid() {
			return nil, UserError("Wähle eine Farbe und ein Muster aus.")
		}
		if group != legend.Places {
			e.Region, e.At, e.Source, e.Aliases = "", nil, "", nil
		}
		if e.Region != "" {
			r, ok := l.Region(e.Region)
			if !ok {
				return nil, UserError("Diese Region gibt es nicht mehr.")
			}
			e.Region = r.Name
		}
		if p := e.At; p != nil && !(p.Lat >= -90 && p.Lat <= 90 && p.Lon >= -180 && p.Lon <= 180) {
			return nil, UserError("Die geografische Breite liegt zwischen -90 und 90, die Länge zwischen -180 und 180.")
		}
		if e.At == nil {
			e.Source = ""
		}
		var aliases []string
		seen := map[string]bool{key: true}
		for _, a := range e.Aliases {
			a = strings.Join(strings.Fields(a), " ")
			k := catalog.ValueKey(a)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			if to := l.Resolve(group, k); to != k && to != key {
				return nil, UserError("„" + a + "“ ist schon eine andere Schreibweise von „" + l.Groups[group][to].Name + "“.")
			}
			if o, ok := l.Groups[group][k]; ok && len(o.Aliases) > 0 {
				return nil, UserError("„" + a + "“ hat selbst andere Schreibweisen. Trage sie bei diesem Wert ein.")
			}
			aliases = append(aliases, a)
		}
		if len(aliases) > maxAliases {
			return nil, UserError("Mehr als 30 andere Schreibweisen sind nicht möglich.")
		}
		if len(aliases) > 0 && l.Resolve(group, key) != key {
			return nil, UserError("Dieser Wert ist selbst eine andere Schreibweise von „" + l.Groups[group][l.Resolve(group, key)].Name + "“.")
		}
		e.Aliases = aliases
		return l.Set(group, key, e), nil
	})
}

// SetRegion legt eine Region an (create) oder ändert ihre Grundfarbe.
func (s *Service) SetRegion(ctx context.Context, name string, hue int, create bool) error {
	return s.changeLegend(ctx, func(l *legend.Legend) (*legend.Legend, error) {
		name = strings.Join(strings.Fields(name), " ")
		if name == "" || utf8.RuneCountInString(name) > 80 {
			return nil, UserError("Der Name einer Region hat 1 bis 80 Zeichen.")
		}
		if hue < 0 || hue >= 360 || hue%legend.HueStep != 0 {
			return nil, UserError("Wähle eine Grundfarbe aus.")
		}
		if _, ok := l.Region(name); ok == create {
			if create {
				return nil, UserError("Die Region „" + name + "“ gibt es schon.")
			}
			return nil, UserError("Diese Region gibt es nicht mehr.")
		}
		if create && len(l.Regions) >= maxRegions {
			return nil, UserError("Mehr als 200 Regionen sind nicht möglich.")
		}
		return l.SetRegion(legend.Region{Name: name, Hue: hue}), nil
	})
}

// RemoveRegion löscht eine Region. Ihre Orte bleiben erhalten.
func (s *Service) RemoveRegion(ctx context.Context, name string) error {
	return s.changeLegend(ctx, func(l *legend.Legend) (*legend.Legend, error) {
		if _, ok := l.Region(name); !ok {
			return nil, UserError("Diese Region gibt es nicht mehr.")
		}
		return l.RemoveRegion(name), nil
	})
}

// SolveLegend vergibt gleiche und zu ähnliche Darstellungen einer Gruppe neu.
func (s *Service) SolveLegend(ctx context.Context, group string) error {
	return s.changeLegend(ctx, func(l *legend.Legend) (*legend.Legend, error) {
		return l.Solve(group, s.legendKeys(l, group)), nil
	})
}

// legendKeys nennt die Vergleichsformen aller Werte, die gerade vorkommen.
func (s *Service) legendKeys(l *legend.Legend, group string) []string {
	var out []string
	for _, v := range s.LegendValues(group) {
		out = append(out, v.Key)
	}
	return out
}

// LegendValue ist ein Wert der Legende, der in Seiten vorkommt.
type LegendValue struct {
	Key string
	legend.Entry
	Pages []*catalog.Page // in der Reihenfolge des Verzeichnisses
	Uses  []string        // Kategorien, in denen der Wert steht
}

// LegendValues nennt alle vorkommenden Werte einer Gruppe, nach Namen
// geordnet. Andere Schreibweisen eines Ortes zählen bei ihm mit.
func (s *Service) LegendValues(group string) []LegendValue {
	l := s.Legend()
	in := map[string]bool{}
	for _, c := range s.Categories() {
		if c.LegendGroup() == group {
			in[pages.Key(c.Name)] = true
		}
	}
	at := map[string]int{}
	var out []LegendValue
	for _, p := range s.Catalog().Pages() {
		if p.Kind == catalog.System {
			continue
		}
		for _, prop := range p.Props {
			if !in[pages.Key(prop.Name)] {
				continue
			}
			for _, value := range prop.Values {
				key := l.Resolve(group, catalog.ValueKey(value))
				i, ok := at[key]
				if !ok {
					e, known := l.Groups[group][key]
					if !known {
						continue
					}
					i = len(out)
					at[key] = i
					out = append(out, LegendValue{Key: key, Entry: e})
				}
				if !slices.Contains(out[i].Uses, prop.Name) {
					out[i].Uses = append(out[i].Uses, prop.Name)
				}
				if n := len(out[i].Pages); n == 0 || out[i].Pages[n-1] != p { // derselbe Ort kann in zwei Kategorien stehen
					out[i].Pages = append(out[i].Pages, p)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b LegendValue) int {
		return strings.Compare(pages.Fold(a.Name)+"\x00"+a.Key, pages.Fold(b.Name)+"\x00"+b.Key)
	})
	return out
}

// LegendConflicts sucht Werte, die man leicht verwechselt.
func (s *Service) LegendConflicts(group string, limit int) ([]legend.Conflict, int) {
	l := s.Legend()
	return l.Conflicts(group, s.legendKeys(l, group), limit)
}
