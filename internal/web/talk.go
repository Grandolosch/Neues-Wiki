package web

import (
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/talk"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
)

const (
	threadsOnPage  = 20 // so viele Gruppen stehen unter einem Text
	threadsPerPage = 50
	latestPerPage  = 50
	onMyPages      = 30
	myPages        = 250
	ticketsPerPage = 50
)

// commentView ist ein Kommentar, wie ihn ein bestimmter Leser sieht.
type commentView struct {
	talk.Comment
	HTML      template.HTML
	MayAnswer bool
	MayChange bool
	Own       bool
	Page      string // Seitenname, nur in Listen über mehrere Seiten
	Link      string
}

type threadView struct {
	commentView
	Replies []commentView
}

// commentsView ist der Abschnitt unter einem Text.
type commentsView struct {
	PageID   int64
	Count    int
	Threads  []threadView
	All      string // Adresse mit allen Kommentaren, wenn hier welche fehlen
	MayWrite bool
	Login    string // Ziel der Anmeldung, wenn sie zum Schreiben genügt
	Max      int
}

// commentable meldet, ob eine Seite Kommentare haben kann.
func (s *Server) commentable(path string) bool {
	k, ok := s.cfg().KindOf(path)
	return ok && !k.NoComments
}

var linkInComment = regexp.MustCompile(`\[\[[^\[\]\n]+\]\]|https?://[^\s<>"]+`)

// prose macht aus dem Text eines Kommentars HTML. Klickbar werden nur
// Wiki-Links und Webadressen, alles andere bleibt, wie es geschrieben ist.
func (s *Server) prose(text string) template.HTML {
	var b strings.Builder
	at := 0
	for _, m := range linkInComment.FindAllStringIndex(text, -1) {
		hit := text[m[0]:m[1]]
		var link string
		if inner, ok := strings.CutPrefix(hit, "[["); ok {
			target, label, named := strings.Cut(strings.TrimSuffix(inner, "]]"), "|")
			if named && s.cfg().LabelFirst {
				target, label = label, target
			}
			name, section, _ := strings.Cut(target, "#")
			if pages.Clean(name) == "" {
				continue
			}
			if !named || strings.TrimSpace(label) == "" {
				label = target
			}
			path, exists := s.wiki.Resolve(name)
			link = `<a href="` + template.HTMLEscapeString(pages.URL(path))
			if section != "" {
				link += "#" + template.HTMLEscapeString(url.PathEscape(markup.Slug(section)))
			}
			link += `"`
			if !exists {
				link += ` class="fehlt" title="Seite noch nicht vorhanden"`
			}
			link += ">" + template.HTMLEscapeString(strings.TrimSpace(label)) + "</a>"
		} else {
			hit = strings.TrimRight(hit, ".,;:!?'")
			if strings.HasSuffix(hit, ")") && !strings.Contains(hit, "(") {
				hit = strings.TrimSuffix(hit, ")")
			}
			link = `<a href="` + template.HTMLEscapeString(hit) + `" rel="nofollow ugc noopener"`
			if s.cfg().ExternalNewTab {
				link += ` target="_blank"`
			}
			link += ">" + template.HTMLEscapeString(hit) + "</a>"
		}
		b.WriteString(template.HTMLEscapeString(text[at:m[0]]) + link)
		at = m[0] + len(hit)
	}
	b.WriteString(template.HTMLEscapeString(text[at:]))
	return template.HTML(b.String()) //nolint:gosec // jeder Teil ist entschärft
}

func (s *Server) commentView(r *http.Request, c talk.Comment) commentView {
	a := session(r)
	return commentView{
		Comment: c, HTML: s.prose(c.Text), Own: a.ID != 0 && c.UserID == a.ID, Link: "/-/kommentar/" + itoa(c.ID),
		MayAnswer: !c.Deleted && s.allowed(r, toComment), MayChange: s.allowed(r, toComment) && c.MayChange(a.User),
	}
}

// named ergänzt den Namen der Seite. Fehlt sie, lässt sich nicht antworten.
func (s *Server) named(c commentView) commentView {
	path, live := s.wiki.Versions.PagePath(c.PageID)
	c.Page = path
	if !live {
		c.MayAnswer, c.Link = false, ""
	} else {
		c.MayAnswer = c.MayAnswer && s.commentable(path)
	}
	return c
}

