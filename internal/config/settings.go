package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/text/language"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Settings sind die Einstellungen, die Admins im Wiki ändern.
type Settings struct {
	Name           string `yaml:"name"`
	Description    string `yaml:"beschreibung"`
	Language       string `yaml:"sprache"` // Sprache der Texte, zum Beispiel de
	StartPage      string `yaml:"startseite"`
	StartView      string `yaml:"-"` // eine Ansicht statt einer Seite, siehe StartViews
	ExternalNewTab bool   `yaml:"externe_links_neuer_tab"`
	SearchEngines  bool   `yaml:"suchmaschinen"` // dürfen das Wiki aufnehmen
	HideLogo       bool   `yaml:"-"`
	HideHelp       bool   `yaml:"-"`
	Logo, Icon     string `yaml:"-"` // Prüfsumme des hochgeladenen Bilds, leer: keines

	MessageMode    string `yaml:"aenderungsnachricht"`
	DefaultMessage string `yaml:"standardnachricht"`
	LabelFirst     bool   `yaml:"links_text_zuerst"` // [[Text|Seite]] statt [[Seite|Text]]
	Capitalize     bool   `yaml:"-"`                 // neue Seitennamen beginnen groß
	Underscores    bool   `yaml:"-"`                 // Unterstriche in Namen gelten als Leerzeichen

	HiddenLinks []string   `yaml:"-"` // ausgeblendete Schnellzugriffe, siehe QuickLinks
	Menu        []MenuItem `yaml:"menue"`
	Tree        Tree       `yaml:"-"`
}

// MenuItem ist ein eigener Eintrag in der Seitenleiste.
type MenuItem struct {
	Title  string `yaml:"titel"`
	Target string `yaml:"ziel"` // Seitenname oder Webadresse
	Symbol string `yaml:"symbol"`
	Line   bool   `yaml:"trennlinie"` // nur eine Linie
}

// Tree beschreibt den Seitenbaum in der Seitenleiste.
type Tree struct {
	Show  string // TreeOff, TreeFolders oder TreeAll
	Here  bool   // nur den Ordner der gezeigten Seite statt des ganzen Wikis
	Sort  string // "ordner" zuerst, "seiten" zuerst oder "gemischt"
	Depth int    // so viele Ebenen
}

// Was der Seitenbaum zeigt.
const (
	TreeOff     = "aus"
	TreeFolders = "ordner"
	TreeAll     = "alles"
)

// Choice ist eine Auswahl mit ihrer Beschriftung.
type Choice struct{ Key, Label string }

// StartViews sind Ansichten, die statt einer Seite als Startseite dienen.
var StartViews = []Choice{{"verzeichnis", "Verzeichnis"}, {"netz", "Globales Netz"}, {"legende", "Legende"}, {"aenderungen", "Letzte Änderungen"}}

// QuickLinks sind die Schnellzugriffe der Seitenleiste.
var QuickLinks = []Choice{
	{"start", "Startseite"}, {"verzeichnis", "Verzeichnis"}, {"netz", "Globales Netz"},
	{"legende", "Legende"}, {"aenderungen", "Letzte Änderungen"}, {"neu", "Seite erstellen"},
}

func has(list []Choice, key string) bool {
	return slices.ContainsFunc(list, func(c Choice) bool { return c.Key == key })
}

// Hidden meldet, ob ein Schnellzugriff ausgeblendet ist.
func (s Settings) Hidden(link string) bool { return slices.Contains(s.HiddenLinks, link) }

// IsAddress meldet, ob ein Ziel eine Webadresse und kein Seitenname ist.
func IsAddress(target string) bool {
	u, err := url.Parse(target)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func oneLine(s string) string { return strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ") }

// Check bereinigt und prüft die Einstellungen.
func (s *Settings) Check() error {
	s.Name, s.Description, s.DefaultMessage = oneLine(s.Name), oneLine(s.Description), oneLine(s.DefaultMessage)
	s.StartPage = pages.Clean(s.StartPage)
	switch {
	case s.Name == "" || s.StartPage == "":
		return errors.New("Name und Startseite dürfen nicht leer sein")
	case len([]rune(s.Name)) > 80:
		return errors.New("der Name darf höchstens 80 Zeichen lang sein")
	case len([]rune(s.Description)) > 300:
		return errors.New("die Beschreibung darf höchstens 300 Zeichen lang sein")
	case s.DefaultMessage == "" || len([]rune(s.DefaultMessage)) > 300:
		return errors.New("die Standardnachricht muss zwischen 1 und 300 Zeichen lang sein")
	case s.StartView != "" && !has(StartViews, s.StartView):
		return fmt.Errorf("die Startansicht %q gibt es nicht", s.StartView)
	case s.MessageMode != "pflicht" && s.MessageMode != "freiwillig" && s.MessageMode != "aus":
		return fmt.Errorf("die Änderungsnachricht muss pflicht, freiwillig oder aus sein, nicht %q", s.MessageMode)
	case s.Tree.Show != TreeOff && s.Tree.Show != TreeFolders && s.Tree.Show != TreeAll,
		s.Tree.Sort != "ordner" && s.Tree.Sort != "seiten" && s.Tree.Sort != "gemischt",
		s.Tree.Depth < 1 || s.Tree.Depth > 6:
		return errors.New("die Angaben zum Seitenbaum sind unvollständig")
	case len(s.Menu) > 100:
		return errors.New("das Menü darf höchstens 100 Einträge haben")
	}
	if _, err := language.Parse(s.Language); err != nil {
		return fmt.Errorf("die Sprache %q ist kein Kürzel wie de oder en", s.Language)
	}
	s.HiddenLinks = slices.DeleteFunc(s.HiddenLinks, func(l string) bool { return !has(QuickLinks, l) })
	for i := range s.Menu {
		m := &s.Menu[i]
		if m.Line {
			*m = MenuItem{Line: true}
			continue
		}
		m.Title, m.Target = oneLine(m.Title), strings.TrimSpace(m.Target)
		if !IsAddress(m.Target) {
			m.Target = pages.Clean(m.Target)
		}
		if m.Target == "" {
			return fmt.Errorf("beim Menüeintrag %q fehlt das Ziel", m.Title)
		}
		if m.Title == "" {
			m.Title = pages.Base(m.Target)
		}
		if len([]rune(m.Title)) > 100 || len(m.Target) > 2000 {
			return fmt.Errorf("der Menüeintrag %q ist zu lang", m.Title)
		}
	}
	return nil
}

// Changed nennt nur die Angaben, die von base abweichen. So wirken
// Änderungen in wiki.yaml weiter, solange niemand sie im Wiki überstimmt.
func (s Settings) Changed(base Settings) (map[string]json.RawMessage, error) {
	mine, err := fields(s)
	if err != nil {
		return nil, err
	}
	theirs, err := fields(base)
	if err != nil {
		return nil, err
	}
	for k, v := range mine {
		if bytes.Equal(v, theirs[k]) {
			delete(mine, k)
		}
	}
	return mine, nil
}

func fields(s Settings) (out map[string]json.RawMessage, err error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return out, json.Unmarshal(raw, &out)
}

// With legt die gespeicherten Abweichungen über die Einstellungen.
func (s Settings) With(changed map[string]json.RawMessage) (Settings, error) {
	// Listen leeren, sonst mischt das Einlesen alte und neue Einträge.
	if _, ok := changed["Menu"]; ok {
		s.Menu = nil
	}
	if _, ok := changed["HiddenLinks"]; ok {
		s.HiddenLinks = nil
	}
	raw, err := json.Marshal(changed)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, err
	}
	return s, s.Check()
}
