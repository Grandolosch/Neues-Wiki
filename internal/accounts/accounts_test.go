package accounts

import (
	"context"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	post "github.com/Grandolosch/Neues-Wiki/internal/mail"
	"github.com/Grandolosch/Neues-Wiki/internal/mail/mailtest"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
	"github.com/Grandolosch/Neues-Wiki/internal/store/storetest"
)

var ctx = context.Background()

type env struct {
	*Service
	t     *testing.T
	db    *store.Store
	inbox *mailtest.Server
}

func newEnv(t *testing.T, opt Options) *env {
	t.Helper()
	db := storetest.Open(t)
	inbox := mailtest.New(t)
	mailer := post.New()
	opt.Address, opt.WikiName = "http://localhost:8080", func() string { return "Test" }
	s, err := Open(ctx, db.Pool(), mailer, opt, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMailConfig(ctx, inbox.Config()); err != nil {
		t.Fatal(err)
	}
	c, stop := context.WithCancel(ctx)
	t.Cleanup(stop)
	go mailer.Run(c)
	return &env{s, t, db, inbox}
}

func (e *env) register(name string) string {
	e.t.Helper()
	secret, err := e.Register(ctx, Registration{name, name + "@example.com", "geheim-" + name, "geheim-" + name}, "192.0.2.1")
	if err != nil {
		e.t.Fatal(err)
	}
	return secret
}

func (e *env) session(secret string) *Session {
	e.t.Helper()
	a, err := e.Lookup(ctx, secret)
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

var linkRule = regexp.MustCompile(`http://localhost:8080/-/(\w+)\?code=(\S+)`)

// mail wartet auf die nächste Mail und liefert den Code aus ihrem Link.
func (e *env) mail(to, subject string) (code string) {
	e.t.Helper()
	m := e.inbox.Next(e.t)
	if m.To != to || !strings.Contains(m.Subject, subject) {
		e.t.Fatalf("unerwartete Mail an %s: %s", m.To, m.Subject)
	}
	if l := linkRule.FindStringSubmatch(m.Text); l != nil {
		code, _ = url.QueryUnescape(l[2])
	}
	return code
}

func isProblem(err error, part string) bool {
	var p Problem
	return errors.As(err, &p) && strings.Contains(string(p), part)
}

func TestRegister(t *testing.T) {
	e := newEnv(t, Options{})
	if e.Started() {
		t.Error("schon ein Konto")
	}
	if a := e.session(e.register("ada")); !a.Admin || !a.Approved || a.ID != 1 {
		t.Errorf("das erste Konto ist kein Admin: %+v", a)
	}
	if a := e.session(e.register("bob")); a.Level() != Registered {
		t.Errorf("%+v", a)
	}
	e.mail("ada@example.com", "Neue Registrierung: bob")
	good := Registration{"Cora", "cora@example.com", "acht8888", "acht8888"}
	for part, r := range map[string]Registration{
		"gültige E-Mail":   {good.Name, "cora", good.Password, good.Repeat},
		"gültige E-Mail-":  {good.Name, "Cora <cora@example.com>", good.Password, good.Repeat},
		"schon ein Konto":  {good.Name, "ADA@Example.com", good.Password, good.Repeat},
		"mindestens 8":     {good.Name, good.Email, "sieben7", "sieben7"},
		"stimmen nicht":    {good.Name, good.Email, good.Password, "anders88"},
		"1 bis 80 Zeichen": {" ", good.Email, good.Password, good.Repeat},
	} {
		if _, err := e.Register(ctx, r, "192.0.2.2"); !isProblem(err, part) {
			t.Errorf("%s: %v", part, err)
		}
	}
	set := e.Settings()
	set.Registration = false
	if err := e.SetSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Register(ctx, good, "192.0.2.3"); !isProblem(err, "abgeschaltet") {
		t.Error(err)
	}
	// Einstellungen und Konten überstehen einen Neustart. Nummern bis zur
	// höchsten im Versionsspeicher werden übersprungen.
	again, err := Open(ctx, e.db.Pool(), post.New(), Options{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	if again.Settings().Registration || !again.Started() || !again.mailer.Ready() {
		t.Error("Einstellungen verloren")
	}
	if id, err := again.SaveUser(ctx, User{Name: "Dora", Email: "dora@example.com"}, ""); err != nil || id != 51 {
		t.Error(id, err)
	}
}

func TestNumbersAreNeverReused(t *testing.T) {
	e := newEnv(t, Options{})
	e.register("ada")
	e.register("bob")
	if err := e.DeleteUser(ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	if a := e.session(e.register("cora")); a.ID != 3 {
		t.Error(a.ID)
	}
}

func TestPresetAdmin(t *testing.T) {
	e := newEnv(t, Options{AdminEmail: "Chef@example.com "})
	if a := e.session(e.register("ada")); a.Admin {
		t.Error("falsches Konto ist Admin")
	}
	if a := e.session(e.register("chef")); !a.Admin {
		t.Error("festgelegtes Konto ist kein Admin")
	}
}

func TestConfirmation(t *testing.T) {
	e := newEnv(t, Options{})
	e.register("ada")
	set := e.Settings()
	set.Confirm = true
	if err := e.SetSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	if err := e.SetMailConfig(ctx, post.Config{}); !isProblem(err, "bestätigen") {
		t.Error(err)
	}
	if s := e.register("bob"); s != "" {
		t.Error("ohne Bestätigung angemeldet")
	}
	e.mail("bob@example.com", "Bestätige")
	login := func(name string) error {
		_, err := e.Login(ctx, name+"@example.com", "geheim-"+name, "192.0.2.1", false)
		return err
	}
	if err := login("bob"); !errors.Is(err, ErrUnconfirmed) {
		t.Error(err)
	}
	if _, err := e.Login(ctx, "bob@example.com", "falsch", "192.0.2.1", false); errors.Is(err, ErrUnconfirmed) {
		t.Error("verrät ein unbestätigtes Konto ohne Passwort")
	}
	e.ResendConfirmation(ctx, "BOB@example.com")
	code := e.mail("bob@example.com", "Bestätige")
	if _, err := e.LoginByLink(ctx, code); !isProblem(err, "abgelaufen") {
		t.Error("Bestätigungslink meldet an:", err)
	}
	if err := e.Confirm(ctx, code); err != nil {
		t.Fatal(err)
	}
	e.mail("ada@example.com", "Neue Registrierung: bob") // erst jetzt
	if err := e.Confirm(ctx, code); !isProblem(err, "schon benutzt") {
		t.Error(err)
	}
	if err := login("bob"); err != nil {
		t.Error(err)
	}
	if err := login("ada"); err != nil {
		t.Error("frühere Konten müssen nichts bestätigen:", err)
	}
}

func TestPasswords(t *testing.T) {
	e := newEnv(t, Options{})
	e.register("ada")
	here := e.session(e.register("bob"))
	e.mail("ada@example.com", "Neue Registrierung")
	other, err := e.Login(ctx, "bob@example.com", "geheim-bob", "192.0.2.1", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetPassword(ctx, here, "falsch", "neuneu99", "neuneu99", "192.0.2.1"); !isProblem(err, "bisherige") {
		t.Error(err)
	}
	if err := e.SetPassword(ctx, here, "geheim-bob", "neuneu99", "neuneu99", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if e.session(other) != nil {
		t.Error("anderes Gerät noch angemeldet")
	}
	if n := e.count("sessions WHERE user_id = 2"); n != 1 {
		t.Error("eigene Anmeldung verloren:", n)
	}

	e.ForgotPassword(ctx, "niemand@example.com")
	e.ForgotPassword(ctx, "Bob@example.com")
	code := e.mail("bob@example.com", "Neues Passwort")
	secret, err := e.LoginByLink(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.LoginByLink(ctx, code); !isProblem(err, "schon benutzt") {
		t.Error(err)
	}
	a := e.session(secret)
	if !a.Reset || !a.Confirmed {
		t.Errorf("%+v", a)
	}
	if err := e.SetPassword(ctx, a, "", "nochmal88", "nochmal88", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if e.session(secret).Reset {
		t.Error("Passwort lässt sich ein zweites Mal ohne das alte ändern")
	}
	// Abgelaufene Links und Anmeldungen gelten nicht.
	e.ForgotPassword(ctx, "bob@example.com")
	code = e.mail("bob@example.com", "Neues Passwort")
	e.exec(`UPDATE tokens SET expires = now()`)
	if _, err := e.LoginByLink(ctx, code); !isProblem(err, "abgelaufen") {
		t.Error(err)
	}
	e.exec(`UPDATE sessions SET expires = now()`)
	if e.session(secret) != nil {
		t.Error("abgelaufene Anmeldung gilt noch")
	}
	// Höchstens drei Mails in der Stunde.
	e.ForgotPassword(ctx, "bob@example.com")
	e.mail("bob@example.com", "Neues Passwort")
	e.ForgotPassword(ctx, "bob@example.com")
	e.inbox.Quiet(t)
	// Passwort und Schlüssel liegen nirgends im Klartext.
	if n := e.count(`users WHERE password LIKE '%nochmal88%' OR password NOT LIKE '$argon2id$%'`); n != 0 {
		t.Error("ungeschütztes Passwort")
	}
	if _, err := e.Login(ctx, "bob@example.com", "", "192.0.2.9", false); !isProblem(err, "falsch") {
		t.Error(err)
	}
	// Ein Konto ohne Passwort lässt niemanden hinein.
	if _, err := e.SaveUser(ctx, User{Name: "Cora", Email: "cora@example.com"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Login(ctx, "cora@example.com", "", "192.0.2.9", false); !isProblem(err, "falsch") {
		t.Error(err)
	}
	link, err := e.RescueLink(ctx, "cora@example.com", true)
	if err != nil {
		t.Fatal(err)
	}
	secret, err = e.LoginByLink(ctx, linkRule.FindStringSubmatch(link)[2])
	if err != nil || !e.session(secret).Admin {
		t.Error(err)
	}
}

func (e *env) count(from string) (n int) {
	e.t.Helper()
	if err := e.db.Pool().QueryRow(ctx, `SELECT count(*) FROM `+from).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) exec(sql string) {
	e.t.Helper()
	if _, err := e.db.Pool().Exec(ctx, sql); err != nil {
		e.t.Fatal(err)
	}
}

func TestSessionIsExtended(t *testing.T) {
	e := newEnv(t, Options{})
	secret := e.register("ada")
	if e.session(secret).Renewed {
		t.Error("zu früh verlängert")
	}
	e.exec(`UPDATE sessions SET expires = now() + interval '1 hour'`)
	if a := e.session(secret); !a.Renewed || time.Until(a.Expires) < 23*time.Hour {
		t.Error(a.Expires)
	}
}

func TestRequests(t *testing.T) {
	e := newEnv(t, Options{})
	ada := e.session(e.register("ada"))
	bob := e.session(e.register("bob"))
	e.mail("ada@example.com", "Neue Registrierung")
	if err := e.RequestAccess(ctx, ada.User); !isProblem(err, "schon bearbeiten") {
		t.Error(err)
	}
	for i := range 2 {
		if err := e.RequestAccess(ctx, bob.User); err != nil {
			t.Fatal(err)
		}
		e.mail("ada@example.com", "Neue Rechteanfrage")
		if err := e.RequestAccess(ctx, bob.User); !isProblem(err, "schon offen") {
			t.Error(err)
		}
		list, err := e.OpenRequests(ctx)
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		if err := e.Decide(ctx, list[0].ID, i == 1, "Grund"); err != nil {
			t.Fatal(err)
		}
	}
	e.mail("bob@example.com", "freigegeben")
	if u, _ := e.User(ctx, 2); !u.Approved {
		t.Error("nicht freigegeben")
	}
	// Eine Freigabe in der Liste erledigt die offene Anfrage. Festgelegte
	// Empfänger bekommen je eine Mail, die Admins dann keine.
	set := e.Settings()
	set.Recipients, set.MailNew, set.MailApproved = []string{"x@example.com", "y@example.com"}, false, false
	if err := e.SetSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	cora := e.session(e.register("cora"))
	if err := e.RequestAccess(ctx, cora.User); err != nil {
		t.Fatal(err)
	}
	e.mail("x@example.com", "cora")
	e.mail("y@example.com", "cora")
	if err := e.SetField(ctx, cora.ID, "freigegeben", true, 0); err != nil {
		t.Fatal(err)
	}
	if r, _ := e.LastRequest(ctx, cora.ID); r.State != "angenommen" {
		t.Error(r)
	}
	e.inbox.Quiet(t)
}

func TestLoginLimits(t *testing.T) {
	l := newLimits()
	now := time.Now()
	l.now = func() time.Time { return now }
	try := func(email, addr string) bool { return l.tryLogin(email, addr) == nil }
	for i := range 5 {
		if !try("a", "192.0.2.1") {
			t.Fatal("Versuch", i+1, "abgewiesen")
		}
	}
	// Ab dann 1, 2, 4, 8, 15, 15 Minuten.
	for _, minutes := range []int{1, 2, 4, 8, 15, 15} {
		now = now.Add(time.Duration(minutes)*time.Minute - time.Second)
		if try("a", "192.0.2.1") {
			t.Fatal("zu früh erlaubt vor", minutes)
		}
		now = now.Add(time.Second)
		if !try("a", "192.0.2.1") {
			t.Fatal("zu spät erlaubt nach", minutes)
		}
	}
	if !try("a", "192.0.2.2") || !try("b", "192.0.2.1") {
		t.Error("anderer Anschluss oder anderes Konto gesperrt")
	}
	l.succeeded("a", "192.0.2.1")
	if !try("a", "192.0.2.1") {
		t.Error("nach einer Anmeldung noch gesperrt")
	}
	// Je Anschluss höchstens 40 Fehlversuche in 15 Minuten, bei IPv6 zählt das Netz.
	n := 0
	for i := range 60 {
		if try("k"+string(rune('A'+i)), "2001:db8::"+string(rune('1'+i%9))) {
			n++
		}
	}
	if n != 40 {
		t.Error("erlaubt:", n)
	}
	now = now.Add(15 * time.Minute)
	if !try("z", "2001:db8::1") {
		t.Error("nach 15 Minuten noch gesperrt")
	}
	if line("::ffff:192.0.2.1") != "192.0.2.1" || line(net.IPv6loopback.String()) != "::/64" {
		t.Error("Anschlüsse falsch zusammengefasst")
	}
}
