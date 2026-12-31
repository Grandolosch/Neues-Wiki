package web

import (
	"embed"
	"html/template"
	"net/http"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/beispiele"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

//go:embed hilfe/*.md
var helpFS embed.FS

var helpTopics = []struct{ key, title string }{
	{"", "Für Benutzer"}, {"admins", "Für Admins"}, {"formatierung", "Formatierung"}, {"einbettungen", "Einbettungen"}, {"ueber", "Über"},
}

// formattingPage liegt in jedem neuen Wiki. Ihre Anhänge gehören zu den
// Beispielen der Hilfe.
const formattingPage = pages.SystemFolder + "/Formatierung"

func (s *Server) helpText(topic string) (string, error) {
	if topic == "formatierung" || topic == "einbettungen" {
		text, embeds, err := beispiele.Formatting()
		if topic == "einbettungen" {
			text = embeds
		}
		return text, err
	}
	if topic == "" {
		topic = "benutzer"
	}
	raw, err := helpFS.ReadFile("hilfe/" + topic + ".md")
	return string(raw), err
}

func (s *Server) help(w http.ResponseWriter, r *http.Request) {
	topic := r.PathValue("thema")
	var tabs []navItem
	title := ""
	for _, t := range helpTopics {
		tabs = append(tabs, navItem{Title: t.title, URL: strings.TrimSuffix("/-/hilfe/"+t.key, "/"), Current: t.key == topic})
		if t.key == topic {
			title = t.title
		}
	}
	if title == "" {
		s.notFound(w, r, "")
		return
	}
	text, err := s.helpText(topic)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.wiki.Render(formattingPage, []byte(text))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.newView(r, "Hilfe: "+title)
	v.NoIndex, v.Data, v.Content, v.Headings = true, tabs, template.HTML(out.HTML), toc(out.Headings) //nolint:gosec // in markup geprüft und bereinigt
	s.render(w, r, http.StatusOK, "hilfe.html", v)
}
