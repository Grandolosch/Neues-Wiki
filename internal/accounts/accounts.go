// Package accounts verwaltet Konten, Rechte, Anmeldungen und Entwürfe.
package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"

	post "github.com/Grandolosch/Neues-Wiki/internal/mail"
)

// Problem ist eine Meldung, die so angezeigt werden darf.
type Problem string

func (p Problem) Error() string { return string(p) }

const (
	errGone  = Problem("Dieses Konto gibt es nicht mehr.")
	errTaken = Problem("Für diese E-Mail-Adresse gibt es schon ein Konto.")
)

// Level ist eine Rechtestufe. Jede enthält die Rechte der vorigen.
type Level int

// Die vier Stufen.
const (
	Visitor Level = iota
	Registered
	Approved
	Admin
)

// User ist ein Konto.
type User struct {
	ID          int64
	Name        string
	Email       string
	Confirmed   bool
	MustConfirm bool
	Approved    bool
	Admin       bool
	GroupID     int64 // 0 ohne Gruppe
	Created     time.Time
	HasPassword bool
	Display     Display
}

// Display sind die persönlichen Anzeigeoptionen.
type Display struct {
	Models  bool     // weitere Anordnungen im Netz einer Seite, nur für Admins
	Hidden  []string `json:"hidden,omitempty"`  // ausgeblendete Eigenschaftsfilter
	Shown   []string `json:"shown,omitempty"`   // eingeschaltete, die sonst fehlen
	Missing bool     `json:"missing,omitempty"` // Schalter für noch nicht angelegte Seiten im Verzeichnis
	Merge   bool     `json:"merge,omitempty"`   // ein- und ausgehende Links zusammenfassen
}

// SetDisplay speichert die Anzeigeoptionen.
func (s *Service) SetDisplay(ctx context.Context, id int64, d Display) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET display = $2 WHERE id = $1`, id, d)
	return err
}

const userColumns = `u.id, u.name, u.email, u.confirmed, u.must_confirm, u.approved, u.admin, coalesce(u.group_id, 0), u.created, u.password <> '', u.display`

func (u *User) fields() []any {
	return []any{&u.ID, &u.Name, &u.Email, &u.Confirmed, &u.MustConfirm, &u.Approved, &u.Admin, &u.GroupID, &u.Created, &u.HasPassword, &u.Display}
}

// Level ist die Stufe des Kontos.
func (u User) Level() Level {
	switch {
	case u.ID == 0:
		return Visitor
	case u.Admin:
		return Admin
	case u.Approved:
		return Approved
	}
	return Registered
}

// Settings sind die Regeln für Zugriff, Registrierung und Benachrichtigungen.
type Settings struct {
	Read         Level    `json:"lesen"`
	Write        Level    `json:"schreiben"`
	Upload       Level    `json:"hochladen"`
	Registration bool     `json:"registrierung"`
	Confirm      bool     `json:"adresse_bestaetigen"`
	AutoApprove  bool     `json:"sofort_freigeben"`
	MailNew      bool     `json:"mail_registrierung"`
	MailRequest  bool     `json:"mail_anfrage"`
	MailApproved bool     `json:"mail_freigabe"`
	Recipients   []string `json:"empfaenger"` // leer: alle Admins
}

// WriteLevel ist die Stufe, ab der geschrieben werden darf. Ein
// freigegebenes Konto ist dafür immer nötig.
func (s Settings) WriteLevel() Level { return max(Approved, s.Write) }

// UploadLevel ist die Stufe, ab der Anhänge geändert werden dürfen.
func (s Settings) UploadLevel() Level { return max(Approved, s.Upload) }

// Options sind feste Angaben beim Start.
type Options struct {
	WikiName   func() string
	Address    string // Webadresse des Wikis ohne Schrägstrich am Ende
	AdminEmail string // Dieses Konto wird Admin. Leer: das erste.
}

// Service führt alles rund um Konten aus.
type Service struct {
	pool     *pgxpool.Pool
	mailer   *post.Mailer
	opt      Options
	settings atomic.Pointer[Settings]
	started  atomic.Bool // es gibt mindestens ein Konto
	limits   *limits
	hashing  chan struct{} // begrenzt den Speicherbedarf vieler Anmeldungen
}

// Open lädt die Einstellungen. lastUser ist die höchste Kontonummer, die im
// Versionsspeicher vorkommt.
func Open(ctx context.Context, pool *pgxpool.Pool, mailer *post.Mailer, opt Options, lastUser int64) (*Service, error) {
	opt.AdminEmail = emailKey(opt.AdminEmail)
	s := &Service{pool: pool, mailer: mailer, opt: opt, limits: newLimits(), hashing: make(chan struct{}, 4)}
	set := Settings{Write: Approved, Upload: Approved, Registration: true, MailNew: true, MailRequest: true, MailApproved: true}
	if err := s.load(ctx, "zugriff", &set); err != nil {
		return nil, err
	}
	s.settings.Store(&set)
	var mc post.Config
	if err := s.load(ctx, "mail", &mc); err != nil {
		return nil, err
	}
	mailer.Configure(mc)
	var any bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM users)`).Scan(&any); err != nil {
		return nil, err
	}
	s.started.Store(any)
	// Nach dem Verlust der Datenbank dürfen neue Konten keine Nummer bekommen,
	// die im Versionsspeicher schon jemand anderem gehört.
	_, err := pool.Exec(ctx, `SELECT setval(seq, $1) FROM (SELECT pg_get_serial_sequence('users', 'id')::regclass AS seq) x
		WHERE coalesce(pg_sequence_last_value(seq), 0) < $1`, lastUser)
	return s, err
}

