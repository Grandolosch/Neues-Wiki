package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
)

type loginForm struct {
	Next, Name, Email string
	Stay              bool
	Unconfirmed       bool
	Mail              bool // das Wiki kann E-Mails verschicken
}

func (s *Server) loginForm(r *http.Request) loginForm {
	next := r.URL.Query().Get("weiter")
	if r.Method == http.MethodPost {
		next = r.PostFormValue("weiter")
	}
	return loginForm{
		Next: safeTarget(next), Name: r.PostFormValue("name"), Email: r.PostFormValue("email"),
		Stay: r.PostFormValue("bleiben") != "", Mail: s.mailer.Ready(),
	}
}

// form zeigt ein Formular ohne Seitenmenü, das nicht gespeichert werden soll.
func (s *Server) form(w http.ResponseWriter, r *http.Request, status int, title, trouble, name string, data any) {
	v := s.newView(r, title)
	v.NoIndex, v.Problem, v.Data = true, trouble, data
	s.render(w, r, status, name, v)
}

// signIn setzt das Cookie und leitet weiter. Eine frühere Anmeldung in
// diesem Browser endet dabei.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request, secret string, stay bool, target, notice string) {
	if a := session(r); a.ID != 0 {
		if err := s.users.Logout(r.Context(), a); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.setCookie(w, secret, stay, time.Now().Add(30*24*time.Hour))
	s.redirect(w, r, target, notice)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	f := s.loginForm(r)
	if r.Method == http.MethodGet {
		if session(r).ID != 0 {
			http.Redirect(w, r, f.Next, http.StatusSeeOther)
			return
		}
		s.form(w, r, http.StatusOK, "Anmelden", "", "anmelden.html", f)
		return
	}
	secret, err := s.users.Login(r.Context(), f.Email, r.PostFormValue("passwort"), s.clientAddr(r), f.Stay)
	if err != nil {
		f.Unconfirmed = err == accounts.ErrUnconfirmed //nolint:errorlint // ein fester Text, nie eingepackt
		text, status := problem(r, err)
		s.form(w, r, status, "Anmelden", text, "anmelden.html", f)
		return
	}
	s.signIn(w, r, secret, f.Stay, f.Next, "angemeldet")
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if a := session(r); a.ID != 0 {
		if err := s.users.Logout(r.Context(), a); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.setCookie(w, "", false, time.Time{})
	// Auch der Zurück-Knopf soll keine Seiten des Kontos mehr zeigen.
	w.Header().Set("Clear-Site-Data", `"cache"`)
	http.Redirect(w, r, "/?hinweis=abgemeldet", http.StatusSeeOther)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	f := s.loginForm(r)
	if s.users.Started() && !s.users.Settings().Registration {
		s.form(w, r, http.StatusForbidden, "Registrieren", "Die Registrierung ist abgeschaltet.", "anmelden.html", f)
		return
	}
	if r.Method == http.MethodGet {
		s.form(w, r, http.StatusOK, "Registrieren", "", "registrieren.html", f)
		return
	}
	secret, err := s.users.Register(r.Context(), accounts.Registration{
		Name: f.Name, Email: f.Email, Password: r.PostFormValue("passwort"), Repeat: r.PostFormValue("wiederholung"),
	}, s.clientAddr(r))
	if err != nil {
		text, status := problem(r, err)
		s.form(w, r, status, "Registrieren", text, "registrieren.html", f)
		return
	}
	if secret == "" {
		s.message(w, r, "Fast fertig", "Wir haben dir eine E-Mail geschickt. Öffne den Link darin, um deine Adresse zu bestätigen. Danach kannst du dich anmelden.")
		return
	}
	s.signIn(w, r, secret, false, f.Next, "willkommen")
}

// message zeigt einen kurzen Text auf einer eigenen Seite.
func (s *Server) message(w http.ResponseWriter, r *http.Request, title, text string) {
	s.form(w, r, http.StatusOK, title, "", "hinweis.html", text)
}

func (s *Server) forgot(w http.ResponseWriter, r *http.Request) {
	f := s.loginForm(r)
	if r.Method == http.MethodPost && f.Mail {
		s.users.ForgotPassword(r.Context(), f.Email)
		s.message(w, r, "Sieh in dein Postfach", "Gibt es zu dieser Adresse ein Konto, bekommst du gleich eine E-Mail mit einem Link. Er gilt 24 Stunden.")
		return
	}
	s.form(w, r, http.StatusOK, "Passwort vergessen", "", "vergessen.html", f)
}

func (s *Server) resend(w http.ResponseWriter, r *http.Request) {
	s.users.ResendConfirmation(r.Context(), r.PostFormValue("email"))
	s.message(w, r, "Sieh in dein Postfach", "Ist deine Adresse noch nicht bestätigt, bekommst du gleich einen neuen Link. Er gilt 48 Stunden.")
}

// useLink löst Links aus E-Mails ein. Das geschieht erst nach einem Klick,
// weil manche Mailprogramme Links von selbst aufrufen.
func (s *Server) useLink(w http.ResponseWriter, r *http.Request) {
	reset := r.URL.Path == "/-/passwort"
	title := "E-Mail-Adresse bestätigen"
	if reset {
		title = "Neues Passwort setzen"
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodGet {
		s.form(w, r, http.StatusOK, title, "", "link.html", map[string]any{"Reset": reset, "Code": r.URL.Query().Get("code")})
		return
	}
	code := r.PostFormValue("code")
	var err error
	if reset {
		var secret string
		if secret, err = s.users.LoginByLink(r.Context(), code); err == nil {
			s.signIn(w, r, secret, false, "/-/konto", "neuespasswort")
			return
		}
	} else if err = s.users.Confirm(r.Context(), code); err == nil {
		s.redirect(w, r, "/-/anmelden", "bestaetigt")
		return
	}
	text, status := problem(r, err)
	s.form(w, r, status, title, text, "link.html", map[string]any{"Reset": reset})
}

func (s *Server) account(w http.ResponseWriter, r *http.Request) {
	a := session(r)
	trouble, status := "", http.StatusOK
	name := a.Name
	if r.Method == http.MethodPost {
		var err error
		notice := "geaendert"
		switch r.PostFormValue("tun") {
		case "name":
			name = r.PostFormValue("name")
			err = s.users.SetName(r.Context(), a.ID, name)
		case "passwort":
			notice = "passwort"
			err = s.users.SetPassword(r.Context(), a, r.PostFormValue("bisher"), r.PostFormValue("passwort"), r.PostFormValue("wiederholung"), s.clientAddr(r))
		case "anzeige":
			err = s.users.SetDisplay(r.Context(), a.ID, s.display(r))
		case "rechte":
			notice = "angefragt"
			err = s.users.RequestAccess(r.Context(), a.User)
		default:
			err = accounts.Problem("Diese Aktion gibt es nicht.")
		}
		if err == nil {
			s.redirect(w, r, r.URL.Path, notice)
			return
		}
		trouble, status = problem(r, err)
	}
	req, err := s.users.LastRequest(r.Context(), a.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	state := "Registriert"
	reason := ""
	switch {
	case a.Admin:
		state = "Administrator"
	case a.Approved:
		state = "Freigegeben"
	case req != nil && req.State == "offen":
		state = "Rechte angefordert"
	case req != nil && req.State == "abgelehnt":
		state, reason = "Rechteanfrage abgelehnt", req.Reason
	}
	title, page := "Account-Einstellungen", "konto.html"
	if r.URL.Path == "/-/wiki-einstellungen" {
		title, page = "Wiki-Einstellungen", "wikieinstellungen.html"
	}
	s.form(w, r, status, title, trouble, page, map[string]any{
		"Name": name, "Email": a.Email, "State": state, "Reason": reason, "Reset": a.Reset, "HasPassword": a.HasPassword,
		"Display": a.Display, "Filters": s.filterChoices(a.Display),
	})
}

// draftRow ist ein Entwurf mit dem Zeitpunkt der letzten Änderung seiner Seite.
type draftRow struct {
	accounts.Draft
	Saved time.Time
}

func (s *Server) draftRows(r *http.Request) ([]draftRow, error) {
	list, err := s.users.Drafts(r.Context(), session(r).ID)
	out := make([]draftRow, len(list))
	for i, d := range list {
		out[i].Draft = d
		if f, ok := s.wiki.Versions.File(d.PageID); ok {
			out[i].Path = f.Path // die Seite kann umbenannt sein
			c, _ := s.wiki.Versions.Change(f.Nr)
			out[i].Saved = c.Time
		}
	}
	return out, err
}

func (s *Server) drafts(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		for _, v := range r.PostForm["entwurf"] {
			page, path, _ := strings.Cut(v, "/")
			id, err := strconv.ParseInt(page, 10, 64)
			if err != nil {
				continue
			}
			if id != 0 {
				path = "" // sonst ginge auch ein Entwurf für eine neue Seite gleichen Namens verloren
			}
			if err := s.users.DropDraft(r.Context(), session(r).ID, id, path); err != nil {
				s.fail(w, r, err)
				return
			}
		}
		s.redirect(w, r, "/-/entwuerfe", "entfernt")
		return
	}
	list, err := s.draftRows(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.form(w, r, http.StatusOK, "Meine Entwürfe", "", "entwuerfe.html", list)
}
