// Package config liest die Einstellungen des Wikis.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // das fertige Abbild enthält keine Zeitzonen

	"go.yaml.in/yaml/v3"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Kind ist eine Seitenart. Sie ergibt sich allein aus dem Ordner einer Seite.
type Kind struct {
	Name   string `yaml:"name"`
	Plural string `yaml:"mehrzahl"`
	Folder string `yaml:"ordner"`
	Sort   string `yaml:"sortierung"` // "titel" oder "nachname"

	NoComments bool `yaml:"ohne_kommentare"`
}

// Surname meldet, ob Seiten dieser Art nach dem Nachnamen geordnet sind.
func (k Kind) Surname() bool { return k.Sort == "nachname" }

// MenuItem ist ein eigener Eintrag in der Seitenleiste.
type MenuItem struct {
	Title  string `yaml:"titel"`
	Target string `yaml:"ziel"` // Seitenname oder Webadresse
}

// Config entspricht der Datei wiki.yaml im Datenordner.
type Config struct {
	Name           string     `yaml:"name"`
	Description    string     `yaml:"beschreibung"`
	StartPage      string     `yaml:"startseite"`
	ExternalNewTab bool       `yaml:"externe_links_neuer_tab"`
	Kinds          []Kind     `yaml:"seitenarten"`
	Menu           []MenuItem `yaml:"menue"`
	FooterPages    []string   `yaml:"fusszeile"`
	LocalName      string     `yaml:"lokaler_name"`
	TimeZone       string     `yaml:"zeitzone"`
	MessageMode    string     `yaml:"aenderungsnachricht"`
	DefaultMessage string     `yaml:"standardnachricht"`
	LabelFirst     bool       `yaml:"links_text_zuerst"`   // [[Text|Seite]] statt [[Seite|Text]]
	MaxUploadMB    int64      `yaml:"groesster_anhang_mb"` // je Datei
	PlaceSearch    string     `yaml:"ortssuche"`           // Adresse des geografischen Suchdiensts, leer: aus
}

// Location ist die Zeitzone für alle angezeigten Zeiten.
func (c *Config) Location() *time.Location {
	loc, err := time.LoadLocation(c.TimeZone)
	if err != nil {
		return time.UTC // check hat den Namen schon geprüft
	}
	return loc
}

// Default gilt, solange in wiki.yaml nichts anderes steht.
func Default() Config {
	return Config{
		Name:           "Neues Wiki",
		StartPage:      pages.SystemFolder + "/Startseite",
		ExternalNewTab: true,
		LocalName:      "Lokal",
		TimeZone:       "Europe/Berlin",
		MessageMode:    "freiwillig",
		DefaultMessage: "{aktion}",
		MaxUploadMB:    100,
		PlaceSearch:    "https://nominatim.openstreetmap.org",
		Kinds:          []Kind{{Name: "Seite", Plural: "Seiten"}},
	}
}

// Load liest die Datei. Fehlt sie, gelten die Voreinstellungen.
func Load(file string) (Config, error) {
	c := Default()
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // Tippfehler melden statt stillschweigend übergehen
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", file, err)
	}
	return c, c.check()
}

func (c *Config) check() error {
	c.StartPage = pages.Clean(c.StartPage)
	if c.Name == "" || c.StartPage == "" {
		return errors.New("wiki.yaml: name und startseite dürfen nicht leer sein")
	}
	if _, err := time.LoadLocation(c.TimeZone); err != nil {
		return fmt.Errorf("wiki.yaml: die Zeitzone %q ist unbekannt", c.TimeZone)
	}
	switch c.MessageMode {
	case "pflicht", "freiwillig", "aus":
	default:
		return fmt.Errorf("wiki.yaml: aenderungsnachricht muss pflicht, freiwillig oder aus sein, nicht %q", c.MessageMode)
	}
	if c.LocalName == "" || c.DefaultMessage == "" {
		return errors.New("wiki.yaml: lokaler_name und standardnachricht dürfen nicht leer sein")
	}
	if c.MaxUploadMB < 1 || c.MaxUploadMB > 10_000 {
		return errors.New("wiki.yaml: groesster_anhang_mb muss zwischen 1 und 10000 liegen")
	}
	if u, err := url.Parse(c.PlaceSearch); err != nil || c.PlaceSearch != "" && (u.Host == "" || u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("wiki.yaml: ortssuche muss eine Webadresse oder leer sein, nicht %q", c.PlaceSearch)
	}
	seen := map[string]bool{}
	for i := range c.Kinds {
		k := &c.Kinds[i]
		k.Folder = pages.Clean(k.Folder)
		if k.Name == "" {
			return errors.New("wiki.yaml: jede Seitenart braucht einen Namen")
		}
		if k.Plural == "" {
			k.Plural = k.Name
		}
		switch k.Sort {
		case "":
			k.Sort = "titel"
		case "titel", "nachname":
		default:
			return fmt.Errorf("wiki.yaml: sortierung muss titel oder nachname sein, nicht %q", k.Sort)
		}
		if pages.IsSystem(k.Folder) {
			return fmt.Errorf("wiki.yaml: der Ordner %q ist für Systemseiten reserviert", k.Folder)
		}
		if seen[pages.Key(k.Folder)] {
			return fmt.Errorf("wiki.yaml: der Ordner %q gehört zu zwei Seitenarten", k.Folder)
		}
		seen[pages.Key(k.Folder)] = true
	}
	if !seen[""] {
		return errors.New("wiki.yaml: eine Seitenart muss auf der obersten Ebene liegen (ordner: \"\")")
	}
	return nil
}

// KindOf bestimmt die Seitenart. Der längste passende Ordner gewinnt.
// Systemseiten haben keine Seitenart, dann ist ok falsch.
func (c *Config) KindOf(path string) (kind Kind, ok bool) {
	if pages.IsSystem(path) {
		return Kind{}, false
	}
	key, best := pages.Key(path), -1
	for _, k := range c.Kinds {
		f := pages.Key(k.Folder)
		if (f == "" || strings.HasPrefix(key, f+"/")) && len(f) > best {
			kind, ok, best = k, true, len(f)
		}
	}
	return kind, ok
}
