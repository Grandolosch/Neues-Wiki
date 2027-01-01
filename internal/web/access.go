package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

// need ist das Recht, das eine Adresse verlangt.
type need int

const (
	open need = iota // immer erreichbar
	toRead
	signedIn
	toComment // angemeldet und mit Leserecht
	toWrite
	toUpload
	adminOnly
)

type route struct {
	pattern string
	need    need
	handle  http.HandlerFunc
}

// routes nennt alle Adressen des Wikis und das nötige Recht. Alles unter /-/
// gehört dem Wiki selbst, jede andere Adresse ist ein Seitenname.
func (s *Server) routes() []route {
	return []route{
		{"GET " + assetPrefix, open, s.assets.handler().ServeHTTP},
		{"GET /-/gesund", open, s.health},
		{"GET /-/", open, s.oldAddress},
		{"GET /favicon.ico", open, s.icon},
		{"GET /-/bild/{name}", open, s.image},
		{"GET /-/eigen/{name}", open, s.customFile},
		{"GET /-/manifest.webmanifest", open, s.manifest},
		{"GET /robots.txt", open, s.robots},
		{"GET /sitemap.xml", toRead, s.sitemap},
		{"GET /-/hilfe", open, s.help},
		{"GET /-/hilfe/{thema}", open, s.help},
		{"POST /-/api/aufruf", open, s.countView},

		{"GET /.well-known/change-password", open, goTo("/-/konto")},
		{"GET /{path...}", open, s.page}, // prüft selbst, denn Impressum und Datenschutz sind immer lesbar

		{"GET /-/anmelden", open, s.login},
		{"POST /-/anmelden", open, s.login},
		{"POST /-/abmelden", open, s.logout},
		{"GET /-/registrieren", open, s.register},
		{"POST /-/registrieren", open, s.register},
		{"GET /-/passwort-vergessen", open, s.forgot},
		{"POST /-/passwort-vergessen", open, s.forgot},
		{"POST /-/bestaetigung-senden", open, s.resend},
		{"GET /-/passwort", open, s.useLink},
		{"POST /-/passwort", open, s.useLink},
		{"GET /-/bestaetigen", open, s.useLink},
		{"POST /-/bestaetigen", open, s.useLink},

		{"GET /-/alle/{nr}", toRead, s.directory},
		{"GET /-/suche", toRead, s.search},
		{"GET /-/legende", toRead, s.legend},
		{"GET /-/legende/seiten", toRead, s.legendPages},
		{"GET /-/netz", toRead, s.netMap},
		{"GET /-/api/netz", toRead, s.mapData},
		{"GET /-/netz/{path...}", toRead, s.net},
		{"GET /-/api/netz/{path...}", toRead, s.netData},
		{"GET /-/api/vorschlaege", toRead, s.suggest},
		{"GET /-/verweise/{path...}", toRead, s.backlinks},
		{"GET /-/verlinkt/{path...}", toRead, s.linkedPages},
		{"GET /-/quelltext/{path...}", toRead, s.source},
		{"GET /-/aenderungen", toRead, s.changes},
		{"GET /-/aenderungen.rss", toRead, s.feed},
		{"GET /-/aenderungen.atom", toRead, s.feed},
		{"GET /-/verlauf/{path...}", toRead, s.history},
		{"GET /-/aenderung/{nr}", toRead, s.change},
		{"GET /-/vergleich/{id}", toRead, s.compare},
		{"GET /-/version/{id}/{nr}", toRead, s.oldVersion},
		{"GET /-/version/{id}/{nr}/quelltext", toRead, s.oldSource},
		{"GET /-/herkunft/{path...}", toRead, s.blame},

		{"GET /-/einstellungen", signedIn, s.settings},
		{"GET /-/konto", signedIn, s.account},
		{"POST /-/konto", signedIn, s.account},
		{"GET /-/wiki-einstellungen", signedIn, s.account},
		{"POST /-/wiki-einstellungen", signedIn, s.account},
		{"GET /-/meine-kommentare", toComment, s.myComments},
		{"GET /-/meine-aenderungen", toComment, s.myChanges},
		{"GET /-/tickets", signedIn, s.tickets},
		{"GET /-/tickets/neu", signedIn, s.newTicket},
		{"POST /-/tickets/neu", signedIn, s.newTicket},
		{"GET /-/tickets/{id}", signedIn, s.ticket},
		{"POST /-/tickets/{id}", signedIn, s.ticket},

		{"GET /-/obsidian", signedIn, s.devices},
		{"POST /-/obsidian", signedIn, s.devices},
		{"GET /-/obsidian/erweiterung.zip", signedIn, s.plugin},
		{"GET " + syncPrefix, toRead, s.syncState},
		{"POST " + syncPrefix, toWrite, s.syncChanges},
		{"POST " + syncPrefix + "/texte", toRead, s.syncTexts},
		{"GET " + syncPrefix + "/datei/{id}", toRead, s.syncFile},
		{"POST " + syncPrefix + "/datei", toUpload, s.syncUpload},

		{"GET /-/kommentare/{path...}", toRead, s.pageComments},
		{"GET /-/kommentar/{id}", toRead, s.showComment},
		{"POST /-/kommentar/{id}", toComment, s.comment},

		{"GET /-/neu", toWrite, s.create},
		{"GET /-/bearbeiten/{path...}", toWrite, s.edit},
		{"POST /-/api/vorschau", toWrite, s.preview},
		{"POST /-/api/speichern", toWrite, s.save},
		{"POST /-/api/entwurf", toWrite, s.saveDraft},
		{"POST /-/aenderung/{nr}", toWrite, s.revert},
		{"GET /-/entwuerfe", toWrite, s.drafts},
		{"POST /-/entwuerfe", toWrite, s.drafts},

		{"GET /-/datei/{id}/{name}", open, s.file}, // prüft selbst, wie die Seiten
		{"GET /-/fassung/{id}/{nr}/{name}", toRead, s.oldFile},
		{"GET /-/anhaenge/{path...}", toRead, s.files},
		{"GET /-/anhang/{id}", toRead, s.attachment},
		{"GET /-/api/anhaenge/{path...}", toWrite, s.fileList},
		{"GET /-/api/seiten", toWrite, s.pageList},
		{"GET /-/api/werte", toWrite, s.usedValues},
		{"POST /-/anhaenge/{path...}", toUpload, s.upload},
		{"POST /-/api/anhaenge/{path...}", toUpload, s.upload},
		{"POST /-/anhang/{id}", toUpload, s.attachment},

		{"GET /-/umbenennen/{path...}", adminOnly, s.rename},
		{"POST /-/umbenennen/{path...}", adminOnly, s.rename},
		{"GET /-/loeschen/{path...}", adminOnly, s.delete},
		{"POST /-/loeschen/{path...}", adminOnly, s.delete},
		{"GET /-/abweichungen", adminOnly, s.deviations},
		{"POST /-/abweichungen", adminOnly, s.deviations},
		{"GET /-/benutzer", adminOnly, s.userList},
		{"GET /-/benutzer/{id}", adminOnly, s.user},
		{"POST /-/benutzer/{id}", adminOnly, s.user},
		{"POST /-/benutzer/{id}/loeschen", adminOnly, s.deleteUser},
		{"GET /-/benutzer/{id}/bearbeitungen", adminOnly, s.userEdits},
		{"POST /-/api/benutzer/{id}", adminOnly, s.setUserField},
		{"POST /-/gruppen", adminOnly, s.groups},
		{"GET /-/anfragen", adminOnly, s.requests},
		{"POST /-/anfragen", adminOnly, s.requests},
		{"GET /-/berechtigungen", adminOnly, s.permissions},
		{"POST /-/berechtigungen", adminOnly, s.permissions},
		{"GET /-/eigenschaften", adminOnly, s.categories},
		{"POST /-/eigenschaften", adminOnly, s.categories},
		{"POST /-/legende", adminOnly, s.solveLegend},
		{"GET /-/legende/wert", adminOnly, s.legendValue},
		{"POST /-/legende/wert", adminOnly, s.legendValue},
		{"GET /-/legende/region", adminOnly, s.legendRegion},
		{"POST /-/legende/region", adminOnly, s.legendRegion},
		{"GET /-/kommentare", adminOnly, s.allComments},
		{"POST /-/kommentare", adminOnly, s.allComments},
		{"GET /-/einstellungen/{teil}", adminOnly, s.settingsPart},
		{"POST /-/einstellungen/{teil}", adminOnly, s.settingsPart},
		{"GET /-/herunterladen", adminOnly, s.download},
		{"POST /-/herunterladen", adminOnly, s.download},
		{"GET /-/wartung", adminOnly, s.maintenance},
		{"POST /-/wartung", adminOnly, s.maintenance},
		{"GET /-/sicherheit", adminOnly, s.security},
		{"GET /-/statistik", adminOnly, s.statistics},
		{"GET /-/statistik/{teil}", adminOnly, s.statistics},
		{"GET /-/mail", adminOnly, s.mailSettings},
		{"POST /-/mail", adminOnly, s.mailSettings},
		{"GET /-/sicherungen", adminOnly, s.backups},
		{"POST /-/sicherungen", adminOnly, s.backups},
	}
}

