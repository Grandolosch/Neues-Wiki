package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	stayFor    = 30 * 24 * time.Hour
	sessionFor = 24 * time.Hour
	confirmFor = 48 * time.Hour
	resetFor   = 24 * time.Hour
	// So lange darf nach einem Link aus der E-Mail ein neues Passwort ohne das
	// alte gesetzt werden.
	resetWindow = time.Hour
)

// ErrUnconfirmed meldet eine richtige Anmeldung mit unbestätigter Adresse.
var ErrUnconfirmed = Problem("Bitte bestätige zuerst deine E-Mail-Adresse. Den Link dazu haben wir dir geschickt.")

// Session ist eine laufende Anmeldung.
type Session struct {
	User
	Stay    bool
	Expires time.Time
	Reset   bool // Passwort darf ohne das alte gesetzt werden
	Renewed bool // Laufzeit wurde gerade verlängert
	Open    int  // offene Rechteanfragen: für Admins alle, sonst die eigene
	Replies int  // ungelesene Antworten auf eigene Kommentare
	OnPages int  // ungelesene Kommentare auf selbst bearbeiteten Seiten
	Tickets int  // ungelesene Nachrichten in Support-Tickets
	hash    []byte
}

func newSecret() (secret string, hash []byte) {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw) // schlägt nie fehl
	secret = base64.RawURLEncoding.EncodeToString(raw)
	return secret, secretHash(secret)
}

func secretHash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func lifetime(stay bool) time.Duration {
	if stay {
		return stayFor
	}
	return sessionFor
}

