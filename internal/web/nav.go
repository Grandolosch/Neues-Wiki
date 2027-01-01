package web

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

type navItem struct {
	Title, URL string
	Current    bool
	Count      int    // ungelesen oder offen
	Symbol     string // Zeichnung aus symbols
	Line       bool   // nur eine Trennlinie
	Hint       string // Erklärung in der Übersicht der Einstellungen
}

// navFolder ist einer der drei Bereiche der Einstellungen.
type navFolder struct {
	Title string
	Open  bool
	Items []navItem
}

// Count zählt, was in diesem Bereich wartet.
func (f navFolder) Count() (n int) {
	for _, i := range f.Items {
		n += i.Count
	}
	return n
}

// symbols sind die Zeichen für eigene Menüeinträge.
var symbols = []struct{ Key, Label, Path string }{
	{"seite", "Seite", "M5 3h7l3 3v11H5zM12 3v3h3"},
	{"ordner", "Ordner", "M3 5h5l2 2h7v9H3z"},
	{"buch", "Buch", "M4 4h5q1 0 1 1v11q0-1-1-1H4zM16 4h-5q-1 0-1 1v11q0-1 1-1h5z"},
	{"haus", "Haus", "M3 10l7-6 7 6M5 8.5V16h10V8.5"},
	{"person", "Person", "M10 10a3 3 0 1 0 0-6 3 3 0 0 0 0 6M4 16.5c.7-3 3-4.5 6-4.5s5.3 1.5 6 4.5"},
	{"gruppe", "Gruppe", "M7.5 9.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5M2.5 15.5c.5-2.6 2.4-4 5-4s4.5 1.4 5 4M13 9.5a2.2 2.2 0 1 0-.8-4.3M14 11.7c1.9.3 3.1 1.6 3.5 3.8"},
	{"ort", "Ort", "M10 17s5-5 5-9a5 5 0 0 0-10 0c0 4 5 9 5 9M10 9.5a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3"},
	{"kalender", "Kalender", "M4 5h12v11H4zM4 8.5h12M7 3v3M13 3v3"},
	{"stern", "Stern", "M10 3l2.2 4.6 5 .7-3.6 3.5.9 5L10 14.4 5.5 16.8l.9-5L2.8 8.3l5-.7z"},
	{"info", "Hinweis", "M10 17a7 7 0 1 0 0-14 7 7 0 0 0 0 14M10 9v4.5M10 6.5v.1"},
	{"brief", "Brief", "M3 5h14v10H3zM3 6l7 5 7-5"},
	{"link", "Link", "M8.5 11.5a3.2 3.2 0 0 0 4.6 0l2.6-2.6a3.2 3.2 0 0 0-4.6-4.6L10 5.4M11.5 8.5a3.2 3.2 0 0 0-4.6 0l-2.6 2.6a3.2 3.2 0 0 0 4.6 4.6l1.1-1.1"},
	{"palette", "Farben", "M10 3a7 7 0 1 0 0 14c1.6 0 2-1 1.5-2-.6-1.3.3-2.3 1.6-2.3H15c1.3 0 2-1 2-2.3C17 6 14 3 10 3M6.5 10h.01M8 6.8h.01M12 6.5h.01"},
	{"netz", "Netz", "M3 4h4v4H3zM13 4h4v4h-4zM9 13h4v4H9zM7 6h6M6 8l4 5"},
	{"uhr", "Uhr", "M10 17a7 7 0 1 0 0-14 7 7 0 0 0 0 14M10 6v4l2.5 2"},
	{"plus", "Plus", "M10 4v12M4 10h12"},
}

// kindSymbol ist das Zeichen der i-ten Seitenart im Menü.
func kindSymbol(i int) string {
	keys := []string{"gruppe", "buch", "ordner", "seite"}
	return symbolPath(keys[min(i, len(keys)-1)])
}

func symbolPath(key string) string {
	for _, s := range symbols {
		if s.Key == key {
			return s.Path
		}
	}
	return ""
}

// startView ist die Adresse der Ansicht, die als Startseite dient.
func (s *Server) startView() string {
	switch s.cfg().StartView {
	case "verzeichnis":
		return "/-/alle/1"
	case "netz":
		return "/-/netz"
	case "legende":
		return "/-/legende"
	case "aenderungen":
		return "/-/aenderungen"
	}
	return ""
}

