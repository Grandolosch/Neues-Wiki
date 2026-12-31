// Package web liefert die Seiten des Wikis aus.
package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/backup"
	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/geo"
	"github.com/Grandolosch/Neues-Wiki/internal/mail"
	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
	"github.com/Grandolosch/Neues-Wiki/internal/talk"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

//go:embed templates/*.html
var templateFS embed.FS

const contentSecurityPolicy = "default-src 'none'; script-src 'self' 'inline-speculation-rules'; style-src 'self'; " +
	"img-src 'self' https: data:; media-src 'self' https:; font-src 'self'; connect-src 'self'; " +
	"frame-src https://www.youtube-nocookie.com; manifest-src 'self'; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// Server beantwortet alle Anfragen des Wikis.
type Server struct {
	cfg       config.Config
	wiki      *wiki.Service
	users     *accounts.Service
	talk      *talk.Service
	mailer    *mail.Mailer
	backup    *backup.Service
	secure    bool            // nur über HTTPS erreichbar
	proxy     bool            // vor dem Wiki steht ein eigener Webserver
	hosts     map[string]bool // unter diesen Namen antwortet das Wiki
	loc       *time.Location
	store     *store.Store
	assets    assets
	tmpl      *template.Template
	searching chan struct{} // begrenzt gleichzeitige Volltextsuchen
	geo       *geo.Service
	globalNet netCache
	shell     string // Prüfsumme über Gerüst und Einstellungen
}

// Options ist alles, was der Server braucht.
type Options struct {
	Config  config.Config
	Store   *store.Store
	Wiki    *wiki.Service
	Users   *accounts.Service
	Talk    *talk.Service
	Mailer  *mail.Mailer
	Backup  *backup.Service
	Hosts   []string // Rechnernamen, unter denen das Wiki antwortet
	Address string   // Webadresse des Wikis
	Proxy   bool     // Anfragen kommen nur über den eigenen Webserver
}

// New legt den Server an.
func New(o Options) (*Server, error) {
	cfg := o.Config
	loc := cfg.Location()
	a, err := loadAssets()
	if err != nil {
		return nil, err
	}
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"seite": pages.URL,
		"zeit":  func(t time.Time) string { return t.In(loc).Format("02.01.2006, 15:04") },
		"iso":   func(t time.Time) string { return t.Format(time.RFC3339) },
		"tag":   func(t time.Time) string { return t.In(loc).Format("02.01.2006") },
		// für die Überschriften der Benutzerliste
		"paar": func(key, label, now string) map[string]string {
			return map[string]string{"Key": key, "Label": label, "Now": now}
		},
		"groesse": markup.Size,
		"symbol":  func(f markup.File) template.HTML { return template.HTML(f.Icon()) },                 //nolint:gosec // in markup entschärft
		"bild":    func(f markup.File) template.HTML { return template.HTML(f.ImageTag("", "", 0, 0)) }, //nolint:gosec // in markup entschärft
		"name":    pages.Base,
		"plus":    func(a, b int) int { return a + b },
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%+v|%s|%s", cfg, a.CSS, a.JS)
	files, err := templateFS.ReadDir("templates")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		raw, err := templateFS.ReadFile("templates/" + f.Name())
		if err != nil {
			return nil, err
		}
		h.Write(raw)
	}
	allowed := map[string]bool{}
	address, err := url.Parse(o.Address)
	if err != nil {
		return nil, err
	}
	for _, h := range append(o.Hosts, address.Hostname()) {
		allowed[strings.ToLower(strings.TrimSpace(h))] = true
	}
	return &Server{
		cfg: cfg, store: o.Store, wiki: o.Wiki, users: o.Users, talk: o.Talk, mailer: o.Mailer, backup: o.Backup,
		secure: address.Scheme == "https", proxy: o.Proxy, hosts: allowed, loc: loc, assets: a, tmpl: tmpl,
		searching: make(chan struct{}, 2),
		geo:       geo.New(cfg.PlaceSearch),
		shell:     hex.EncodeToString(h.Sum(nil)[:6]),
	}, nil
}