// Lookup sucht die Anmeldung zu einem Schlüssel aus dem Cookie. Gibt es sie
// nicht, kommt nil zurück.
func (s *Service) Lookup(ctx context.Context, secret string) (*Session, error) {
	if len(secret) != 43 {
		return nil, nil
	}
	a := &Session{hash: secretHash(secret)}
	err := s.pool.QueryRow(ctx, `SELECT `+userColumns+`, s.stay, s.expires, coalesce(s.reset_until > now(), false),
			CASE WHEN u.approved AND NOT u.admin THEN 0 ELSE (SELECT count(*) FROM access_requests WHERE state = 'offen' AND (u.admin OR user_id = u.id)) END,
			(SELECT count(*) FROM notices WHERE user_id = u.id AND NOT seen AND reply), (SELECT count(*) FROM notices WHERE user_id = u.id AND NOT seen AND NOT reply),
			(SELECT count(*) FROM tickets t JOIN ticket_messages m ON m.ticket_id = t.id LEFT JOIN ticket_reads r ON r.ticket_id = t.id AND r.user_id = u.id
				WHERE t.user_id = u.id AND m.kind <> 'notiz' AND m.id > coalesce(r.last, 0) AND m.user_id IS DISTINCT FROM u.id)
			+ CASE WHEN u.admin THEN (SELECT count(*) FROM tickets t JOIN ticket_messages m ON m.ticket_id = t.id LEFT JOIN ticket_reads r ON r.ticket_id = t.id AND r.user_id = u.id
				WHERE t.state = 'offen' AND t.user_id <> u.id AND m.id > coalesce(r.last, 0) AND m.user_id IS DISTINCT FROM u.id) ELSE 0 END
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.hash = $1 AND s.expires > now()`, a.hash).
		Scan(append(a.fields(), &a.Stay, &a.Expires, &a.Reset, &a.Open, &a.Replies, &a.OnPages, &a.Tickets)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Wer das Wiki benutzt, bleibt angemeldet. Verlängert wird nur ab und zu.
	if full := lifetime(a.Stay); time.Until(a.Expires) < full-full/10 {
		a.Expires, a.Renewed = time.Now().Add(full), true
		if _, err := s.pool.Exec(ctx, `UPDATE sessions SET expires = $2 WHERE hash = $1`, a.hash, a.Expires); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (s *Service) begin(ctx context.Context, user int64, stay, reset bool) (string, error) {
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires <= now()`); err != nil {
		return "", err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM tokens WHERE expires <= now()`); err != nil {
		return "", err
	}
	secret, hash := newSecret()
	var until *time.Time
	if reset {
		t := time.Now().Add(resetWindow)
		until = &t
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions (hash, user_id, stay, expires, reset_until) VALUES ($1, $2, $3, $4, $5)`,
		hash, user, stay, time.Now().Add(lifetime(stay)), until)
	return secret, err
}

// Login prüft Adresse und Passwort und beginnt eine Anmeldung.
func (s *Service) Login(ctx context.Context, email, password, addr string, stay bool) (secret string, err error) {
	key := emailKey(email)
	if err := s.limits.tryLogin(key, addr); err != nil {
		return "", err
	}
	u, stored, err := s.byEmail(ctx, key)
	if err != nil {
		return "", err
	}
	ok, err := s.matches(ctx, stored, password)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", Problem("E-Mail-Adresse oder Passwort ist falsch.")
	}
	s.limits.succeeded(key, addr)
	if u.MustConfirm && !u.Confirmed && s.Settings().Confirm {
		return "", ErrUnconfirmed
	}
	return s.begin(ctx, u.ID, stay, false)
}

// byEmail sucht ein Konto. Gibt es keines, bleibt es leer.
func (s *Service) byEmail(ctx context.Context, key string) (u User, password string, err error) {
	err = s.pool.QueryRow(ctx, `SELECT `+userColumns+`, u.password FROM users u WHERE u.email_key = $1`, key).
		Scan(append(u.fields(), &password)...)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return u, password, err
}

// Logout beendet eine Anmeldung.
func (s *Service) Logout(ctx context.Context, a *Session) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE hash = $1`, a.hash)
	return err
}

// Registration sind die Angaben eines neuen Kontos.
type Registration struct{ Name, Email, Password, Repeat string }

// Register legt ein Konto an. Muss die Adresse erst bestätigt werden, bleibt
// secret leer.
func (s *Service) Register(ctx context.Context, r Registration, addr string) (secret string, err error) {
	set := s.Settings()
	if s.Started() && !set.Registration {
		return "", Problem("Die Registrierung ist abgeschaltet.")
	}
	name, err := checkName("Der Name", r.Name)
	if err != nil {
		return "", err
	}
	email, err := checkEmail(r.Email)
	if err != nil {
		return "", err
	}
	if err := checkPassword(r.Password, r.Repeat); err != nil {
		return "", err
	}
	if !s.limits.allow("konto\n"+line(addr), accountsPerHour) {
		return "", Problem("Von deinem Anschluss kamen gerade viele Registrierungen. Bitte versuche es in einer Stunde noch einmal.")
	}
	hash, err := s.hash(ctx, r.Password)
	if err != nil {
		return "", err
	}
	u := User{Name: name, Email: email, MustConfirm: set.Confirm, Approved: set.AutoApprove}
	err = s.locked(ctx, func(tx pgx.Tx) error {
		var users, admins int
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE admin) FROM users`).Scan(&users, &admins); err != nil {
			return err
		}
		if users > 0 && !set.Registration {
			return Problem("Die Registrierung ist abgeschaltet.")
		}
		if s.opt.AdminEmail == "" {
			u.Admin = users == 0
		} else {
			u.Admin = admins == 0 && emailKey(email) == s.opt.AdminEmail
		}
		u.Approved = u.Approved || u.Admin
		return insertUser(ctx, tx, &u, hash)
	})
	if err != nil {
		return "", err
	}
	s.started.Store(true)
	if u.MustConfirm {
		return "", s.sendConfirmation(ctx, u)
	}
	s.announce(ctx, u)
	return s.begin(ctx, u.ID, false, false)
}

func insertUser(ctx context.Context, tx pgx.Tx, u *User, hash string) error {
	var group *int64
	if u.GroupID != 0 {
		group = &u.GroupID
	}
	return tx.QueryRow(ctx, `INSERT INTO users (name, email, email_key, password, confirmed, must_confirm, approved, admin, group_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		u.Name, u.Email, emailKey(u.Email), hash, u.Confirmed, u.MustConfirm, u.Approved, u.Admin, group).Scan(&u.ID)
}

func (s *Service) token(ctx context.Context, user int64, purpose string, lifetime time.Duration) (string, error) {
	secret, hash := newSecret()
	_, err := s.pool.Exec(ctx, `INSERT INTO tokens (hash, user_id, purpose, expires) VALUES ($1, $2, $3, $4)`,
		hash, user, purpose, time.Now().Add(lifetime))
	return secret, err
}

// spend löst einen Link ein. Danach gilt er nicht mehr.
func (s *Service) spend(ctx context.Context, secret, purpose string) (u User, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `DELETE FROM tokens WHERE hash = $1 AND purpose = $2 AND expires > now() RETURNING user_id`,
			secretHash(secret), purpose).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return Problem("Dieser Link ist abgelaufen oder wurde schon benutzt. Bitte fordere einen neuen an.")
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1 FOR UPDATE`, id).Scan(u.fields()...); err != nil {
			return err
		}
		// Wer den Link hat, liest die Mails unter dieser Adresse.
		_, err = tx.Exec(ctx, `UPDATE users SET confirmed = true WHERE id = $1`, id)
		return err
	})
	return u, err
}

func (s *Service) link(page, secret string) string {
	return s.opt.Address + "/-/" + page + "?code=" + url.QueryEscape(secret)
}

func (s *Service) sendConfirmation(ctx context.Context, u User) error {
	secret, err := s.token(ctx, u.ID, "bestaetigen", confirmFor)
	if err != nil {
		return err
	}
	s.send(u.Email, "Bestätige deine E-Mail-Adresse", "Hallo "+u.Name+",\n\nmit diesem Link bestätigst du deine Adresse für "+s.opt.WikiName()+
		":\n\n"+s.link("bestaetigen", secret)+"\n\nEr gilt 48 Stunden. Hast du kein Konto angelegt, kannst du diese Mail ignorieren.")
	return nil
}

// ResendConfirmation schickt den Link noch einmal. Von außen ist nicht zu
// erkennen, ob es das Konto gibt.
func (s *Service) ResendConfirmation(ctx context.Context, email string) {
	s.behindTheScenes(ctx, email, func(ctx context.Context, u User) error {
		if u.Confirmed || !u.MustConfirm {
			return nil
		}
		return s.sendConfirmation(ctx, u)
	})
}

// Confirm löst den Link aus der Bestätigungsmail ein.
func (s *Service) Confirm(ctx context.Context, secret string) error {
	u, err := s.spend(ctx, secret, "bestaetigen")
	if err == nil && !u.Confirmed {
		s.announce(ctx, u)
	}
	return err
}

// ForgotPassword verschickt einen Link zum Zurücksetzen. Von außen ist nicht
// zu erkennen, ob es das Konto gibt.
func (s *Service) ForgotPassword(ctx context.Context, email string) {
	s.behindTheScenes(ctx, email, func(ctx context.Context, u User) error {
		secret, err := s.token(ctx, u.ID, "passwort", resetFor)
		if err != nil {
			return err
		}
		s.send(u.Email, "Neues Passwort setzen", "Hallo "+u.Name+",\n\nmit diesem Link meldest du dich bei "+s.opt.WikiName()+
			" an und setzt ein neues Passwort:\n\n"+s.link("passwort", secret)+
			"\n\nEr gilt 24 Stunden und nur einmal. Hast du ihn nicht angefordert, kannst du diese Mail ignorieren.")
		return nil
	})
}

// behindTheScenes sucht ein Konto und handelt, ohne dass die Dauer der
// Antwort etwas verrät.
func (s *Service) behindTheScenes(ctx context.Context, email string, do func(context.Context, User) error) {
	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		key := emailKey(email)
		u, _, err := s.byEmail(ctx, key)
		if err == nil && u.ID != 0 && s.mailer.Ready() && s.limits.allow("mail\n"+key, mailsPerHour) {
			err = do(ctx, u)
		}
		if err != nil {
			slog.Error("E-Mail nicht vorbereitet", "fehler", err)
		}
	}()
}

// LoginByLink löst den Link zum Zurücksetzen ein und meldet an.
func (s *Service) LoginByLink(ctx context.Context, secret string) (string, error) {
	u, err := s.spend(ctx, secret, "passwort")
	if err != nil {
		return "", err
	}
	if !u.Confirmed && u.MustConfirm {
		s.announce(ctx, u)
	}
	return s.begin(ctx, u.ID, false, true)
}

// RescueLink erzeugt einen Anmeldelink für jemanden mit Zugang zum Rechner.
// Mit admin bekommt das Konto auch das Adminrecht.
func (s *Service) RescueLink(ctx context.Context, email string, admin bool) (string, error) {
	u, _, err := s.byEmail(ctx, emailKey(email))
	if err != nil {
		return "", err
	}
	if u.ID == 0 {
		return "", Problem("Für diese E-Mail-Adresse gibt es kein Konto.")
	}
	if admin {
		if _, err := s.pool.Exec(ctx, `UPDATE users SET admin = true, approved = true WHERE id = $1`, u.ID); err != nil {
			return "", err
		}
	}
	secret, err := s.token(ctx, u.ID, "passwort", resetFor)
	return s.link("passwort", secret), err
}

// SetPassword ändert das eigene Passwort und meldet alle anderen Geräte ab.
func (s *Service) SetPassword(ctx context.Context, a *Session, current, password, repeat, addr string) error {
	if !a.Reset {
		key := emailKey(a.Email)
		if err := s.limits.tryLogin(key, addr); err != nil {
			return err
		}
		_, stored, err := s.byEmail(ctx, key)
		if err != nil {
			return err
		}
		ok, err := s.matches(ctx, stored, current)
		if err != nil {
			return err
		}
		if !ok {
			return Problem("Das bisherige Passwort ist falsch.")
		}
		s.limits.succeeded(key, addr)
	}
	if err := checkPassword(password, repeat); err != nil {
		return err
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := replacePassword(ctx, tx, a.ID, hash, a.hash); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE sessions SET reset_until = NULL WHERE hash = $1`, a.hash)
		return err
	})
}

// replacePassword entwertet auch alle Anmeldungen außer keep, die Schlüssel
// der Geräte und alle verschickten Links.
func replacePassword(ctx context.Context, tx pgx.Tx, user int64, hash string, keep []byte) error {
	if _, err := tx.Exec(ctx, `UPDATE users SET password = $2 WHERE id = $1`, user, hash); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND hash <> $2`, user, append([]byte{}, keep...)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM devices WHERE user_id = $1`, user); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM tokens WHERE user_id = $1 AND purpose = 'passwort'`, user)
	return err
}

// SetName ändert den eigenen Namen. Er gilt für künftige Bearbeitungen.
func (s *Service) SetName(ctx context.Context, user int64, name string) error {
	name, err := checkName("Der Name", name)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE users SET name = $2 WHERE id = $1`, user, name)
	return err
}