func goTo(target string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target, http.StatusFound) }
}

// Handler verteilt die Anfragen und prüft die Rechte.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range s.routes() {
		mux.HandleFunc(rt.pattern, func(w http.ResponseWriter, r *http.Request) {
			if !s.allowed(r, rt.need) {
				s.deny(w, r, rt.need)
				return
			}
			if r.Method == http.MethodPost && rt.need != toUpload && !strings.HasPrefix(r.URL.Path, "/-/api/") {
				r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
			}
			rt.handle(w, r)
		})
	}
	// Fremde Webseiten dürfen im Namen des Benutzers nichts verändern.
	return s.guard(s.watched(http.NewCrossOriginProtection().Handler(s.identify(mux))))
}

type sessionKey struct{}

// session liefert die Anmeldung zu einer Anfrage. Ohne Anmeldung ist sie leer.
func session(r *http.Request) *accounts.Session {
	if a, ok := r.Context().Value(sessionKey{}).(*accounts.Session); ok {
		return a
	}
	return &accounts.Session{}
}

func (s *Server) cookieName() string {
	if s.secure {
		return "__Host-wiki_sitzung"
	}
	return "wiki_sitzung"
}

func (s *Server) setCookie(w http.ResponseWriter, secret string, stay bool, until time.Time) {
	c := &http.Cookie{Name: s.cookieName(), Value: secret, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode}
	if secret == "" {
		c.MaxAge = -1
	} else if stay {
		c.MaxAge = int(time.Until(until) / time.Second)
	}
	http.SetCookie(w, c)
}