// guard setzt die Schutzangaben für den Browser und weist unbekannte
// Rechnernamen ab. Sonst könnte eine fremde Webseite ihren eigenen Namen auf
// diesen Rechner zeigen lassen und das Wiki auslesen.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		host := r.Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		if !s.hosts[strings.ToLower(strings.Trim(host, "[]"))] {
			http.Error(w, "Unter diesem Namen ist das Wiki nicht erreichbar (Einstellung WIKI_NAMEN).", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type navItem struct {
	Title, URL string
	Current    bool
	Count      int // ungelesen oder offen
}

// view enthält alles, was die Vorlagen anzeigen.
type view struct {
	Config      config.Config
	Assets      assets
	Theme       string // "hell", "dunkel" oder leer für die Vorgabe des Geräts
	SidebarOff  bool
	ContentsOff bool // rechte Spalte
	Nav         []navItem
	Menu        []navItem
	Footer      []navItem
	Title       string // leer auf der Startseite
	Kind        string
	Description string
	Content     template.HTML
	Headings    []tocItem
	Actions     actions
	Path        string
	Backlinks   string // Verlinkungen auf diese Seite
	Props       []propView
	Linked      []linkGroup // verlinkte Seiten in der Seitenleiste
	Net         string      // Netz dieser Seite
	NetWidth    int         // Breite der Netzspalte in Prozent, 0: geschlossen
	Search      string      // steht im Suchfeld
	Who         viewer
	Login       string    // Ziel nach dem Anmelden
	AdminNav    []navItem // Reiter der Verwaltung
	MyNav       []navItem // Reiter des persönlichen Bereichs
	Comments    *commentsView
	Notice      string
	Problem     string
	NoIndex     bool
	Data        any // Inhalt der einzelnen Vorlagen
	Total       int
	Prev, Next  string
}

// actions sind die Adressen im Menü einer Seite. Fehlt eine, entfällt sie.
type actions struct {
	Edit, Files, History, Blame, Source, Rename, Delete string
}

func (s *Server) pageActions(r *http.Request, path string) actions {
	u := pages.URL(path)
	var a actions
	if s.allowed(r, toRead) {
		a.Files = "/-/anhaenge" + u
		a.History, a.Blame, a.Source = "/-/verlauf"+u, "/-/herkunft"+u, "/-/quelltext"+u
	}
	if s.mayEdit(r, path) {
		a.Edit = "/-/bearbeiten" + u
	}
	if s.allowed(r, adminOnly) {
		a.Rename, a.Delete = "/-/umbenennen"+u, "/-/loeschen"+u
	}
	return a
}

// notices sind kurze Meldungen nach einer Weiterleitung. In der Adresse steht
// nur ihr Kürzel, damit niemand über einen Link eigene Texte einschleust.
var notices = map[string]string{
	"gespeichert":         "Gespeichert.",
	"unveraendert":        "Du hast nichts geändert, deshalb ist keine neue Version entstanden.",
	"vorhanden":           "Diese Seite gibt es schon.",
	"umbenannt":           "Umbenannt.",
	"geloescht":           "Gelöscht. Du kannst das mit „Zurücknehmen“ rückgängig machen.",
	"angemeldet":          "Angemeldet.",
	"abgemeldet":          "Abgemeldet.",
	"willkommen":          "Dein Konto ist angelegt, und du bist angemeldet.",
	"bestaetigt":          "Deine E-Mail-Adresse ist bestätigt. Du kannst dich jetzt anmelden.",
	"geaendert":           "Geändert.",
	"passwort":            "Dein Passwort ist geändert. Alle anderen Geräte sind abgemeldet.",
	"neuespasswort":       "Du bist angemeldet. Bitte setze jetzt ein neues Passwort.",
	"angefragt":           "Deine Anfrage ist gestellt. Die Antwort erscheint hier.",
	"beantwortet":         "Die Anfrage ist beantwortet.",
	"angelegt":            "Angelegt.",
	"entfernt":            "Gelöscht.",
	"testmail":            "Die Testmail ist verschickt. Sieh in deinem Postfach nach.",
	"sicherung":           "Die Sicherung läuft. Lade die Seite gleich neu.",
	"zurueck":             "Zurückgenommen.",
	"kommentiert":         "Dein Kommentar ist gespeichert.",
	"kommentar-geloescht": "Der Kommentar ist gelöscht.",
	"zugeordnet":          "Die Kommentare gehören jetzt zu dieser Seite.",
	"gesendet":            "Gesendet.",
	"notiert":             "Notiert. Nur Admins sehen das.",
	"ticket-archiv":       "Das Ticket liegt jetzt im Archiv.",
	"hochgeladen":         "Hochgeladen.",
	"ersetzt":             "Ersetzt. Die bisherige Fassung bleibt erhalten.",
	"wiederhergestellt":   "Diese Fassung ist wieder die aktuelle.",
	"uebernommen":         "Als neue Version übernommen.",
	"verworfen":           "Verworfen. Die Dateien liegen im Ordner daten/papierkorb.",
}

type tocItem struct {
	ID, Text string
	Depth    int
}

// toc rückt die Überschriften ein. Die höchste vorkommende Ebene steht
// ganz links, egal ob der Text mit # oder ## beginnt.
func toc(hs []markup.Heading) []tocItem {
	if len(hs) < 2 {
		return nil
	}
	top := 6
	for _, h := range hs {
		top = min(top, h.Level)
	}
	out := make([]tocItem, len(hs))
	for i, h := range hs {
		out[i] = tocItem{ID: h.ID, Text: h.Text, Depth: min(h.Level-top, 3)}
	}
	return out
}

func (s *Server) newView(r *http.Request, title string) *view {
	v := &view{Config: s.cfg, Assets: s.assets, Title: title, Notice: notices[r.URL.Query().Get("hinweis")], Who: s.viewer(r)}
	if c, err := r.Cookie("design"); err == nil && (c.Value == "hell" || c.Value == "dunkel") {
		v.Theme = c.Value
	}
	if c, err := r.Cookie("leiste"); err == nil && c.Value == "zu" {
		v.SidebarOff = true
	}
	if c, err := r.Cookie("verzeichnis"); err == nil && c.Value == "zu" {
		v.ContentsOff = true
	}
	here := r.URL.EscapedPath()
	add := func(list *[]navItem, title, target string) {
		*list = append(*list, navItem{Title: title, URL: target, Current: target == here})
	}
	for _, p := range s.cfg.FooterPages {
		add(&v.Footer, pages.Base(pages.Clean(p)), pages.URL(pages.Clean(p)))
	}
	if r.Method == http.MethodGet && !strings.HasPrefix(here, "/-/anmelden") && !strings.HasPrefix(here, "/-/passwort") && !strings.HasPrefix(here, "/-/bestaetigen") {
		v.Login = here
	}
	if v.Who.Admin {
		add(&v.AdminNav, "Benutzer", "/-/benutzer")
		add(&v.AdminNav, "Rechteanfragen", "/-/anfragen")
		v.AdminNav[1].Count = v.Who.Requests
		add(&v.AdminNav, "Kommentare", "/-/kommentare")
		add(&v.AdminNav, "Support-Tickets", "/-/tickets")
		v.AdminNav[len(v.AdminNav)-1].Count = v.Who.Tickets
		add(&v.AdminNav, "Berechtigungen", "/-/berechtigungen")
		add(&v.AdminNav, "Eigenschaften", "/-/eigenschaften")
		add(&v.AdminNav, "E-Mail", "/-/mail")
		add(&v.AdminNav, "Sicherungen", "/-/sicherungen")
		add(&v.AdminNav, "Außerhalb geändert", "/-/abweichungen")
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
		count("Support-Tickets", "/-/tickets", v.Who.Tickets)
	}
	add(&v.Nav, "Startseite", "/")
	if !v.Who.CanRead {
		return v
	}
	for i, k := range s.cfg.Kinds {
		add(&v.Nav, k.Plural, "/-/alle/"+strconv.Itoa(i+1))
	}
	add(&v.Nav, "Globales Netz", "/-/netz")
	add(&v.Nav, "Legende", "/-/legende")
	add(&v.Nav, "Letzte Änderungen", "/-/aenderungen")
	if v.Who.CanWrite {
		add(&v.Nav, "Seite erstellen", "/-/neu")
	}
	for _, m := range s.cfg.Menu {
		target := m.Target
		if !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "http://") {
			target = pages.URL(pages.Clean(target))
		}
		add(&v.Menu, m.Title, target)
	}
	return v
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	path := pages.Clean(r.PathValue("path"))
	start := path == ""
	if start {
		path = s.cfg.StartPage
	}
	if !s.allowed(r, toRead) && !s.alwaysReadable(path) {
		s.deny(w, r, toRead)
		return
	}
	p, err := s.store.Page(r.Context(), pages.Key(path))
	if errors.Is(err, store.ErrNotFound) {
		s.missing(w, r, path)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Es gibt je Seite nur eine Adresse, und die Startseite steht unter /.
	want := pages.URL(p.Path)
	if pages.Key(p.Path) == pages.Key(s.cfg.StartPage) {
		want = "/"
	}
	if r.URL.EscapedPath() != want && !sameURL(r.URL.EscapedPath(), want) {
		if r.URL.RawQuery != "" {
			want += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, want, http.StatusFound)
		return
	}

	v := s.newView(r, p.Title)
	if want == "/" {
		v.Title = ""
	}
	var last versions.Change
	if f, ok := s.wiki.Versions.File(p.ID); ok {
		last, _ = s.wiki.Versions.Change(f.Nr)
	}
	// Eigenschaften und verlinkte Seiten kommen aus dem Überblick und können
	// sich ändern, ohne dass die Seite selbst gespeichert wird.
	if s.allowed(r, toRead) {
		v.Linked = s.linked(p.Path, session(r).Display.Merge, maxLinked)
		if !pages.IsSystem(p.Path) {
			v.Backlinks = "/-/verweise" + pages.URL(p.Path)
			v.Net, v.NetWidth = "/-/netz"+pages.URL(p.Path), netWidth(r)
		}
	}
	if known := s.wiki.Catalog().Page(p.ID); known != nil {
		v.Props = s.propViews(r, known.Kind, known.Props)
	}
	talking := s.allowed(r, toRead) && s.commentable(p.Path)
	var talked int64
	if talking {
		talked = s.talk.State(p.ID).Rev
	}
	around := sha256.Sum256(fmt.Appendf(nil, "%v|%v|%d", v.Linked, v.Props, talked))
	etag := fmt.Sprintf(`"%s-%s-%d-%s%t%t%d%s%s-%x"`, p.ETag, s.shell, last.Nr, v.Theme, v.SidebarOff, v.ContentsOff, v.NetWidth, v.Who.key(), noticeKey(r), around[:6])
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache") // behalten, aber vor jeder Anzeige nachfragen
	w.Header().Set("Vary", "Cookie")
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if k, ok := s.cfg.KindOf(p.Path); ok {
		v.Kind = k.Name
	}
	if talking {
		if v.Comments, err = s.comments(r, p.ID, p.Path); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	v.Path = p.Path
	v.Description = p.Description
	v.Content = template.HTML(p.HTML) //nolint:gosec // in markup geprüft und bereinigt
	v.Headings = toc(p.Headings)
	v.Actions = s.pageActions(r, p.Path)
	v.Data = last
	s.render(w, r, http.StatusOK, "seite.html", v)
}

func noticeKey(r *http.Request) string {
	if key := r.URL.Query().Get("hinweis"); notices[key] != "" {
		return key
	}
	return ""
}

// sameURL vergleicht Adressen unabhängig davon, welche Zeichen der Browser
// verschlüsselt hat.
func sameURL(a, b string) bool {
	x, err1 := url.PathUnescape(a)
	y, err2 := url.PathUnescape(b)
	return err1 == nil && err2 == nil && x == y
}

func etagMatches(header, etag string) bool {
	for _, h := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(h), "W/") == etag {
			return true
		}
	}
	return false
}

