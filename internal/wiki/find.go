package wiki

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/properties"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
)

// Category ist eine Kategorie der Eigenschaften, die Admins festlegen.
type Category struct {
	Name   string
	Kinds  []string // Ordner der Seitenarten, bei denen das Formular sie anbietet
	Filter bool     // im Verzeichnis als Filter anbieten
	Color  bool     // im Netz als Farbmodus anbieten
	Places bool     // Werte sind Orte und lassen sich Regionen zuordnen
	// Later gilt für Filter, die erst erscheinen, wenn jemand sie unter „Mein
	// Konto“ einschaltet.
	Later bool
}

// For meldet, ob die Kategorie zu einer Seitenart gehört.
func (c Category) For(folder string) bool {
	return slices.ContainsFunc(c.Kinds, func(k string) bool { return pages.Key(k) == pages.Key(folder) })
}

const (
	categoriesSetting = "eigenschaften"
	maxCategories     = 100
	mainFilter        = "Beteiligung"
)

// Catalog ist der aktuelle Überblick über alle Seiten.
func (s *Service) Catalog() *catalog.Catalog { return s.catalog.Load() }

// Categories nennt die festgelegten Kategorien.
func (s *Service) Categories() []Category { return *s.categories.Load() }

// Category sucht eine festgelegte Kategorie.
func (s *Service) Category(name string) (Category, bool) {
	list := s.Categories()
	if i := findCategory(list, name); i >= 0 {
		return list[i], true
	}
	return Category{}, false
}

func findCategory(list []Category, name string) int {
	return slices.IndexFunc(list, func(c Category) bool { return pages.Key(c.Name) == pages.Key(name) })
}

// FiltersLater meldet, ob neue Filter zunächst ausgeblendet sein sollen. Das
// gilt, sobald es bei vorhandenen Kategorien so ist.
func (s *Service) FiltersLater() bool {
	return slices.ContainsFunc(s.Categories(), func(c Category) bool { return c.Later })
}

func (s *Service) kindNr(path string) (nr int, surname bool) {
	k, ok := s.cfg().KindOf(path)
	if !ok {
		return catalog.System, false
	}
	return slices.Index(s.cfg().Kinds, k), k.Surname()
}

// refreshCatalog zieht den Überblick nach, sobald die Datenbank stimmt.
func (s *Service) refreshCatalog(ctx context.Context, records []store.Record, removed []int64) error {
	old := s.catalog.Load()
	if old != nil {
		changed := make([]*catalog.Page, len(records))
		_ = parallel(len(records), func(i int) error {
			r := records[i]
			changed[i] = catalog.NewPage(s.kindNr, r.ID, r.Path, r.Source, r.Result.Headings, r.Result.Links)
			return nil
		})
		s.catalog.Store(old.With(changed, removed))
		s.netStale()
		if s.legend.Load() == nil {
			return nil // beim Start, loadLegend holt das nach
		}
		return s.growLegend(ctx, changed)
	}
	list, err := s.db.Contents(ctx)
	if err != nil {
		return err
	}
	all := make([]*catalog.Page, len(list))
	_ = parallel(len(list), func(i int) error {
		c := list[i]
		all[i] = catalog.NewPage(s.kindNr, c.ID, c.Path, c.Source, c.Headings, c.Links)
		return nil
	})
	s.catalog.Store(catalog.New(s.kindNr, all))
	s.netStale()
	return nil
}

// loadCategories liest die Kategorien. Beim ersten Mal übernimmt es alle,
// die in den Seiten schon vorkommen.
func (s *Service) loadCategories(ctx context.Context) error {
	var list []Category
	found, err := s.db.Setting(ctx, categoriesSetting, &list)
	if err != nil {
		return err
	}
	if !found {
		for _, u := range s.Catalog().UsedCategories() {
			if len(list) < maxCategories {
				list = append(list, s.adopt(u))
			}
		}
		// Kommt die Beteiligung vor, genügt sie für den Anfang als Filter.
		if findCategory(list, mainFilter) >= 0 {
			for i := range list {
				list[i].Later = pages.Key(list[i].Name) != pages.Key(mainFilter)
			}
		}
		if len(list) > 0 {
			if err := s.db.SetSetting(ctx, categoriesSetting, list); err != nil {
				return err
			}
		}
	}
	s.categories.Store(&list)
	return nil
}

func (s *Service) adopt(u catalog.Used) Category {
	c := Category{Name: u.Name, Filter: true, Color: true, Places: soundsLikePlaces(u.Name)}
	for _, k := range u.Kinds {
		c.Kinds = append(c.Kinds, s.cfg().Kinds[k].Folder)
	}
	return c
}

// UnknownCategories nennt Kategorien, die in Texten stehen, aber nicht
// festgelegt sind.
func (s *Service) UnknownCategories() []catalog.Used {
	return slices.DeleteFunc(slices.Clone(s.Catalog().UsedCategories()), func(u catalog.Used) bool {
		_, ok := s.Category(u.Name)
		return ok
	})
}