func (s *Server) threadViews(r *http.Request, list []talk.Thread, withPage bool) []threadView {
	view := func(c talk.Comment) commentView {
		v := s.commentView(r, c)
		if withPage {
			v = s.named(v)
		}
		return v
	}
	out := make([]threadView, len(list))
	for i, t := range list {
		out[i].commentView = view(t.Comment)
		for _, c := range t.Replies {
			out[i].Replies = append(out[i].Replies, view(c))
		}
	}
	return out
}

// comments baut den Abschnitt unter einem Text. Seiten ohne Kommentare
// kosten keine Abfrage.
func (s *Server) comments(r *http.Request, page int64, path string) (*commentsView, error) {
	v := &commentsView{PageID: page, Count: s.talk.State(page).Count, MayWrite: s.allowed(r, toComment), Max: talk.MaxText}
	if session(r).ID == 0 {
		v.Login = "/-/anmelden?weiter=" + template.URLQueryEscaper(pages.URL(path)+"#kommentare")
	}
	if s.talk.State(page).Rev == 0 {
		return v, nil
	}
	list, total, err := s.talk.Threads(r.Context(), page, threadsOnPage, 0)
	if total > threadsOnPage {
		v.All = "/-/kommentare" + pages.URL(path)
	}
	v.Threads = s.threadViews(r, list, false)
	return v, err
}

// pageComments zeigt alle Kommentare einer Seite blattweise.
func (s *Server) pageComments(w http.ResponseWriter, r *http.Request) {
	path := pages.Clean(r.PathValue("path"))
	f, ok := s.wiki.Versions.Find(path)
	if !ok || !s.commentable(f.Path) {
		s.notFound(w, r, "")
		return
	}
	v := s.newView(r, "Kommentare zu „"+pages.Base(f.Path)+"“")
	page := pageNumber(r)
	list, total, err := s.talk.Threads(r.Context(), f.ID, threadsPerPage, (page-1)*threadsPerPage)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.paginateBy(total, page, threadsPerPage)
	v.NoIndex, v.Path, v.Actions = true, f.Path, s.pageActions(r, f.Path)
	v.Data = s.threadViews(r, list, false)
	s.render(w, r, http.StatusOK, "kommentare.html", v)
}

// commentURL ist die Stelle, an der ein Kommentar steht.
func (s *Server) commentURL(r *http.Request, c talk.Comment) (string, error) {
	path, live := s.wiki.Versions.PagePath(c.PageID)
	if !live {
		return "", nil
	}
	n, err := s.talk.Before(r.Context(), c)
	target := pages.URL(path)
	if n >= threadsOnPage {
		target = "/-/kommentare" + target + "?blatt=" + strconv.Itoa(n/threadsPerPage+1)
	}
	return target + "#k-" + itoa(c.ID), err
}

