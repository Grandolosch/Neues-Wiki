package web

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/properties"
	"github.com/Grandolosch/Neues-Wiki/internal/textdiff"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

const diffContext = 3

// problem macht aus einem Fehler eine Meldung für den Benutzer. Unerwartete
// Fehler landen im Protokoll und nicht auf dem Bildschirm.
func problem(r *http.Request, err error) (text string, status int) {
	var u wiki.UserError
	if errors.As(err, &u) {
		return string(u), http.StatusUnprocessableEntity
	}
	var p accounts.Problem
	if errors.As(err, &p) {
		return string(p), http.StatusUnprocessableEntity
	}
	slog.Error("Änderung fehlgeschlagen", "adresse", r.URL.Path, "fehler", err)
	return "Das Wiki konnte die Änderung nicht speichern. Die Ursache steht im Protokoll des Wikis.", http.StatusInternalServerError
}

// written verwirft Seiten, die der Browser schon vorgeladen hat. Sie zeigen
// nach einer Änderung einen alten Stand.
func written(w http.ResponseWriter) {
	w.Header().Set("Clear-Site-Data", `"prefetchCache"`)
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, target, notice string) {
	written(w)
	http.Redirect(w, r, withNotice(target, notice), http.StatusSeeOther)
}

func withNotice(target, notice string) string {
	target, place, _ := strings.Cut(target, "#")
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	target += sep + "hinweis=" + notice
	if place != "" {
		target += "#" + place
	}
	return target
}

type createForm struct {
	Kind int
	Name string
}

// create fragt nach Art und Namen und führt dann zum Editor.
func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, _ := strconv.Atoi(q.Get("art"))
	if kind < 0 || kind >= len(s.cfg().Kinds) {
		kind = 0
	}
	v := s.newView(r, "Seite erstellen")
	v.Data = createForm{kind, q.Get("name")}
	if q.Has("name") {
		path, err := s.wiki.NewPath(s.cfg().Kinds[kind], q.Get("name"))
		if err == nil {
			if f, ok := s.wiki.Versions.Find(path); ok {
				http.Redirect(w, r, pages.URL(f.Path)+"?hinweis=vorhanden", http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, "/-/bearbeiten"+pages.URL(path), http.StatusSeeOther)
			return
		}
		v.Problem, _ = problem(r, err)
	}
	s.render(w, r, http.StatusOK, "neu.html", v)
}

// editorData bekommt die Oberfläche als JSON.
type editorData struct {
	ID          int64      `json:"id"`
	Base        int        `json:"base"`
	Path        string     `json:"path"`
	Text        string     `json:"text"`
	Saved       string     `json:"saved"` // gespeicherte Fassung, zum Erkennen von Änderungen
	CancelURL   string     `json:"cancelURL"`
	MessageMode string     `json:"messageMode"`
	OldVersion  int        `json:"oldVersion"`
	Draft       *draftData `json:"draft"`
	Upload      bool       `json:"upload"`     // darf Anhänge hochladen
	LabelFirst  bool       `json:"labelFirst"` // [[Text|Seite]]
	MaxMB       int64      `json:"maxMB"`
	Nonce       string     `json:"nonce"` // erlaubt dem Schreibfeld eigene Formatangaben
	Head        headData   `json:"head"`
	Categories  []string   `json:"categories"`  // bietet das Formular bei dieser Seitenart an
	AddCategory bool       `json:"addCategory"` // darf neue Kategorien anlegen
}

// headData sind die Eigenschaften am Anfang eines Textes. Lassen sie sich
// nicht als Formular zeigen, bleiben sie im Text stehen.
type headData struct {
	Props   []properties.Property `json:"props"`
	Head    string                `json:"head"` // wie im Text, mit den Zeilen ---
	Problem string                `json:"problem"`
}