// navigate füllt alles, womit man sich im Wiki bewegt.
func (s *Server) navigate(r *http.Request, v *view) {
	cfg, here := v.Config, r.URL.EscapedPath()
	add := func(list *[]navItem, title, target string) {
		*list = append(*list, navItem{Title: title, URL: target, Current: target == here})
	}
	for _, p := range cfg.FooterPages {
		add(&v.Footer, pages.Base(pages.Clean(p)), pages.URL(pages.Clean(p)))
	}
	if r.Method == http.MethodGet && !strings.HasPrefix(here, "/-/anmelden") && !strings.HasPrefix(here, "/-/passwort") && !strings.HasPrefix(here, "/-/bestaetigen") {
		v.Login = here
	}
	if v.Who.ID != 0 {
		count := func(title, target string, n int) {
			add(&v.MyNav, title, target)
			v.MyNav[len(v.MyNav)-1].Count = n
		}
		count("Mein Konto", "/-/konto", 0)
		if v.Who.CanComment {
			count("Meine Kommentare", "/-/meine-kommentare", v.Who.Replies)
			count("Mein Änderungsverlauf", "/-/meine-aenderungen", v.Who.OnPages)
		}
		if v.Who.CanWrite {
			count("Meine Entwürfe", "/-/entwuerfe", 0)
		}
		if v.Who.CanRead {
			count("Obsidian", "/-/obsidian", 0)
		}
		if !v.Who.Admin {
			count("Support-Tickets", "/-/tickets", v.Who.Tickets)
		}
		v.Folders = s.settingFolders(v, here)
	}
	quick := func(key, symbol, title, target string) {
		if cfg.Hidden(key) {
			add(&v.Extra, title, target)
		} else {
			add(&v.Nav, title, target)
			v.Nav[len(v.Nav)-1].Symbol = symbol
		}
	}
	quick("start", symbolPath("haus"), "Startseite", "/")
	if !v.Who.CanRead {
		return
	}
	for i, k := range cfg.Kinds {
		quick("verzeichnis", kindSymbol(i), k.Plural, "/-/alle/"+strconv.Itoa(i+1))
	}
	quick("legende", symbolPath("palette"), "Globale Legende", "/-/legende")
	quick("netz", symbolPath("netz"), "Globales Netz", "/-/netz")
	quick("aenderungen", symbolPath("uhr"), "Letzte Änderungen", "/-/aenderungen")
	if v.Who.CanWrite {
		quick("neu", symbolPath("plus"), "Seite erstellen", "/-/neu")
	}
	for _, m := range cfg.Menu {
		if m.Line {
			v.Menu = append(v.Menu, navItem{Line: true})
			continue
		}
		target := m.Target
		if !config.IsAddress(target) {
			target = s.pageURL(pages.Clean(target))
		}
		add(&v.Menu, m.Title, target)
		v.Menu[len(v.Menu)-1].Symbol = symbolPath(m.Symbol)
	}
	v.Tree = s.tree("")
}

func (s *Server) settingFolders(v *view, here string) []navFolder {
	out := []navFolder{{Title: "Persönlicher Bereich", Items: v.MyNav}}
	if v.Who.Admin {
		out = append(out, navFolder{Title: "Admin-Bereich", Items: []navItem{
			{Title: "Benutzer", URL: "/-/benutzer", Hint: "Konten und Gruppen"},
			{Title: "Rechteanfragen", URL: "/-/anfragen", Count: v.Who.Requests, Hint: "Bearbeitungsrechte erteilen oder ablehnen"},
			{Title: "Kommentare", URL: "/-/kommentare", Hint: "Neueste Kommentare und solche ohne Seite"},
			{Title: "Support-Tickets", URL: "/-/tickets", Count: v.Who.Tickets, Hint: "Vertrauliche Gespräche mit Benutzern"},
			{Title: "Eigenschaften", URL: "/-/eigenschaften", Hint: "Kategorien, Filter im Verzeichnis und Farben im Netz"},
			{Title: "Seitenleiste", URL: "/-/einstellungen/seitenleiste", Hint: "Schnellzugriffe, eigenes Menü und Seitenbaum"},
			{Title: "Inhalte und Bearbeitung", URL: "/-/einstellungen/bearbeitung", Hint: "Änderungsnachricht, Seitennamen und Links"},
			{Title: "Wartung", URL: "/-/wartung", Hint: "Leere Seiten, fehlerhafte Links, fehlende Seiten"},
			{Title: "Außerhalb geändert", URL: "/-/abweichungen", Count: v.Who.Deviations, Hint: "Dateien, die nicht im Wiki geändert wurden"},
			{Title: "Herunterladen", URL: "/-/herunterladen", Hint: "Alle Seiten als Textdateien"},
			{Title: "Statistik", URL: "/-/statistik", Hint: "Aufrufe, Besucher und Ladezeiten"},
		}}, navFolder{Title: "Server-Bereich", Items: []navItem{
			{Title: "Anwendung", URL: "/-/einstellungen/anwendung", Hint: "Name, Logo, Startseite und Suchmaschinen"},
			{Title: "Berechtigungen", URL: "/-/berechtigungen", Hint: "Wer darf lesen, schreiben, hochladen und sich registrieren"},
			{Title: "E-Mail", URL: "/-/mail", Hint: "Postausgang und Testmail"},
			{Title: "Sicherungen", URL: "/-/sicherungen", Hint: "Nächtliche Sicherung und Zurückspielen"},
			{Title: "Sicherheitsprüfung", URL: "/-/sicherheit", Hint: "Einstellungen auf Schwachstellen prüfen"},
		}})
	}
	for i := range out {
		f := &out[i]
		for j := range f.Items {
			it := &f.Items[j]
			it.Current = it.URL == here
			f.Open = f.Open || it.Current || strings.HasPrefix(here, it.URL+"/")
		}
	}
	return out
}