// AddCategory legt eine Kategorie an. Kommt sie schon in Texten vor, gilt sie
// auch für deren Seitenarten.
func (s *Service) AddCategory(ctx context.Context, c Category) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addCategory(ctx, c)
}

func (s *Service) addCategory(ctx context.Context, c Category) error {
	name, err := properties.CheckName(c.Name)
	if err != nil {
		return UserError(sentence(err))
	}
	c.Name = name
	list := s.Categories()
	if findCategory(list, name) >= 0 {
		return UserError("Die Kategorie „" + name + "“ gibt es schon.")
	}
	if len(list) >= maxCategories {
		return UserError("Mehr als 100 Kategorien sind nicht möglich.")
	}
	for _, u := range s.Catalog().UsedCategories() {
		if pages.Key(u.Name) != pages.Key(name) {
			continue
		}
		for _, folder := range s.adopt(u).Kinds {
			if !c.For(folder) {
				c.Kinds = append(c.Kinds, folder)
			}
		}
	}
	return s.storeCategories(ctx, append(slices.Clone(list), c))
}

// soundsLikePlaces erkennt übliche Namen von Ortsangaben. Das ist nur eine
// Vorgabe, Admins können sie ändern.
func soundsLikePlaces(name string) bool {
	key := pages.Fold(name)
	for _, end := range []string{"sort", "tort", "nort", "dort", "beort", "sorte", "schauplatz"} {
		if strings.HasSuffix(key, end) {
			return true
		}
	}
	return key == "ort" || key == "orte"
}

// UpdateCategories ändert die Angaben vorhandener Kategorien.
func (s *Service) UpdateCategories(ctx context.Context, change func(*Category)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.Clone(s.Categories())
	for i := range list {
		change(&list[i])
	}
	return s.storeCategories(ctx, list)
}

// RemoveCategory löscht die Festlegung. Angaben in den Seiten bleiben.
func (s *Service) RemoveCategory(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.Categories()
	i := findCategory(list, name)
	if i < 0 {
		return UserError("Diese Kategorie gibt es nicht mehr.")
	}
	return s.storeCategories(ctx, slices.Delete(slices.Clone(list), i, i+1))
}

func (s *Service) storeCategories(ctx context.Context, list []Category) error {
	if err := s.db.SetSetting(ctx, categoriesSetting, list); err != nil {
		return err
	}
	s.categories.Store(&list)
	return s.growLegend(ctx, s.Catalog().Pages())
}

// checkHead prüft die Angaben am Anfang eines Textes und nennt Kategorien,
// die mit dem Speichern neu entstehen. Das dürfen nur Admins.
func (s *Service) checkHead(by Author, id int64, text string) ([]string, error) {
	head, _ := properties.Split(text)
	list, err := properties.Read(head)
	if err != nil {
		return nil, UserError("Die Eigenschaften am Anfang der Seite stimmen nicht: " + err.Error() + ".")
	}
	var before []properties.Property
	if cur, ok := s.Versions.Page(id); ok {
		old, err := s.Text(cur.Hash)
		if err != nil {
			return nil, err
		}
		oldHead, _ := properties.Split(old)
		before, _ = properties.Read(oldHead)
	}
	var fresh []string
	for _, p := range list {
		if _, ok := s.Category(p.Name); ok ||
			slices.ContainsFunc(before, func(o properties.Property) bool { return pages.Key(o.Name) == pages.Key(p.Name) }) {
			continue
		}
		if !by.System {
			return nil, UserError("Die Kategorie „" + p.Name + "“ gibt es nicht. Neue Kategorien legen Admins an.")
		}
		fresh = append(fresh, p.Name)
	}
	return fresh, nil
}

func sentence(err error) string {
	r := []rune(err.Error())
	return strings.ToUpper(string(r[:1])) + string(r[1:]) + "."
}

// FindPages sucht Seiten für die Auswahl im Editor. Ohne Eingabe kommen die
// ersten Seiten in der Reihenfolge ihrer Namen.
func (s *Service) FindPages(query string, limit int) []string {
	c := s.Catalog()
	out := []string{} // in der Antwort eine leere Liste, nicht null
	if strings.TrimSpace(query) != "" {
		for _, p := range c.Suggest(query, limit) {
			out = append(out, p.Path)
		}
		return out
	}
	list := slices.DeleteFunc(slices.Clone(c.Pages()), func(p *catalog.Page) bool { return p.Kind == catalog.System })
	slices.SortFunc(list, func(a, b *catalog.Page) int {
		return cmp.Or(strings.Compare(pages.Fold(a.Title), pages.Fold(b.Title)), strings.Compare(a.Key, b.Key))
	})
	for _, p := range list[:min(limit, len(list))] {
		out = append(out, p.Path)
	}
	return out
}
