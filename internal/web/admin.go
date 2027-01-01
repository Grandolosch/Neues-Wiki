package web

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/mail"
	"github.com/Grandolosch/Neues-Wiki/internal/textdiff"
)

const editsPerPage = 20

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

type userGroup struct {
	accounts.Group
	Users []accounts.User
}

func (s *Server) userList(w http.ResponseWriter, r *http.Request) { s.showUsers(w, r, nil) }

func (s *Server) showUsers(w http.ResponseWriter, r *http.Request, trouble error) {
	users, err := s.users.Users(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.users.Groups(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sort := r.URL.Query().Get("sortierung")
	switch sort { // nach Namen sind sie schon sortiert
	case "datum":
		slices.SortStableFunc(users, func(a, b accounts.User) int { return b.Created.Compare(a.Created) })
	case "status":
		slices.SortStableFunc(users, func(a, b accounts.User) int { return cmp.Compare(b.Level(), a.Level()) })
	case "email":
		slices.SortStableFunc(users, func(a, b accounts.User) int {
			return strings.Compare(strings.ToLower(a.Email), strings.ToLower(b.Email))
		})
	default:
		sort = "name"
	}
	groups := make([]userGroup, 0, len(list)+1)
	for _, g := range append(list, accounts.Group{Name: "Ohne Gruppe"}) {
		ug := userGroup{Group: g}
		for _, u := range users {
			if u.GroupID == g.ID {
				ug.Users = append(ug.Users, u)
			}
		}
		groups = append(groups, ug)
	}
	text, status := "", http.StatusOK
	if trouble != nil {
		text, status = problem(r, trouble)
	}
	s.form(w, r, status, "Benutzerverwaltung", text, "benutzer.html", map[string]any{"Groups": groups, "All": list, "Sort": sort, "Total": len(users)})
}

func (s *Server) groups(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PostFormValue("gruppe"), 10, 64)
	var err error
	notice := "geaendert"
	switch r.PostFormValue("tun") {
	case "loeschen":
		notice, err = "entfernt", s.users.DeleteGroup(r.Context(), id)
	default:
		if id == 0 {
			notice = "angelegt"
		}
		err = s.users.SaveGroup(r.Context(), id, r.PostFormValue("name"))
	}
	if err != nil {
		s.showUsers(w, r, err)
		return
	}
	s.redirect(w, r, "/-/benutzer", notice)
}

// setUserField speichert eine einzelne Angabe aus der Benutzerliste sofort.
func (s *Server) setUserField(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Field string
		On    bool
		Group int64
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.users.SetField(r.Context(), pathID(r), in.Field, in.On, in.Group); err != nil {
		text, status := problem(r, err)
		writeJSON(w, status, map[string]string{"error": text})
		return
	}
	u, err := s.users.User(r.Context(), pathID(r))
	if err != nil {
		text, status := problem(r, err)
		writeJSON(w, status, map[string]string{"error": text})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approved": u.Approved, "admin": u.Admin, "group": u.GroupID})
}

// user legt ein Konto an oder bearbeitet es.
func (s *Server) user(w http.ResponseWriter, r *http.Request) { s.showUser(w, r, nil) }

func (s *Server) showUser(w http.ResponseWriter, r *http.Request, trouble error) {
	var u accounts.User
	title := "Benutzer anlegen"
	if r.PathValue("id") != "neu" {
		var err error
		if u, err = s.users.User(r.Context(), pathID(r)); err != nil {
			s.notFound(w, r, "")
			return
		}
		title = u.Name
	}
	if r.Method == http.MethodPost && trouble == nil {
		u.Name, u.Email = r.PostFormValue("name"), r.PostFormValue("email")
		u.Confirmed, u.Approved, u.Admin = r.PostFormValue("bestaetigt") != "", r.PostFormValue("freigegeben") != "", r.PostFormValue("admin") != ""
		u.GroupID, _ = strconv.ParseInt(r.PostFormValue("gruppe"), 10, 64)
		notice := "geaendert"
		if u.ID == 0 {
			notice = "angelegt"
		}
		if _, trouble = s.users.SaveUser(r.Context(), u, r.PostFormValue("passwort")); trouble == nil {
			s.redirect(w, r, "/-/benutzer", notice)
			return
		}
	}
	groups, err := s.users.Groups(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	text, status := "", http.StatusOK
	if trouble != nil {
		text, status = problem(r, trouble)
	}
	s.form(w, r, status, title, text, "benutzer1.html", map[string]any{
		"User": u, "Groups": groups, "Self": u.ID == session(r).ID, "Mail": s.mailer.Ready(),
	})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	err := error(accounts.Problem("Bitte bestätige das Löschen mit dem Häkchen."))
	if r.PostFormValue("sicher") != "" {
		err = s.users.DeleteUser(r.Context(), pathID(r), session(r).ID)
	}
	if err != nil {
		s.showUser(w, r, err)
		return
	}
	s.redirect(w, r, "/-/benutzer", "entfernt")
}

// editItem fasst aufeinanderfolgende Änderungen eines Kontos an einer Seite
// zusammen.
type editItem struct {
	File        fileItem
	First, Last int
	Count       int
	Newest      changeItem
	Rows        []textdiff.Row
}

func (s *Server) userEdits(w http.ResponseWriter, r *http.Request) {
	u, err := s.users.User(r.Context(), pathID(r))
	if err != nil {
		s.notFound(w, r, "")
		return
	}
	var items []editItem
	latest := map[int64]int{} // Seite → ihr jüngster Eintrag in items, solange niemand sonst dazwischen war
	for nr := s.wiki.Versions.Head(); nr > 0; nr-- {
		c, _ := s.wiki.Versions.Change(nr)
		for _, f := range c.Files {
			i, open := latest[f.ID]
			switch {
			case c.User != u.ID:
				delete(latest, f.ID)
			case open && i == len(items)-1:
				it := &items[i]
				it.First, it.Count = nr, it.Count+1
				it.File.OldPath, it.File.OldHash = f.OldPath, f.OldHash
			default:
				latest[f.ID] = len(items)
				items = append(items, editItem{File: fileItem{FileChange: f}, First: nr, Last: nr, Count: 1, Newest: changeItem{Change: c}})
			}
		}
	}
	v := s.newView(r, "Bearbeitungen von "+u.Name)
	page := pageNumber(r)
	v.paginateBy(len(items), page, editsPerPage)
	first := min(len(items), (page-1)*editsPerPage)
	items = items[first:min(len(items), first+editsPerPage)]
	for i := range items {
		it := &items[i]
		it.File = s.item(it.File.FileChange)
		if it.File.Owner != 0 {
			continue
		}
		if it.Rows, err = s.diff(it.File.OldHash, it.File.NewHash); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	v.NoIndex, v.Data = true, map[string]any{"User": u, "Items": items}
	s.render(w, r, http.StatusOK, "bearbeitungen.html", v)
}

func (s *Server) requests(w http.ResponseWriter, r *http.Request) {
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		id, _ := strconv.ParseInt(r.PostFormValue("anfrage"), 10, 64)
		err := s.users.Decide(r.Context(), id, r.PostFormValue("tun") == "annehmen", r.PostFormValue("grund"))
		if err == nil {
			s.redirect(w, r, "/-/anfragen", "beantwortet")
			return
		}
		trouble, status = problem(r, err)
	}
	list, err := s.users.OpenRequests(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.form(w, r, status, "Rechteanfragen", trouble, "anfragen.html", list)
}

func (s *Server) permissions(w http.ResponseWriter, r *http.Request) {
	set := s.users.Settings()
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		on := func(name string) bool { return r.PostFormValue(name) != "" }
		read, err1 := strconv.Atoi(r.PostFormValue("lesen"))
		write, err2 := strconv.Atoi(r.PostFormValue("schreiben"))
		upload, err3 := strconv.Atoi(r.PostFormValue("hochladen"))
		set = accounts.Settings{
			Read: accounts.Level(read), Write: accounts.Level(write), Upload: accounts.Level(upload), Registration: on("registrierung"), Confirm: on("bestaetigen"),
			AutoApprove: on("sofort"), MailNew: on("mail_neu"), MailRequest: on("mail_anfrage"), MailApproved: on("mail_freigabe"),
			Recipients: strings.FieldsFunc(r.PostFormValue("empfaenger"), func(c rune) bool { return strings.ContainsRune(" ,;\r\n\t", c) }),
		}
		err := error(accounts.Problem("Bitte wähle alle drei Stufen aus."))
		if err1 == nil && err2 == nil && err3 == nil {
			err = s.users.SetSettings(r.Context(), set)
		}
		if err == nil {
			s.redirect(w, r, "/-/berechtigungen", "geaendert")
			return
		}
		trouble, status = problem(r, err)
	}
	s.form(w, r, status, "Berechtigungen und Registrierung", trouble, "berechtigungen.html", map[string]any{
		"Set": set, "Recipients": strings.Join(set.Recipients, "\n"), "Mail": s.mailer.Ready(),
	})
}

func (s *Server) mailSettings(w http.ResponseWriter, r *http.Request) {
	c := s.users.MailConfig()
	saved := c
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		var err error
		notice := "geaendert"
		if r.PostFormValue("tun") == "test" {
			notice = "testmail"
			err = mail.Send(r.Context(), c, mail.Message{To: session(r).Email, Subject: "Testmail von " + s.cfg().Name, Text: "Der E-Mail-Versand funktioniert."})
			if err != nil {
				err = accounts.Problem("Die Testmail ließ sich nicht verschicken: " + err.Error())
			}
		} else {
			port, _ := strconv.Atoi(r.PostFormValue("anschluss"))
			c = mail.Config{
				Host: strings.TrimSpace(r.PostFormValue("server")), Port: port, Security: r.PostFormValue("sicherheit"),
				User: strings.TrimSpace(r.PostFormValue("benutzer")), Password: r.PostFormValue("passwort"),
				From: strings.TrimSpace(r.PostFormValue("absender")), FromName: strings.TrimSpace(r.PostFormValue("absendername")),
			}
			if c.Password == "" && c.Host == saved.Host && c.User == saved.User {
				c.Password = saved.Password
			}
			if c.User != "" && c.Password == "" {
				// Sonst ließe sich das gespeicherte Passwort an einen fremden Server schicken.
				err = accounts.Problem("Bitte gib das Passwort des Postausgangs ein.")
			} else {
				err = s.users.SetMailConfig(r.Context(), c)
			}
		}
		if err == nil {
			s.redirect(w, r, "/-/mail", notice)
			return
		}
		trouble, status = problem(r, err)
	}
	if c.Port == 0 {
		c.Port, c.Security = 587, "starttls"
	}
	s.form(w, r, status, "E-Mail-Einstellungen", trouble, "mail.html", map[string]any{
		"C": c, "Ready": saved.Ready(), "HasPassword": saved.Password != "", "Failure": s.mailer.LastFailure(),
	})
}

func (s *Server) backups(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if !s.backup.Running() {
			go func() { _, _ = s.backup.Run(context.WithoutCancel(r.Context())) }() // Fehler stehen danach auf der Seite
		}
		s.redirect(w, r, "/-/sicherungen", "sicherung")
		return
	}
	list, err := s.backup.List()
	trouble := ""
	if err != nil {
		trouble = "Der Ordner für Sicherungen ist nicht lesbar: " + err.Error()
	}
	s.form(w, r, http.StatusOK, "Sicherungen", trouble, "sicherungen.html", map[string]any{
		"List": list, "Running": s.backup.Running(), "Failure": s.backup.Failed(),
	})
}
