package web

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

const feedLength = 50

type atomLink struct {
	Rel  string `xml:"rel,attr,omitempty"`
	Href string `xml:"href,attr"`
}

type atomEntry struct {
	ID      string   `xml:"id"`
	Title   string   `xml:"title"`
	Link    atomLink `xml:"link"`
	Updated string   `xml:"updated"`
	Author  string   `xml:"author>name"`
	Text    string   `xml:"content"`
}

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

type rssItem struct {
	Title string `xml:"title"`
	Link  string `xml:"link"`
	GUID  string `xml:"guid"`
	Date  string `xml:"pubDate"`
	Text  string `xml:"description"`
}

type rssFeed struct {
	XMLName     xml.Name  `xml:"rss"`
	Version     string    `xml:"version,attr"`
	Title       string    `xml:"channel>title"`
	Link        string    `xml:"channel>link"`
	Description string    `xml:"channel>description"`
	Items       []rssItem `xml:"channel>item"`
}

// feed liefert die letzten Änderungen als Abonnement.
func (s *Server) feed(w http.ResponseWriter, r *http.Request) {
	head, rss := s.wiki.Versions.Head(), strings.HasSuffix(r.URL.Path, ".rss")
	etag := fmt.Sprintf(`"%s-%d"`, s.look().Shell, head)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Robots-Tag", "noindex")
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	title, about := s.cfg().Name+": Letzte Änderungen", s.address+"/-/aenderungen"
	atom := atomFeed{ID: about, Title: title, Updated: time.Unix(0, 0).UTC().Format(time.RFC3339), Links: []atomLink{{Href: about}, {Rel: "self", Href: about + ".atom"}}}
	list := rssFeed{Version: "2.0", Title: title, Link: about, Description: title}
	for nr := head; nr > max(0, head-feedLength); nr-- {
		c, _ := s.wiki.Versions.Change(nr)
		var lines []string
		for i, f := range c.Files {
			if i == filesInList {
				lines = append(lines, fmt.Sprintf("und %d weitere", len(c.Files)-i))
				break
			}
			it := s.item(f)
			lines = append(lines, it.Label+" ("+it.Action+")")
		}
		link, text := fmt.Sprintf("%s/-/aenderung/%d", s.address, nr), c.Author+": "+strings.Join(lines, ", ")
		when := c.Time.UTC()
		if nr == head {
			atom.Updated = when.Format(time.RFC3339)
		}
		atom.Entries = append(atom.Entries, atomEntry{link, c.Message, atomLink{Href: link}, when.Format(time.RFC3339), c.Author, text})
		list.Items = append(list.Items, rssItem{c.Message, link, link, when.Format(time.RFC1123Z), text})
	}
	if rss {
		writeXML(w, "application/rss+xml", list)
	} else {
		writeXML(w, "application/atom+xml", atom)
	}
}

func writeXML(w http.ResponseWriter, kind string, data any) {
	w.Header().Set("Content-Type", kind+"; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(data)
}

// listed meldet, ob Suchmaschinen das Wiki aufnehmen dürfen und können.
func (s *Server) listed() bool {
	return s.cfg().SearchEngines && s.users.Settings().Read == accounts.Visitor
}

func (s *Server) robots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if !s.listed() {
		_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
		return
	}
	_, _ = fmt.Fprintf(w, "User-agent: *\nDisallow: /-/\nAllow: %s\nAllow: /-/datei/\nAllow: /-/bild/\nAllow: /-/eigen/\nAllow: /-/alle/*$\nDisallow: /-/alle/*?\n\nSitemap: %s/sitemap.xml\n", assetPrefix, s.address)
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

const sitemapLimit = 50_000 // mehr erlaubt das Format je Datei nicht

func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	if !s.listed() {
		s.notFound(w, r, "")
		return
	}
	out := struct {
		XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []sitemapURL `xml:"url"`
	}{}
	for _, f := range s.wiki.Versions.Files() {
		u := s.pageURL(f.Path)
		if u != "/" && pages.IsSystem(f.Path) || len(out.URLs) == sitemapLimit {
			continue
		}
		c, _ := s.wiki.Versions.Change(f.Nr)
		out.URLs = append(out.URLs, sitemapURL{s.address + u, c.Time.UTC().Format(time.RFC3339)})
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeXML(w, "application/xml", out)
}
