package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Adressen des Vorgängersystems, damit Lesezeichen und Links von anderen
// Websites weiter zum Ziel führen.
var oldAddresses = map[string]string{
	"index":               "/-/alle/1",
	"global-graph":        "/-/netz",
	"property-legend":     "/-/legende",
	"search":              "/-/suche",
	"changelog":           "/-/aenderungen",
	"changelog/feed.rss":  "/-/aenderungen.rss",
	"changelog/feed.atom": "/-/aenderungen.atom",
	"login":               "/-/anmelden",
	"register":            "/-/registrieren",
	"lost_password":       "/-/passwort-vergessen",
	"settings":            "/-/einstellungen",
	"create":              "/-/neu",
	"help":                "/-/hilfe",
	"about":               "/-/hilfe/ueber",
	"healthz":             "/-/gesund",
}

// Ansichten, deren Name früher hinter dem Seitennamen stand.
var oldViews = map[string]string{
	"history": "/-/verlauf", "blame": "/-/herkunft", "source": "/-/quelltext", "attachments": "/-/anhaenge",
}

// oldAddress beantwortet alles unter /-/, was es hier nicht gibt.
func (s *Server) oldAddress(w http.ResponseWriter, r *http.Request) {
	name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/-/"), "/")
	q := r.URL.Query()
	target := oldAddresses[name]
	switch {
	case name == "login" && q.Get("next") != "":
		target += "?weiter=" + url.QueryEscape(safeTarget(q.Get("next")))
	case name == "search" && q.Get("query") != "":
		target += "?q=" + url.QueryEscape(q.Get("query"))
	case name == "graph":
		target = "/-/netz"
		if page := pages.Clean(q.Get("person")); page != "" {
			target += s.oldPage(page)
		}
	case name == "person-backlinks" && q.Get("person") != "":
		target = "/-/verweise" + s.oldPage(q.Get("person"))
	case target != "":
	case strings.HasPrefix(name, "changelog/"), strings.HasPrefix(name, "commit/"):
		target = "/-/aenderungen" // die alten Kennungen gibt es hier nicht
	default:
		for i, k := range s.cfg().Kinds { // /-/quellen, /-/faelle
			if name != "" && !strings.Contains(name, "/") && asciiKey(name) == asciiKey(k.Plural) {
				target = "/-/alle/" + strconv.Itoa(i+1)
			}
		}
	}
	if target == "" {
		s.notFound(w, r, "")
		return
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func asciiKey(name string) string {
	return strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(pages.Key(name))
}

func (s *Server) oldPage(name string) string {
	name = pages.Clean(name)
	if path, ok := s.wiki.Resolve(name); ok {
		name = path
	}
	return pages.URL(name)
}

// oldPageAddress übersetzt SEITE/history und Ähnliches, wenn es die Seite
// davor gibt. Heißt eine Seite selbst so, hat sie Vorrang.
func (s *Server) oldPageAddress(path string) string {
	view := oldViews[pages.Base(path)]
	page := pages.Folder(path)
	if view == "" || page == "" {
		return ""
	}
	if _, ok := s.wiki.Versions.Find(page); !ok {
		return ""
	}
	return view + pages.URL(page)
}