func (s *Service) load(ctx context.Context, name string, into any) error {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM settings WHERE name = $1`, name).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

func (s *Service) store(ctx context.Context, name string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO settings (name, value) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, raw)
	return err
}

// Settings liefert die geltenden Regeln.
func (s *Service) Settings() Settings { return *s.settings.Load() }

// SetSettings ändert die Regeln.
func (s *Service) SetSettings(ctx context.Context, set Settings) error {
	if set.Read < Visitor || set.Read > Admin || set.Write < Approved || set.Write > Admin || set.Upload < Approved || set.Upload > Admin {
		return Problem("Diese Stufe gibt es nicht.")
	}
	if set.Confirm && !s.mailer.Ready() {
		return Problem("Adressen lassen sich erst bestätigen, wenn der E-Mail-Versand eingerichtet ist.")
	}
	for i, r := range set.Recipients {
		email, err := checkEmail(r)
		if err != nil {
			return Problem("„" + r + "“ ist keine gültige E-Mail-Adresse.")
		}
		set.Recipients[i] = email
	}
	if err := s.store(ctx, "zugriff", set); err != nil {
		return err
	}
	s.settings.Store(&set)
	return nil
}

// MailConfig liefert den Postausgang.
func (s *Service) MailConfig() post.Config { return s.mailer.Config() }

// SetMailConfig ändert den Postausgang.
func (s *Service) SetMailConfig(ctx context.Context, c post.Config) error {
	if err := c.Check(); err != nil {
		return Problem(err.Error())
	}
	if !c.Ready() && s.Settings().Confirm {
		return Problem("Ohne E-Mail-Versand können neue Konten ihre Adresse nicht bestätigen. Schalte zuerst die Bestätigung ab.")
	}
	if err := s.store(ctx, "mail", c); err != nil {
		return err
	}
	s.mailer.Configure(c)
	return nil
}

// Started meldet, ob es schon ein Konto gibt.
func (s *Service) Started() bool { return s.started.Load() }

// locked führt eine Änderung aus, bei der die Zahl der Konten oder Admins
// zählt. Zwei solche Änderungen laufen nie gleichzeitig.
func (s *Service) locked(ctx context.Context, do func(pgx.Tx) error) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7031999)`); err != nil {
			return err
		}
		return do(tx)
	})
	return friendly(err)
}

// friendly übersetzt erwartbare Fehler der Datenbank.
func friendly(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		switch pg.ConstraintName {
		case "users_email_key_key":
			return errTaken
		case "user_groups_key_key":
			return Problem("Eine Gruppe mit diesem Namen gibt es schon.")
		case "access_requests_open":
			return Problem("Deine Anfrage ist schon offen.")
		}
	}
	return err
}

func emailKey(email string) string { return strings.ToLower(norm.NFC.String(strings.TrimSpace(email))) }

func checkEmail(email string) (string, error) {
	email = norm.NFC.String(strings.TrimSpace(email))
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || len(email) > 254 || strings.ContainsFunc(email, unicode.IsControl) {
		return "", Problem("Bitte gib eine gültige E-Mail-Adresse ein.")
	}
	return email, nil
}

func checkName(what, name string) (string, error) {
	name = strings.Join(strings.Fields(norm.NFC.String(strings.ToValidUTF8(name, ""))), " ")
	if n := len([]rune(name)); n < 1 || n > 80 || strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "", Problem(what + " muss 1 bis 80 Zeichen lang sein und darf keine Steuerzeichen enthalten.")
	}
	return name, nil
}