// showComment führt zu einem Kommentar. Damit gilt er als gelesen.
func (s *Server) showComment(w http.ResponseWriter, r *http.Request) {
	c, err := s.talk.Comment(r.Context(), pathID(r))
	if err != nil {
		s.notFound(w, r, "")
		return
	}
	target, err := s.commentURL(r, c)
	if err == nil && session(r).ID != 0 {
		err = s.talk.See(r.Context(), session(r).ID, c.ID)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if target == "" {
		s.notFound(w, r, "")
		return
	}
	written(w)
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// editors sind alle Konten, die an einer Seite oder ihren Anhängen
// geschrieben haben.
func (s *Server) editors(page int64) []int64 {
	seen := map[int64]bool{}
	var out []int64
	add := func(file int64) {
		for _, nr := range s.wiki.Versions.History(file) {
			if c, _ := s.wiki.Versions.Change(nr); c.User != 0 && !seen[c.User] {
				seen[c.User] = true
				out = append(out, c.User)
			}
		}
	}
	add(page)
	for _, f := range s.wiki.Versions.Attachments(page) {
		add(f.ID)
	}
	return out
}

// comment schreibt, ändert oder löscht einen Kommentar.
func (s *Server) comment(w http.ResponseWriter, r *http.Request) {
	a, ctx := session(r), r.Context()
	id, what, text := pathID(r), r.PostFormValue("tun"), r.PostFormValue("text")
	notice := "kommentiert"
	var c talk.Comment
	var err error
	page, _ := strconv.ParseInt(r.PostFormValue("seite"), 10, 64)
	if r.PathValue("id") != "neu" {
		if c, err = s.talk.Comment(ctx, id); err != nil {
			s.commentTrouble(w, r, err, talk.Comment{}, text)
			return
		}
		page = c.PageID
	}
	path, live := s.wiki.Versions.PagePath(page)
	switch {
	case what == "loeschen" && c.ID != 0:
		notice = "kommentar-geloescht"
		if r.PostFormValue("sicher") == "" {
			err = accounts.Problem("Bitte bestätige das Löschen mit dem Häkchen.")
		} else {
			err = s.talk.Delete(ctx, a.User, id)
		}
	case !live || !s.commentable(path):
		err = accounts.Problem("Diese Seite gibt es nicht mehr, oder sie lässt sich nicht kommentieren.")
	case what == "aendern" && c.ID != 0:
		notice, err = "geaendert", s.talk.Edit(ctx, a.User, id, text)
	default:
		var made int64
		if made, err = s.talk.Write(ctx, a.User, page, id, text, s.editors(page)); err == nil {
			// Wer antwortet, hat das Beantwortete gelesen.
			if err = s.talk.See(ctx, a.ID, id); err == nil {
				c, err = s.talk.Comment(ctx, made)
			}
		}
	}
	if err != nil {
		c.PageID = page
		s.commentTrouble(w, r, err, c, text)
		return
	}
	if back := r.PostFormValue("zurueck"); back == "/-/kommentare" || !live {
		if !s.allowed(r, adminOnly) {
			back = "/-/meine-kommentare"
		} else {
			back = "/-/kommentare"
		}
		s.redirect(w, r, back, notice)
		return
	}
	target, err := s.commentURL(r, c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.redirect(w, r, target, notice)
}

// commentTrouble erklärt, warum ein Kommentar nicht gespeichert ist, und
// zeigt den Text noch einmal. So geht nichts verloren.
func (s *Server) commentTrouble(w http.ResponseWriter, r *http.Request, err error, c talk.Comment, text string) {
	trouble, status := problem(r, err)
	back := "/"
	if path, live := s.wiki.Versions.PagePath(c.PageID); live {
		back = pages.URL(path) + "#kommentare"
	}
	what := r.PostFormValue("tun")
	s.form(w, r, status, "Kommentar", trouble, "kommentar.html", map[string]any{
		"Text": strings.ReplaceAll(text, "\r\n", "\n"), "Action": r.URL.Path, "Do": what, "Page": c.PageID, "Back": back, "Max": talk.MaxText,
	})
}

func (s *Server) myComments(w http.ResponseWriter, r *http.Request) {
	a, page := session(r), pageNumber(r)
	list, total, err := s.talk.Mine(r.Context(), a.ID, threadsOnPage, (page-1)*threadsOnPage)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var fresh []int64
	for _, t := range list {
		for _, c := range append(t.Replies, t.Comment) {
			if c.New {
				fresh = append(fresh, c.ID)
			}
		}
	}
	// Antworten in Gruppen, deren eigener Kommentar gelöscht ist, zeigt die
	// Liste nicht mehr. Sie sollen den Zähler nicht festhalten.
	stray, err := s.talk.StrayReplies(r.Context(), a.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, c := range stray {
		fresh = append(fresh, c.ID)
	}
	if err := s.talk.See(r.Context(), a.ID, fresh...); err != nil {
		s.fail(w, r, err)
		return
	}
	s.recount(r, func(a *accounts.Session) { a.Replies = max(0, a.Replies-len(fresh)) })
	v := s.newView(r, "Meine Kommentare")
	v.paginateBy(total, page, threadsOnPage)
	v.NoIndex, v.Data = true, map[string]any{"Threads": s.threadViews(r, list, true), "Stray": s.commentList(r, stray)}
	s.render(w, r, http.StatusOK, "meinekommentare.html", v)
}

// recount passt die Zähler an, wenn eine Liste ihre Einträge gerade zeigt.
func (s *Server) recount(r *http.Request, change func(*accounts.Session)) { change(session(r)) }

func (s *Server) commentList(r *http.Request, list []talk.Comment) []commentView {
	out := make([]commentView, len(list))
	for i, c := range list {
		out[i] = s.named(s.commentView(r, c))
	}
	return out
}

// myPage ist eine selbst bearbeitete Seite mit der eigenen letzten Änderung.
type myPage struct {
	versions.Change
	Path string
	URL  string // leer, wenn es die Seite nicht mehr gibt
	File string // Anhang, wenn die Änderung ihn betraf
}

func (s *Server) editedPages(user int64) []myPage {
	var out []myPage
	seen := map[int64]bool{}
	for nr := s.wiki.Versions.Head(); nr > 0 && len(out) < myPages; nr-- {
		c, _ := s.wiki.Versions.Change(nr)
		if c.User != user {
			continue
		}
		for _, f := range c.Files {
			id, file := f.ID, ""
			if f.Owner != 0 {
				id, file = f.Owner, fileItem{FileChange: f}.Path()
			}
			if seen[id] || len(out) == myPages {
				continue
			}
			seen[id] = true
			path, live := s.wiki.Versions.PagePath(id)
			p := myPage{Change: c, Path: path, File: file}
			if live {
				p.URL = pages.URL(path)
			}
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) myChanges(w http.ResponseWriter, r *http.Request) {
	a := session(r)
	list, err := s.talk.OnMyPages(r.Context(), a.ID, max(onMyPages, a.OnPages))
	var fresh []int64
	for _, c := range list {
		if c.New {
			fresh = append(fresh, c.ID)
		}
	}
	if err == nil {
		err = s.talk.See(r.Context(), a.ID, fresh...)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.recount(r, func(a *accounts.Session) { a.OnPages = max(0, a.OnPages-len(fresh)) })
	s.form(w, r, http.StatusOK, "Mein Änderungsverlauf", "", "meineaenderungen.html", map[string]any{
		"Comments": s.commentList(r, list), "Pages": s.editedPages(a.ID), "Max": myPages,
	})
}

// orphan sind Kommentare einer Seite, die es nicht mehr gibt.
type orphan struct {
	ID    int64
	Path  string
	Count int
}

// allComments zeigt die neuesten Kommentare des Wikis und ordnet solche
// ohne Seite einer vorhandenen zu.
func (s *Server) allComments(w http.ResponseWriter, r *http.Request) {
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		from, _ := strconv.ParseInt(r.PostFormValue("von"), 10, 64)
		_, live := s.wiki.Versions.PagePath(from)
		target, ok := s.wiki.Versions.Find(pages.Clean(r.PostFormValue("ziel")))
		var err error
		switch {
		case live || s.talk.State(from).Count == 0:
			err = accounts.Problem("Diese Kommentare haben schon eine Seite.")
		case !ok:
			err = accounts.Problem("Die Seite „" + r.PostFormValue("ziel") + "“ gibt es nicht. Gib ihren vollständigen Namen ein.")
		case !s.commentable(target.Path):
			err = accounts.Problem("Diese Seite kann keine Kommentare haben.")
		default:
			err = s.talk.Move(r.Context(), from, target.ID)
		}
		if err == nil {
			s.redirect(w, r, "/-/kommentare?ohne-seite", "zugeordnet")
			return
		}
		trouble, status = problem(r, err)
	}
	var orphans []orphan
	lost := 0
	for _, id := range s.talk.Pages() {
		if path, live := s.wiki.Versions.PagePath(id); !live {
			n := s.talk.State(id).Count
			orphans = append(orphans, orphan{id, path, n})
			lost += n
		}
	}
	page := pageNumber(r)
	list, total, err := s.talk.Latest(r.Context(), latestPerPage, (page-1)*latestPerPage)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.newView(r, "Kommentarverwaltung")
	v.paginateBy(total, page, latestPerPage)
	v.NoIndex, v.Problem = true, trouble
	v.Data = map[string]any{"List": s.commentList(r, list), "Orphans": orphans, "OrphanTotal": lost, "Lost": r.URL.Query().Has("ohne-seite") || r.Method == http.MethodPost,
		"Total": total, "Sheet": page, "SheetCount": (total + latestPerPage - 1) / latestPerPage, "Target": r.PostFormValue("ziel"), "From": r.PostFormValue("von")}
	s.render(w, r, status, "allekommentare.html", v)
}

func (s *Server) tickets(w http.ResponseWriter, r *http.Request) {
	a := session(r)
	archive := r.URL.Query().Has("archiv")
	page := pageNumber(r)
	title := "Support-Tickets"
	switch {
	case archive:
		title = "Ticket-Archiv"
	case a.Admin:
		title = "Offene Tickets"
	}
	list, total, err := s.talk.Tickets(r.Context(), a.User, archive, ticketsPerPage, (page-1)*ticketsPerPage)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.newView(r, title)
	v.paginateBy(total, page, ticketsPerPage)
	if archive {
		for _, link := range v.pagingLinks() {
			if *link != "" {
				*link += "&archiv"
			}
		}
	}
	v.NoIndex, v.Data = true, map[string]any{"List": list, "Archive": archive, "Subject": "", "Text": "", "MaxSubject": talk.MaxSubject, "Max": talk.MaxText}
	s.render(w, r, http.StatusOK, "tickets.html", v)
}

// newTicket legt ein Ticket an. Admins beginnen damit ein Gespräch mit einem
// bestimmten Konto.
func (s *Server) newTicket(w http.ResponseWriter, r *http.Request) {
	a := session(r)
	owner := a.User
	if id, err := strconv.ParseInt(r.FormValue("konto"), 10, 64); err == nil && id != a.ID {
		if !a.Admin {
			s.deny(w, r, adminOnly)
			return
		}
		if owner, err = s.users.User(r.Context(), id); err != nil {
			s.notFound(w, r, "")
			return
		}
	}
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		id, err := s.talk.Create(r.Context(), a.User, owner.ID, r.PostFormValue("betreff"), r.PostFormValue("text"))
		if err == nil {
			s.redirect(w, r, "/-/tickets/"+itoa(id), "gesendet")
			return
		}
		trouble, status = problem(r, err)
	}
	title := "Neues Support-Ticket"
	if owner.ID != a.ID {
		title = "Nachricht an " + owner.Name
	}
	s.form(w, r, status, title, trouble, "ticketneu.html", map[string]any{
		"Owner": owner, "Other": owner.ID != a.ID, "Subject": r.PostFormValue("betreff"), "Text": r.PostFormValue("text"),
		"MaxSubject": talk.MaxSubject, "Max": talk.MaxText,
	})
}

func (s *Server) ticket(w http.ResponseWriter, r *http.Request) {
	a, ctx, id := session(r), r.Context(), pathID(r)
	var err error
	if r.Method == http.MethodPost {
		target, notice := "/-/tickets/"+itoa(id), "gesendet"
		switch r.PostFormValue("tun") {
		case "notiz":
			notice, err = "notiert", s.talk.Answer(ctx, a.User, id, r.PostFormValue("text"), true)
		case "beenden":
			target, notice, err = "/-/tickets", "ticket-archiv", s.talk.Finish(ctx, a.User, id)
		case "loeschen":
			target, notice = "/-/tickets?archiv", "entfernt"
			if r.PostFormValue("sicher") == "" {
				err = accounts.Problem("Bitte bestätige das Löschen mit dem Häkchen.")
			} else {
				err = s.talk.Remove(ctx, a.User, id)
			}
		default:
			err = s.talk.Answer(ctx, a.User, id, r.PostFormValue("text"), false)
		}
		if err == nil {
			s.redirect(w, r, target, notice)
			return
		}
	}
	t, list, missing := s.talk.Ticket(ctx, a.User, id)
	if talk.NoTicket(missing) {
		s.notFound(w, r, "")
		return
	}
	if missing != nil {
		s.fail(w, r, missing)
		return
	}
	s.recount(r, func(a *accounts.Session) { a.Tickets = max(0, a.Tickets-t.Unread) })
	trouble, status := "", http.StatusOK
	if err != nil {
		trouble, status = problem(r, err)
	}
	type message struct {
		talk.Message
		HTML template.HTML
		Own  bool
	}
	items := make([]message, len(list))
	for i, m := range list {
		items[i] = message{m, s.prose(m.Text), m.UserID == a.ID}
	}
	s.form(w, r, status, t.Subject, trouble, "ticket.html", map[string]any{
		"T": t, "Messages": items, "Support": t.UserID != a.ID, "Text": r.PostFormValue("text"), "Max": talk.MaxText,
	})
}