// treeItem ist ein Eintrag im Seitenbaum.
type treeItem struct {
	Title, URL string
	Current    bool
	Open       bool
	Items      []treeItem
	More       string // Adresse der ganzen Liste, wenn etwas fehlt
}

const (
	treeWidth = 40  // so viele Einträge je Ordner
	treeTotal = 400 // und so viele im Ganzen
)

// treeNode ist eine Seite, ein Ordner oder beides.
type treeNode struct {
	path  string
	title string
	sort  string
	page  bool
	below []*treeNode
}

// pageTree ist der Baum aller Seiten zu einem Stand des Überblicks.
type pageTree struct {
	of     *catalog.Catalog
	sort   string
	byPath map[string]*treeNode
}

func (s *Server) pageTree() *pageTree {
	c, order := s.wiki.Catalog(), s.cfg().Tree.Sort
	if t := s.trees.Load(); t != nil && t.of == c && t.sort == order {
		return t
	}
	t := &pageTree{of: c, sort: order, byPath: map[string]*treeNode{"": {}}}
	var node func(path string) *treeNode
	node = func(path string) *treeNode {
		key := pages.Key(path)
		if n := t.byPath[key]; n != nil {
			return n
		}
		n := &treeNode{path: path, title: pages.Base(path)}
		n.sort = pages.SortKey(n.title, false)
		t.byPath[key] = n
		up := node(pages.Folder(path))
		up.below = append(up.below, n)
		return n
	}
	for _, p := range c.Pages() {
		if p.Kind == catalog.System {
			continue
		}
		n := node(p.Path)
		n.path, n.page = p.Path, true
		n.sort = p.Sort
	}
	for _, n := range t.byPath {
		slices.SortStableFunc(n.below, func(a, b *treeNode) int {
			if x, y := len(a.below) > 0, len(b.below) > 0; x != y && order != "gemischt" {
				if x == (order == "ordner") {
					return -1
				}
				return 1
			}
			return strings.Compare(a.sort, b.sort)
		})
	}
	s.trees.Store(t)
	return t
}

// tree stellt den Seitenbaum für die Seite path zusammen.
func (s *Server) tree(path string) []treeItem {
	set := s.cfg().Tree
	if set.Show == config.TreeOff {
		return nil
	}
	t := s.pageTree()
	here, root := pages.Key(path), t.byPath[""]
	if set.Here && !pages.IsSystem(path) {
		if n := t.byPath[here]; n != nil && len(n.below) > 0 {
			root = n
		} else if n := t.byPath[pages.Folder(here)]; n != nil {
			root = n
		}
	}
	total := 0
	var build func(n *treeNode, depth int) ([]treeItem, string)
	build = func(n *treeNode, depth int) (list []treeItem, more string) {
		for _, b := range n.below {
			if set.Show == config.TreeFolders && len(b.below) == 0 {
				continue
			}
			if len(list) >= treeWidth || total >= treeTotal {
				if n.path == "" {
					return list, "/-/alle/1"
				}
				return list, pages.URL(n.path)
			}
			total++
			key := pages.Key(b.path)
			it := treeItem{Title: b.title, URL: s.pageURL(b.path), Current: key == here, Open: key == here || strings.HasPrefix(here, key+"/")}
			if depth > 1 {
				it.Items, it.More = build(b, depth-1)
			}
			list = append(list, it)
		}
		return list, ""
	}
	list, more := build(root, set.Depth)
	if more != "" {
		list = append(list, treeItem{Title: "Alle anzeigen", URL: more})
	}
	return list
}