// identify stellt fest, wer angemeldet ist.
func (s *Server) identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if secret := bearer(r); secret != "" {
			a, err := s.users.LookupDevice(r.Context(), secret)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if a == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Dieser Schlüssel gilt nicht mehr. Erstelle im Wiki unter „Obsidian“ einen neuen."})
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, a)))
			return
		}
		c, err := r.Cookie(s.cookieName())
		if err == nil && !strings.HasPrefix(r.URL.Path, assetPrefix) {
			a, err := s.users.Lookup(r.Context(), c.Value)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if a != nil {
				if a.Renewed {
					s.setCookie(w, c.Value, a.Stay, a.Expires)
				}
				r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, a))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) allowed(r *http.Request, n need) bool {
	level := session(r).Level()
	switch n {
	case open:
		return true
	case toRead:
		return level >= s.users.Settings().Read
	case signedIn:
		return level >= accounts.Registered
	case toComment:
		return level >= max(accounts.Registered, s.users.Settings().Read)
	case toWrite:
		return level >= s.users.Settings().WriteLevel()
	case toUpload:
		return level >= s.users.Settings().UploadLevel()
	}
	return level >= accounts.Admin
}

// mayEdit meldet, ob jemand diese Seite ändern darf.
func (s *Server) mayEdit(r *http.Request, path string) bool {
	return s.allowed(r, toWrite) && (!pages.IsSystem(path) || s.allowed(r, adminOnly))
}

// alwaysReadable gilt für Impressum, Datenschutz und was sonst in der
// Fußzeile steht.
func (s *Server) alwaysReadable(path string) bool {
	for _, p := range s.cfg().FooterPages {
		if pages.Key(p) == pages.Key(path) {
			return true
		}
	}
	return false
}

func (s *Server) author(r *http.Request) wiki.Author {
	a := session(r)
	return wiki.Author{ID: a.ID, Name: a.Name, System: a.Level() >= accounts.Admin, Upload: s.allowed(r, toUpload)}
}

