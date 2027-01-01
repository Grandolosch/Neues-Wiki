package web

import (
	"archive/zip"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/properties"
	"github.com/Grandolosch/Neues-Wiki/internal/talk"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

const (
	mostWanted     = 50
	brokenPerPage  = 100
	emptyPagesShow = 500
)

type emptyPage struct {
	ID              int64
	Path            string
	Props, Files    int
	Children, Links int
}

type wantedPage struct {
	Path, Backlinks string
	Pages, Places   int
}

type brokenLink struct {
	From, URL, Target, Why string
	Line                   int
}

var linkToSection = regexp.MustCompile(`\[\[([^\[\]\n]*#[^\[\]\n]*)\]\]`)

func (s *Server) maintenance(w http.ResponseWriter, r *http.Request) {
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		err := s.deleteEmpty(r)
		if err == nil {
			s.redirect(w, r, "/-/wartung", "entfernt")
			return
		}
		trouble, status = problem(r, err)
	}
	c := s.wiki.Catalog()
	empty := s.emptyPages(c)
	var wanted []wantedPage
	for _, m := range c.Missing() {
		p := wantedPage{Path: m.Path, Backlinks: "/-/verweise" + pages.URL(m.Path)}
		for _, ref := range c.References(m.Path) {
			p.Pages++
			p.Places += len(ref.Places)
		}
		wanted = append(wanted, p)
	}
	slices.SortStableFunc(wanted, func(a, b wantedPage) int {
		return cmp.Or(cmp.Compare(b.Pages, a.Pages), cmp.Compare(b.Places, a.Places))
	})
	broken := s.brokenLinks(c)

	drafts, err := s.draftRows(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	show := r.URL.Query().Get("analyse")
	if r.Method == http.MethodPost {
		show = "leer"
	}
	v := s.newView(r, "Wartung")
	page := pageNumber(r)
	v.paginateBy(len(broken), page, brokenPerPage)
	from := min((page-1)*brokenPerPage, len(broken))
	v.keepQuery(r)
	v.NoIndex, v.Problem = true, trouble
	v.Data = map[string]any{
		"Drafts": drafts, "Show": show,
		"Empty": empty[:min(len(empty), emptyPagesShow)], "EmptyAll": len(empty),
		"Wanted": wanted[:min(len(wanted), mostWanted)], "WantedAll": len(wanted),
		"Broken": broken[from:min(len(broken), from+brokenPerPage)],
	}
	s.render(w, r, status, "wartung.html", v)
}

func (s *Server) emptyPages(c *catalog.Catalog) []emptyPage {
	var out []emptyPage
	for _, p := range c.Pages() {
		if _, body := properties.Split(p.Text); strings.TrimSpace(body) == "" && p.Kind != catalog.System {
			out = append(out, emptyPage{ID: p.ID, Path: p.Path, Props: len(p.Props), Files: len(s.wiki.Versions.Attachments(p.ID)), Links: len(c.References(p.Path))})
		}
	}
	return out
}

func (s *Server) deleteEmpty(r *http.Request) error {
	_ = r.ParseForm()
	if len(r.PostForm["seite"]) == 0 {
		return wiki.UserError("Bitte wähle mindestens eine Seite aus.")
	}
	still := map[int64]bool{}
	for _, p := range s.emptyPages(s.wiki.Catalog()) {
		still[p.ID] = true
	}
	for _, v := range r.PostForm["seite"] {
		id, _ := strconv.ParseInt(v, 10, 64)
		if !still[id] {
			return wiki.UserError("Eine der Seiten hat inzwischen einen Text oder ist schon gelöscht. Die Liste ist jetzt aktuell.")
		}
		if _, err := s.wiki.Delete(r.Context(), s.author(r), id, "Leere Seite gelöscht", false, false); err != nil {
			return err
		}
	}
	return nil
}

// brokenLinks findet Links auf Seiten oder Überschriften, die es nicht gibt.
func (s *Server) brokenLinks(c *catalog.Catalog) []brokenLink {
	names := map[string]int{} // so viele Seiten heißen ohne ihren Ordner gleich
	for _, p := range c.Pages() {
		names[pages.Key(pages.Base(p.Path))]++
	}
	var out []brokenLink
	for _, p := range c.Pages() {
		if p.Kind == catalog.System {
			continue // dort stehen Beispiele
		}
		for _, l := range p.Links {
			if c.Find(l.Path) != nil {
				continue
			}
			why := "Seite fehlt"
			if n := names[l.Key]; n > 1 {
				why = fmt.Sprintf("nicht eindeutig, %d Seiten heißen so", n)
			}
			for _, pl := range l.Places {
				out = append(out, brokenLink{p.Path, s.pageURL(p.Path) + "#" + markup.PlacePrefix + strconv.Itoa(pl.Nr), l.Path, why, pl.Line})
			}
		}
		if !strings.Contains(p.Text, "#") {
			continue
		}
		for _, at := range linkToSection.FindAllStringSubmatchIndex(p.Text, -1) {
			inner := strings.ReplaceAll(p.Text[at[2]:at[3]], `\|`, "|")
			target := inner
			if i := strings.LastIndexByte(inner, '|'); s.cfg().LabelFirst && i >= 0 {
				target = inner[i+1:]
			} else if !s.cfg().LabelFirst {
				target, _, _ = strings.Cut(inner, "|")
			}
			name, section, ok := strings.Cut(target, "#")
			if !ok {
				continue
			}
			to := p
			if pages.Clean(name) != "" {
				path, exists := s.wiki.Resolve(name)
				if !exists {
					continue // schon oben gezählt
				}
				to = c.Find(path)
			}
			slug := markup.Slug(section)
			if to == nil || slices.ContainsFunc(to.Headings, func(h markup.Heading) bool { return h.ID == slug }) {
				continue
			}
			out = append(out, brokenLink{p.Path, s.pageURL(p.Path), to.Path + "#" + strings.TrimSpace(section), "Überschrift fehlt", strings.Count(p.Text[:at[0]], "\n") + 1})
		}
	}
	return out
}

// finding ist ein Ergebnis der Sicherheitsprüfung.
type finding struct {
	Level            string // hoch, mittel, gering oder gut
	Title, Text, URL string
}

var findingOrder = []string{"hoch", "mittel", "gering", "gut"}

func (s *Server) findings(r *http.Request) []finding {
	var out []finding
	check := func(bad bool, level, title, text, url, good string) {
		if bad {
			out = append(out, finding{level, title, text, url})
		} else if good != "" {
			out = append(out, finding{"gut", good, "", url})
		}
	}
	set, mails := s.users.Settings(), s.users.MailConfig()
	address, _ := url.Parse(s.address)
	host := address.Hostname()
	local := host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1" || host == "::1"
	among := func(public, private string) string {
		if local {
			return private
		}
		return public
	}
	check(address.Scheme != "https" && !local, "hoch", "Die Verbindung ist nicht verschlüsselt", "Passwörter und Texte gehen lesbar durchs Netz. Trage in der Datei .env eine Adresse mit https ein, wie es die Anleitung für den Server beschreibt.", "",
		among("Die Verbindung ist mit HTTPS verschlüsselt", "Das Wiki ist nur für diesen Rechner eingerichtet"))
	password := s.store.Pool().Config().ConnConfig.Password
	check(password == "nurlokal" || password == "wiki" || password == "", among("mittel", "gering"), "Die Datenbank hat das voreingestellte Passwort", "Sie ist von außen nicht erreichbar. Auf einem Server gehört trotzdem ein eigenes Passwort in die Datei .env, und zwar vor dem ersten Start.", "", "Die Datenbank hat ein eigenes Passwort")
	check(!s.proxy && !local, "mittel", "Der Webserver davor ist nicht eingetragen", "Ohne WIKI_HINTER_PROXY zählen alle Besucher als ein Anschluss. Die Sperre nach falschen Passwörtern trifft dann alle zugleich.", "", "")
	level := "gering"
	if !set.Confirm {
		level = "hoch"
	} else if !local {
		level = "mittel"
	}
	if local && level == "hoch" {
		level = "mittel"
	}
	check(set.Registration && set.AutoApprove, level, "Jeder kann sich registrieren und sofort Seiten ändern", "Schalte die sofortige Freigabe ab, oder verlange wenigstens eine bestätigte E-Mail-Adresse.", "/-/berechtigungen", "Neue Konten brauchen eine Freigabe zum Schreiben")
	check(set.Registration && !set.Confirm && !local, "gering", "E-Mail-Adressen werden nicht bestätigt", "So lassen sich Konten mit fremden Adressen anlegen.", "/-/berechtigungen", "")
	check(set.Read == accounts.Visitor && !local, "gering", "Alle können ohne Anmeldung lesen", "Das ist in Ordnung, wenn das Wiki öffentlich sein soll. Bedenke dabei Angaben über lebende Personen.", "/-/berechtigungen", "")
	check(mails.Host != "" && mails.Security == "keine", "mittel", "E-Mails gehen unverschlüsselt an den Postausgang", "Damit ist auch dessen Passwort lesbar. Wähle STARTTLS oder TLS.", "/-/mail", "")
	check(!s.mailer.Ready(), "gering", "Es ist kein E-Mail-Versand eingerichtet", "Wer sein Passwort vergisst, kommt nur mit Hilfe eines Admins wieder hinein.", "/-/mail", "Der E-Mail-Versand ist eingerichtet")

	backups, err := s.backup.List()
	old := err != nil || len(backups) == 0 || time.Since(backups[0].Time) > 48*time.Hour
	check(s.backup.Failed() != nil, "hoch", "Die letzte Sicherung ist gescheitert", "Die Ursache steht auf der Seite „Sicherungen“.", "/-/sicherungen", "")
	check(old && s.backup.Failed() == nil, "hoch", "Es gibt keine Sicherung aus den letzten zwei Tagen", "Starte jetzt eine und sieh nach, ob sie gelingt.", "/-/sicherungen", "")
	if !old && s.backup.Failed() == nil {
		check(false, "", "", "", "/-/sicherungen", "Die letzte Sicherung ist gelungen und geprüft")
	}

	if users, err := s.users.Users(r.Context()); err == nil {
		admins := 0
		for _, u := range users {
			if u.Admin {
				admins++
			}
		}
		check(admins > 5, "gering", fmt.Sprintf("%d Konten sind Admins", admins), "Je weniger Admins, desto weniger kann ein gestohlenes Passwort anrichten.", "/-/benutzer", "")
		check(admins == 1, "gering", "Es gibt nur einen Admin", "Fällt er aus, kommt niemand mehr an die Verwaltung. Ein zweites Adminkonto hilft.", "/-/benutzer", "")
	}
	check(len(s.wiki.Deviations()) > 0, "mittel", "Dateien wurden außerhalb des Wikis geändert", "Prüfe, ob du das warst.", "/-/abweichungen", "Alle Dateien stimmen mit dem Versionsspeicher überein")
	check(s.look().JS != "", "gering", "Ein Zusatzmodul läuft auf jeder Seite", "Es darf alles, was der angemeldete Benutzer darf. Nimm nur Code, dem du vertraust: daten/anpassung/"+customJS, "", "")
	for _, p := range s.cfg().FooterPages {
		page := s.wiki.Catalog().Find(p)
		check(!local && (page == nil || strings.Contains(page.Text, "Hier steht später")), "mittel", "„"+pages.Base(p)+"“ ist noch nicht ausgefüllt", "Für ein öffentliches Wiki sind diese Angaben meist vorgeschrieben.", pages.URL(pages.Clean(p)), "")
	}
	slices.SortStableFunc(out, func(a, b finding) int {
		return slices.Index(findingOrder, a.Level) - slices.Index(findingOrder, b.Level)
	})
	return out
}

func (s *Server) security(w http.ResponseWriter, r *http.Request) {
	list := s.findings(r)
	bad := 0
	for _, f := range list {
		if f.Level != "gut" {
			bad++
		}
	}
	s.form(w, r, http.StatusOK, "Sicherheitsprüfung", "", "sicherheit.html", map[string]any{"List": list, "Bad": bad})
}

// download packt alle Seiten als Textdateien.
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	c := s.wiki.Catalog()
	if r.Method == http.MethodGet {
		n, err := s.talk.Count(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.form(w, r, http.StatusOK, "Wiki herunterladen", "", "herunterladen.html", map[string]any{"Pages": len(c.Pages()), "Comments": n})
		return
	}
	var threads map[int64][]talk.Thread
	if r.PostFormValue("kommentare") != "" {
		var err error
		if threads, err = s.talk.Everything(r.Context()); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	// Erst als Datei: So hat der Browser eine Größe, und ein langsamer
	// Empfänger hält nichts auf.
	tmp, err := os.CreateTemp(s.temp, ".herunterladen-*")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	if err := s.pack(tmp, c, threads); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Minute)); err != nil {
		slog.Debug("Frist nicht gesetzt", "fehler", err)
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="wiki-`+time.Now().In(s.loc).Format("2006-01-02")+`.zip"`)
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, tmp)
}

type packedComment struct {
	Page    string    `json:"seite"`
	Nr      int64     `json:"nummer"`
	Answers int64     `json:"antwort_auf,omitempty"`
	Author  string    `json:"autor,omitempty"`
	Time    time.Time `json:"zeit"`
	Edited  bool      `json:"bearbeitet,omitempty"`
	Deleted bool      `json:"geloescht,omitempty"`
	Text    string    `json:"text,omitempty"`
}

func (s *Server) pack(to io.Writer, c *catalog.Catalog, threads map[int64][]talk.Thread) error {
	z := zip.NewWriter(to)
	add := func(name, text string) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, text)
		return err
	}
	for _, p := range c.Pages() {
		if err := add("seiten/"+p.Path+".md", p.Text); err != nil {
			return err
		}
	}
	if threads != nil {
		ids := make([]int64, 0, len(threads))
		for id := range threads {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		all := []packedComment{}
		for _, id := range ids {
			path, live := s.wiki.Versions.PagePath(id)
			if path == "" {
				path = fmt.Sprintf("Unbekannte Seite %d", id)
			} else if !live {
				path = fmt.Sprintf("%s (gelöscht, %d)", path, id)
			}
			var b strings.Builder
			fmt.Fprintf(&b, "# Kommentare zu %s\n", path)
			for _, t := range threads[id] {
				for i, k := range append([]talk.Comment{t.Comment}, t.Replies...) {
					out := packedComment{Page: path, Nr: k.ID, Answers: k.Answers, Time: k.Created, Deleted: k.Deleted}
					mark := "##"
					if i > 0 {
						mark = "###"
					}
					if k.Deleted {
						fmt.Fprintf(&b, "\n%s %s\n\nDieser Kommentar wurde gelöscht.\n", mark, k.Created.In(s.loc).Format("02.01.2006, 15:04"))
					} else {
						out.Author, out.Text, out.Edited = k.Author, k.Text, k.Edited
						note := ""
						if k.Edited {
							note = " (bearbeitet)"
						}
						fmt.Fprintf(&b, "\n%s %s, %s%s\n\n%s\n", mark, k.Author, k.Created.In(s.loc).Format("02.01.2006, 15:04"), note, k.Text)
					}
					all = append(all, out)
				}
			}
			if err := add("kommentare/"+path+".md", b.String()); err != nil {
				return err
			}
		}
		raw, err := json.MarshalIndent(all, "", "  ")
		if err != nil {
			return err
		}
		if err := add("kommentare.json", string(raw)); err != nil {
			return err
		}
	}
	return z.Close()
}