func readHead(text string) headData {
	head, _ := properties.Split(text)
	list, err := properties.Read(head)
	switch {
	case err != nil:
		return headData{Problem: "Das Formular ist ausgeblendet, denn die Angaben am Anfang des Textes stimmen nicht: " + err.Error() + "."}
	case !properties.Plain(head):
		return headData{Problem: "Das Formular ist ausgeblendet, weil die Angaben am Anfang des Textes Anmerkungen enthalten. Ändere sie direkt im Text."}
	}
	for i := range list {
		if list[i].Values == nil {
			list[i].Values = []string{}
		}
	}
	if list == nil {
		list = []properties.Property{}
	}
	return headData{Props: list, Head: head}
}

// draftData ist ein Entwurf, der beim Öffnen zur Wahl steht.
type draftData struct {
	ID     int64    `json:"id"`
	Base   int      `json:"base"`
	Text   string   `json:"text"`
	Cursor int      `json:"cursor"`
	Time   string   `json:"time"`
	Stale  bool     `json:"stale"` // die Seite hat sich seitdem geändert
	Diff   string   `json:"diff"`
	Head   headData `json:"head"`
}

// draft sucht den eigenen Entwurf zu einer Seite. exists sagt, ob es sie
// gerade gibt. Ein Entwurf kann auch aus der Zeit davor oder danach stammen.
func (s *Server) draft(r *http.Request, path string, id int64, nr int, exists bool, saved string) (*draftData, error) {
	user := session(r).ID
	if !exists {
		id, _ = s.wiki.Versions.FindDeleted(path)
	}
	var d *accounts.Draft
	var err error
	if id != 0 {
		if d, err = s.users.Draft(r.Context(), user, id, ""); err != nil {
			return nil, err
		}
	}
	if d == nil {
		if d, err = s.users.Draft(r.Context(), user, 0, path); d == nil || err != nil {
			return nil, err
		}
	}
	if exists && d.Text == saved {
		return nil, s.users.DropDraft(r.Context(), user, d.PageID, d.Path)
	}
	diff, err := s.diffHTML(saved, d.Text)
	return &draftData{
		ID: d.PageID, Base: d.Base, Text: d.Text, Cursor: d.Cursor, Time: d.Changed.In(s.loc).Format("02.01.2006, 15:04"),
		Stale: exists != (d.PageID != 0) || exists && d.Base != nr, Diff: diff, Head: readHead(d.Text),
	}, err
}

func (s *Server) diffHTML(before, after string) (string, error) {
	var out bytes.Buffer
	err := s.tmpl.ExecuteTemplate(&out, "vergleich", textdiff.Compare(before, after, diffContext))
	return out.String(), err
}