// deny erklärt, welches Recht fehlt. Genügt dafür eine Anmeldung, geht es
// gleich dorthin.
func (s *Server) deny(w http.ResponseWriter, r *http.Request, n need) {
	a := session(r)
	if strings.HasPrefix(r.URL.Path, "/-/api/") {
		if a.ID == 0 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Du bist nicht mehr angemeldet. Melde dich in einem neuen Tab an und versuche es hier noch einmal."})
		} else {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Dafür fehlt dir das Recht."})
		}
		return
	}
	set := s.users.Settings()
	enough := n == signedIn || (n == toRead || n == toComment) && set.Read <= accounts.Registered
	target := "/-/anmelden"
	if r.Method == http.MethodGet {
		target += "?weiter=" + url.QueryEscape(r.URL.RequestURI())
	}
	if a.ID == 0 && enough && r.Method == http.MethodGet {
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	var why string
	level := accounts.Admin
	switch n {
	case toRead:
		level = set.Read
	case signedIn:
		level = accounts.Registered
	case toComment:
		level = max(accounts.Registered, set.Read)
	case toWrite:
		level = set.WriteLevel()
	case toUpload:
		level = set.UploadLevel()
	}
	switch level {
	case accounts.Registered:
		why = "Dafür musst du angemeldet sein."
	case accounts.Approved:
		why = "Dafür brauchst du ein freigegebenes Konto."
	default:
		why = "Das dürfen nur Admins."
	}
	v := s.newView(r, "Kein Zugriff")
	back := "/"
	if u, err := url.Parse(r.Referer()); err == nil && u.Host == r.Host {
		back = safeTarget(u.RequestURI())
	}
	v.NoIndex = true
	v.Data = map[string]any{"Why": why, "Login": target, "Back": back}
	s.render(w, r, http.StatusForbidden, "recht.html", v)
}

// safeTarget lässt nur Ziele innerhalb des Wikis zu.
func safeTarget(target string) string {
	u, err := url.Parse(target)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") ||
		strings.ContainsAny(target, "\\\r\n\t") {
		return "/"
	}
	return target
}

// clientAddr ist der Anschluss, von dem eine Anfrage kommt. Der eigene
// Webserver davor trägt ihn als letzten Eintrag ein.
func (s *Server) clientAddr(r *http.Request) string {
	if s.proxy {
		list := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if last := strings.TrimSpace(list[len(list)-1]); last != "" {
			return last
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// viewer ist, was die Kopfzeile und Seitenleiste über den Leser wissen.
type viewer struct {
	ID         int64
	Name       string
	CanRead    bool
	CanWrite   bool
	CanAsk     bool // darf Bearbeitungsrechte anfordern
	Admin      bool
	CanComment bool
	Requests   int // offene Rechteanfragen
	Replies    int // ungelesene Antworten auf eigene Kommentare
	OnPages    int // ungelesene Kommentare auf selbst bearbeiteten Seiten
	Tickets    int // ungelesene Nachrichten in Support-Tickets
	Deviations int
	NoBackup   bool // die letzte Sicherung ist gescheitert
	NoAccounts bool // das erste Konto fehlt noch
	CanJoin    bool
}

func (s *Server) viewer(r *http.Request) viewer {
	a := session(r)
	v := viewer{
		ID: a.ID, Name: a.Name, CanRead: s.allowed(r, toRead), CanWrite: s.allowed(r, toWrite),
		CanAsk: a.Level() == accounts.Registered && a.Open == 0, NoAccounts: !s.users.Started(),
		CanComment: s.allowed(r, toComment), Tickets: a.Tickets,
	}
	if v.CanComment {
		v.Replies, v.OnPages = a.Replies, a.OnPages
	}
	v.CanJoin = v.NoAccounts || s.users.Settings().Registration
	if a.Level() == accounts.Admin {
		v.Admin, v.Requests, v.Deviations = true, a.Open, len(s.wiki.Deviations())
		v.NoBackup = s.backup.Failed() != nil
	}
	return v
}

// Count steht als Zahl am Kontosymbol.
func (v viewer) Count() int { return v.Requests + v.Replies + v.OnPages + v.Tickets }

func (v viewer) key() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%+v", v))
	return hex.EncodeToString(sum[:6])
}