func pageNumber(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("blatt"))
	if err != nil || n < 1 || n > 1_000_000 {
		return 1
	}
	return n
}

func (v *view) paginateBy(total, page, size int) {
	v.Total = total
	if page > 1 {
		v.Prev = "?blatt=" + strconv.Itoa(page-1)
	}
	if page*size < total {
		v.Next = "?blatt=" + strconv.Itoa(page+1)
	}
}

// missingPage erklärt, warum es eine Seite nicht gibt.
type missingPage struct {
	CreateURL  string
	Backlinks  string // Seiten, die schon darauf verweisen
	References int
	FilesURL   string           // Anhänge, die ohne die Seite noch da sind
	Gone       *versions.Change // letzte Änderung an der früheren Seite
	NewPath    string           // leer, wenn sie gelöscht wurde
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request, path string) {
	title := "Adresse nicht gefunden"
	if path != "" {
		title = pages.Base(path)
	}
	v := s.newView(r, title)
	v.Path = path
	if path != "" {
		m := missingPage{}
		if clean, err := pages.Sanitize(path); err == nil && clean == path && s.mayEdit(r, path) {
			m.CreateURL = "/-/bearbeiten" + pages.URL(path)
		}
		if s.allowed(r, toRead) && len(s.wiki.Attachments(path)) > 0 {
			m.FilesURL = "/-/anhaenge" + pages.URL(path)
		}
		if s.allowed(r, toRead) {
			m.References = len(s.wiki.Catalog().References(path))
			m.Backlinks = "/-/verweise" + pages.URL(path)
		}
		if id, ok := s.wiki.Versions.FindDeleted(path); ok {
			if h := s.wiki.Versions.History(id); len(h) > 0 {
				c, f, _ := s.wiki.Versions.At(id, h[len(h)-1])
				m.Gone, m.NewPath = &c, f.NewPath
			}
		}
		v.Data = m
	}
	s.render(w, r, http.StatusNotFound, "fehlt.html", v)
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // der Browser hat die Verbindung schon beendet
	}
	slog.Error("Anfrage fehlgeschlagen", "adresse", r.URL.Path, "fehler", err)
	s.render(w, r, http.StatusInternalServerError, "fehler.html", s.newView(r, "Das hat nicht geklappt"))
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, v *view) {
	var buf bytes.Buffer // erst fertig bauen, damit ein Fehler keine halbe Seite schickt
	if err := s.tmpl.ExecuteTemplate(&buf, name, v); err != nil {
		slog.Error("Vorlage fehlerhaft", "vorlage", name, "fehler", err)
		http.Error(w, "Interner Fehler", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-store")
	}
	if status != http.StatusOK || v.NoIndex {
		h.Set("X-Robots-Tag", "noindex")
	}
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	if err := s.store.Ping(ctx); err != nil {
		http.Error(w, "Datenbank nicht erreichbar", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}