func (s *Server) edit(w http.ResponseWriter, r *http.Request) {
	path := pages.Clean(r.PathValue("path"))
	if !s.mayEdit(r, path) {
		s.deny(w, r, adminOnly)
		return
	}
	d := editorData{MessageMode: s.cfg().MessageMode, LabelFirst: s.cfg().LabelFirst, MaxMB: s.cfg().MaxUploadMB, Upload: s.mayUpload(r, path)}
	title := ""
	f, exists := s.wiki.Versions.Find(path)
	if exists {
		text, err := s.wiki.Text(f.Hash)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		d.ID, d.Base, d.Path, d.Text, d.Saved = f.ID, f.Nr, f.Path, text, text
		if nr, err := strconv.Atoi(r.URL.Query().Get("version")); err == nil {
			if _, old, ok := s.wiki.Versions.At(f.ID, nr); ok && old.NewHash != "" {
				if d.Text, err = s.wiki.Text(old.NewHash); err != nil {
					s.fail(w, r, err)
					return
				}
				d.OldVersion = nr
			}
		}
		title = "„" + pages.Base(f.Path) + "“ bearbeiten"
	} else {
		clean, err := pages.Sanitize(path)
		if err != nil {
			s.notFound(w, r, path)
			return
		}
		if clean != path {
			http.Redirect(w, r, "/-/bearbeiten"+pages.URL(clean), http.StatusFound)
			return
		}
		d.Path = clean
		title = "„" + pages.Base(clean) + "“ anlegen"
	}
	d.CancelURL = pages.URL(d.Path)
	d.Head = readHead(d.Text)
	d.AddCategory = s.allowed(r, adminOnly)
	d.Categories = []string{}
	if kind, ok := s.cfg().KindOf(d.Path); ok {
		for _, c := range s.wiki.Categories() {
			if c.For(kind.Folder) {
				d.Categories = append(d.Categories, c.Name)
			}
		}
	}
	var err error
	if d.Draft, err = s.draft(r, d.Path, f.ID, f.Nr, exists, d.Saved); err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.newView(r, title)
	v.NoIndex, v.Editor = true, true
	d.Nonce = rand.Text()
	w.Header().Set("Content-Security-Policy", strings.Replace(contentSecurityPolicy, "style-src 'self'", "style-src 'self' 'nonce-"+d.Nonce+"'", 1))
	v.Data = d
	s.render(w, r, http.StatusOK, "editor.html", v)
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 7*wiki.MaxFileSize) // Sonderzeichen sind in JSON bis zu sechsmal so lang
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Die Anfrage ist unvollständig oder zu groß."})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path, Text string }
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Text) > wiki.MaxFileSize {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Der Text ist zu lang, erlaubt sind 5 MB."})
		return
	}
	out, err := s.wiki.Render(pages.Clean(in.Path), []byte(in.Text))
	if err != nil {
		text, status := problem(r, err)
		writeJSON(w, status, map[string]string{"error": text})
		return
	}
	// Fehlerhafte Angaben meldet schon die Vorschau, nicht erst das Speichern.
	head, _ := properties.Split(in.Text)
	list, err := properties.Read(head)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Die Eigenschaften am Anfang der Seite stimmen nicht: " + err.Error() + "."})
		return
	}
	var props bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&props, "angaben", s.propViews(r, -1, list)); err != nil {
		text, status := problem(r, err)
		writeJSON(w, status, map[string]string{"error": text})
		return
	}
	headings := out.Headings
	if headings == nil {
		headings = []markup.Heading{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"html": out.HTML, "props": props.String(), "headings": headings})
}

func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID                  int64
		Base                int
		Path, Text, Message string
	}
	if !readJSON(w, r, &in) {
		return
	}
	user := session(r)
	saved, conflict, err := s.wiki.Save(r.Context(), s.author(r), wiki.SaveRequest{ID: in.ID, Base: in.Base, Path: in.Path, Text: in.Text, Message: in.Message})
	switch {
	case err != nil:
		text, status := problem(r, err)
		writeJSON(w, status, map[string]string{"error": text})
	case conflict != nil:
		// Der eigene Text soll auch dann noch da sein, wenn das Fenster zugeht.
		if err := s.users.SaveDraft(r.Context(), user.ID, accounts.Draft{PageID: in.ID, Path: conflict.Path, Base: in.Base, Text: in.Text}); err != nil {
			slog.Error("Entwurf nicht gesichert", "fehler", err)
		}
		s.writeConflict(w, r, conflict, in.Text)
	case saved.Unchanged:
		s.dropDraft(r, saved.Path)
		writeJSON(w, http.StatusOK, map[string]string{"url": pages.URL(saved.Path) + "?hinweis=unveraendert"})
	default:
		s.dropDraft(r, saved.Path)
		written(w)
		writeJSON(w, http.StatusOK, map[string]string{"url": pages.URL(saved.Path) + "?hinweis=gespeichert"})
	}
}

func (s *Server) writeConflict(w http.ResponseWriter, r *http.Request, c *wiki.Conflict, own string) {
	diff := ""
	if c.Kind != "gelöscht" {
		var err error
		if diff, err = s.diffHTML(c.Text, own); err != nil {
			text, status := problem(r, err)
			writeJSON(w, status, map[string]string{"error": text})
			return
		}
	}
	writeJSON(w, http.StatusConflict, map[string]any{
		"kind": c.Kind, "id": c.ID, "base": c.Change.Nr, "path": c.Path, "url": pages.URL(c.Path),
		"author": c.Change.Author, "time": c.Change.Time.In(s.loc).Format("02.01.2006, 15:04"),
		"message": c.Change.Message, "text": c.Text, "diff": diff,
	})
}

func (s *Server) dropDraft(r *http.Request, path string) {
	f, _ := s.wiki.Versions.Find(path)
	if err := s.users.DropDraft(r.Context(), session(r).ID, f.ID, path); err != nil {
		slog.Error("Entwurf nicht gelöscht", "fehler", err)
	}
}

