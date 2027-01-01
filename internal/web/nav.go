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
	Symbol     string // Zeichen aus icons
	Line       bool   // nur eine Trennlinie
	Hint       string // Erklärung in der Übersicht der Einstellungen
}

// navFolder ist einer der drei Bereiche der Einstellungen.
type navFolder struct {
	Title string
	Icon  string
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

// symbols sind die Zeichen für eigene Menüeinträge, siehe icons.
var symbols = []struct{ Key, Label, Icon string }{
	{"seite", "Seite", "file-alt"}, {"ordner", "Ordner", "folder-open"}, {"buch", "Buch", "book-open"},
	{"haus", "Haus", "home"}, {"person", "Person", "user"}, {"gruppe", "Gruppe", "users"},
	{"ort", "Ort", "map-marker-alt"}, {"kalender", "Kalender", "calendar-alt"}, {"stern", "Stern", "star"},
	{"info", "Hinweis", "info-circle"}, {"brief", "Brief", "envelope"}, {"link", "Link", "link"},
	{"palette", "Farben", "palette"}, {"netz", "Netz", "project-diagram"}, {"uhr", "Uhr", "history"}, {"plus", "Plus", "plus"},
}

// kindSymbol ist das Zeichen der i-ten Seitenart im Menü.
func kindSymbol(i int) string {
	return []string{"users", "book-open", "folder-open", "file-alt"}[min(i, 3)]
}

func symbolIcon(key string) string {
	for _, s := range symbols {
		if s.Key == key {
			return s.Icon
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
	if here == "/-/tickets" && r.URL.Query().Has("archiv") {
		here += "?archiv"
	}
	add := func(list *[]navItem, title, target string) {
		*list = append(*list, navItem{Title: title, URL: target, Current: target == here})
	}
	for _, p := range cfg.FooterPages {
		add(&v.Footer, pages.Base(pages.Clean(p)), pages.URL(pages.Clean(p)))
	}
	if r.Method == http.MethodGet && !strings.HasPrefix(here, "/-/anmelden") && !strings.HasPrefix(here, "/-/passwort") && !strings.HasPrefix(here, "/-/bestaetigen") {
		v.Login = here
	}
	v.OnPage = !strings.HasPrefix(here, "/-/")
	if v.Who.ID != 0 {
		count := func(symbol, title, target string, n int) {
			add(&v.MyNav, title, target)
			last := &v.MyNav[len(v.MyNav)-1]
			last.Count, last.Symbol = n, symbol
		}
		count("address-card", "Account-Einstellungen", "/-/konto", 0)
		count("sliders-h", "Wiki-Einstellungen", "/-/wiki-einstellungen", 0)
		if v.Who.CanComment {
			count("comments", "Meine Kommentare", "/-/meine-kommentare", v.Who.Replies)
			count("history", "Mein Änderungsverlauf", "/-/meine-aenderungen", v.Who.OnPages)
		}
		if !v.Who.Admin {
			count("ticket-alt", "Support-Tickets", "/-/tickets", v.Who.Tickets)
		}
		if v.Who.CanWrite {
			count("pencil-alt", "Meine Entwürfe", "/-/entwuerfe", 0)
		}
		if v.Who.CanRead {
			count("sync-alt", "Obsidian", "/-/obsidian", 0)
		}
		if !cfg.HideHelp {
			count("question-circle", "Hilfe", "/-/hilfe", 0)
		}
		v.Folders = s.settingFolders(v, here)
	}
	quick := func(key, symbol, title, target string) {
		list := &v.Nav
		if cfg.Hidden(key) {
			list = &v.Extra
		}
		add(list, title, target)
		(*list)[len(*list)-1].Symbol = symbol
	}
	quick("start", "home", "Startseite", "/")
	if !v.Who.CanRead {
		return
	}
	// Die Hauptart steht vorn, die übrigen folgen nach dem Alphabet.
	order := make([]int, len(cfg.Kinds))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order[1:], func(a, b int) int {
		return strings.Compare(pages.SortKey(cfg.Kinds[a].Plural, false), pages.SortKey(cfg.Kinds[b].Plural, false))
	})
	for _, i := range order {
		k := cfg.Kinds[i]
		quick("verzeichnis", kindSymbol(i), k.Plural, "/-/alle/"+strconv.Itoa(i+1))
	}
	quick("legende", "palette", "Globale Legende", "/-/legende")
	quick("netz", "project-diagram", "Globales Netz", "/-/netz")
	quick("aenderungen", "history", "Änderungsverlauf", "/-/aenderungen")
	if v.Who.CanWrite {
		quick("neu", "far-file", "Seite erstellen", "/-/neu")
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
		v.Menu[len(v.Menu)-1].Symbol = symbolIcon(m.Symbol)
	}
	v.Tree = s.tree("")
}

// settingFolders ersetzt auf den Seiten der Einstellungen das Hauptmenü.
func (s *Server) settingFolders(v *view, here string) []navFolder {
	out := []navFolder{{Title: "Persönlicher Bereich", Icon: "user", Items: v.MyNav}}
	if v.Who.Admin {
		out = append(out, navFolder{Title: "Admin-Bereich", Icon: "user-shield", Items: []navItem{
			{Title: "Benutzerverwaltung", URL: "/-/benutzer", Symbol: "users", Hint: "Konten und Gruppen"},
			{Title: "Rechteanfragen", URL: "/-/anfragen", Symbol: "user-check", Count: v.Who.Requests, Hint: "Bearbeitungsrechte erteilen oder ablehnen"},
			{Title: "Berechtigungen und Registrierung", URL: "/-/berechtigungen", Symbol: "users-cog", Hint: "Wer darf lesen, schreiben, hochladen und sich registrieren"},
			{Title: "Seitenleisten-Einstellungen", URL: "/-/einstellungen/seitenleiste", Symbol: "columns", Hint: "Schnellzugriffe, eigenes Menü und Seitenbaum"},
			{Title: "Eigenschaften und Kartenmodi", URL: "/-/eigenschaften", Symbol: "tags", Hint: "Kategorien, Filter im Verzeichnis und Farben im Netz"},
			{Title: "Inhalte und Bearbeitung", URL: "/-/einstellungen/bearbeitung", Symbol: "drafting-compass", Hint: "Änderungsnachricht, Seitennamen und Links"},
			{Title: "Wiki herunterladen", URL: "/-/herunterladen", Symbol: "download", Hint: "Alle Seiten als Textdateien"},
			{Title: "Offene Tickets", URL: "/-/tickets", Symbol: "ticket-alt", Count: v.Who.Tickets, Hint: "Vertrauliche Gespräche mit Benutzern"},
			{Title: "Ticket-Archiv", URL: "/-/tickets?archiv", Symbol: "archive", Hint: "Erledigte Gespräche"},
			{Title: "Kommentarverwaltung", URL: "/-/kommentare", Symbol: "comments", Hint: "Neueste Kommentare und solche ohne Seite"},
			{Title: "Außerhalb geändert", URL: "/-/abweichungen", Symbol: "exclamation-triangle", Count: v.Who.Deviations, Hint: "Dateien, die nicht im Wiki geändert wurden"},
			{Title: "Statistik", URL: "/-/statistik", Symbol: "chart-bar", Hint: "Aufrufe, Besucher und Ladezeiten"},
		}}, navFolder{Title: "Server-Bereich", Icon: "server", Items: []navItem{
			{Title: "Anwendungseinstellungen", URL: "/-/einstellungen/anwendung", Symbol: "cogs", Hint: "Name, Logo, Startseite und Suchmaschinen"},
			{Title: "Wartung", URL: "/-/wartung", Symbol: "broom", Hint: "Leere Seiten, fehlerhafte Links, fehlende Seiten"},
			{Title: "E-Mail-Einstellungen", URL: "/-/mail", Symbol: "envelope", Hint: "Postausgang und Testmail"},
			{Title: "Sicherungen", URL: "/-/sicherungen", Symbol: "database", Hint: "Nächtliche Sicherung und Zurückspielen"},
			{Title: "Sicherheitsprüfung", URL: "/-/sicherheit", Symbol: "shield-alt", Hint: "Einstellungen auf Schwachstellen prüfen"},
		}})
	}
	for i := range out {
		f := &out[i]
		for j := range f.Items {
			it := &f.Items[j]
			it.Current = it.URL == here
			f.Open = f.Open || it.Current || it.URL != "/-/kommentare" && strings.HasPrefix(here, it.URL+"/")
		}
		v.InSettings = v.InSettings || f.Open
	}
	if here == "/-/einstellungen" {
		v.InSettings, out[0].Open = true, true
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