// saveDraft sichert, was gerade im Editor steht, oder verwirft es.
func (s *Server) saveDraft(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID         int64
		Base       int
		Path, Text string
		Cursor     int
		Drop       bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	path := in.Path
	if in.ID != 0 {
		h := s.wiki.Versions.History(in.ID)
		if len(h) == 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Diese Seite ist unbekannt."})
			return
		}
		if f, ok := s.wiki.Versions.Page(in.ID); ok {
			path = f.Path
		}
	}
	path, err := pages.Sanitize(path)
	if err != nil || len(in.Text) > wiki.MaxFileSize {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Der Entwurf ist zu lang oder hat keinen gültigen Seitennamen."})
		return
	}
	user := session(r).ID
	if in.Drop {
		err = s.users.DropDraft(r.Context(), user, in.ID, path)
	} else {
		err = s.users.SaveDraft(r.Context(), user, accounts.Draft{PageID: in.ID, Path: path, Base: in.Base, Text: in.Text, Cursor: max(0, min(in.Cursor, len(in.Text)))})
	}
	if err != nil {
		text, status := problem(r, err)
		writeJSON(w, status, map[string]string{"error": text})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"time": time.Now().In(s.loc).Format("15:04")})
}

type renameForm struct {
	Drafts  int
	ID      int64
	Name    string
	Message string
	Adjust  bool
}

// current sucht die Seite eines Formulars. Beim Absenden zählt ihre Nummer,
// denn sie kann inzwischen umbenannt sein.
func (s *Server) current(r *http.Request) (versions.File, bool) {
	if r.Method == http.MethodPost {
		id, _ := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
		return s.wiki.Versions.Page(id)
	}
	return s.wiki.Versions.Find(r.PathValue("path"))
}

func (s *Server) rename(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	f, ok := s.current(r)
	if !ok {
		s.notFound(w, r, pages.Clean(r.PathValue("path")))
		return
	}
	v := s.newView(r, "„"+pages.Base(f.Path)+"“ umbenennen")
	v.NoIndex, v.Path = true, f.Path
	form := renameForm{ID: f.ID, Name: f.Path, Adjust: true}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		form.Name, form.Message, form.Adjust = r.PostFormValue("name"), r.PostFormValue("nachricht"), r.PostFormValue("links") != ""
		path, err := s.wiki.Rename(r.Context(), s.author(r), f.ID, form.Name, form.Message, form.Adjust)
		if err == nil {
			s.redirect(w, r, pages.URL(path), "umbenannt")
			return
		}
		v.Problem, status = problem(r, err)
	}
	var err error
	if form.Drafts, err = s.users.CountDrafts(r.Context(), f.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	v.Data = form
	s.render(w, r, status, "umbenennen.html", v)
}

type deleteForm struct {
	ID       int64
	Children []versions.File
	Files    int // Anhänge der Seite
	More     int // Anhänge der Seiten in Unterordnern
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	f, ok := s.current(r)
	if !ok {
		s.notFound(w, r, pages.Clean(r.PathValue("path")))
		return
	}
	v := s.newView(r, "„"+pages.Base(f.Path)+"“ löschen")
	v.NoIndex, v.Path = true, f.Path
	status := http.StatusOK
	if r.Method == http.MethodPost {
		c, err := s.wiki.Delete(r.Context(), s.author(r), f.ID, r.PostFormValue("nachricht"), r.PostFormValue("unterseiten") != "", r.PostFormValue("anhaenge") != "")
		if err == nil {
			s.redirect(w, r, "/-/aenderung/"+strconv.Itoa(c.Nr), "geloescht")
			return
		}
		v.Problem, status = problem(r, err)
	}
	form := deleteForm{ID: f.ID, Children: s.wiki.Children(f.Path), Files: len(s.wiki.Versions.Attachments(f.ID))}
	for _, c := range form.Children {
		form.More += len(s.wiki.Versions.Attachments(c.ID))
	}
	v.Data = form
	s.render(w, r, status, "loeschen.html", v)
}
