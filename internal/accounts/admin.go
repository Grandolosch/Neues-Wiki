package accounts

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	post "github.com/Grandolosch/Neues-Wiki/internal/mail"
)

const errLastAdmin = Problem("Mindestens ein Admin muss übrig bleiben.")

// Request ist eine Anfrage nach Bearbeitungsrechten.
type Request struct {
	ID          int64
	State       string // offen, angenommen oder abgelehnt
	Reason      string
	Created     time.Time
	UserID      int64
	Name, Email string
}

const requestQuery = `SELECT r.id, r.state, r.reason, r.created, u.id, u.name, u.email FROM access_requests r JOIN users u ON u.id = r.user_id `

// LastRequest liefert die jüngste Anfrage eines Kontos oder nil.
func (s *Service) LastRequest(ctx context.Context, user int64) (*Request, error) {
	rows, err := s.pool.Query(ctx, requestQuery+`WHERE u.id = $1 ORDER BY r.id DESC LIMIT 1`, user)
	if err != nil {
		return nil, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByPos[Request])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// OpenRequests liefert alle offenen Anfragen, die älteste zuerst.
func (s *Service) OpenRequests(ctx context.Context) ([]Request, error) {
	rows, err := s.pool.Query(ctx, requestQuery+`WHERE r.state = 'offen' ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Request])
}

// RequestAccess stellt eine Anfrage nach Bearbeitungsrechten.
func (s *Service) RequestAccess(ctx context.Context, u User) error {
	tag, err := s.pool.Exec(ctx, `INSERT INTO access_requests (user_id, state) SELECT id, 'offen' FROM users WHERE id = $1 AND NOT approved`, u.ID)
	if err != nil {
		return friendly(err)
	}
	if tag.RowsAffected() == 0 {
		return Problem("Du darfst schon bearbeiten.")
	}
	if s.Settings().MailRequest {
		s.notify(ctx, "Neue Rechteanfrage von "+u.Name, u.Name+" ("+u.Email+") möchte Seiten bearbeiten.\n\nAnnehmen oder ablehnen: "+s.opt.Address+"/-/anfragen")
	}
	return nil
}

// Decide beantwortet eine offene Anfrage.
func (s *Service) Decide(ctx context.Context, id int64, accept bool, reason string) error {
	reason = strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(reason, "\x00", ""), ""))
	if len([]rune(reason)) > 500 {
		return Problem("Die Begründung darf höchstens 500 Zeichen lang sein.")
	}
	state := "abgelehnt"
	if accept {
		state, reason = "angenommen", ""
	}
	var u User
	err := s.locked(ctx, func(tx pgx.Tx) error {
		var user int64
		err := tx.QueryRow(ctx, `UPDATE access_requests SET state = $2, reason = $3 WHERE id = $1 AND state = 'offen' RETURNING user_id`, id, state, reason).Scan(&user)
		if errors.Is(err, pgx.ErrNoRows) {
			return Problem("Diese Anfrage ist schon beantwortet.")
		}
		if err != nil {
			return err
		}
		if accept {
			if _, err := tx.Exec(ctx, `UPDATE users SET approved = true WHERE id = $1`, user); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1`, user).Scan(u.fields()...)
	})
	if err == nil && accept {
		s.tellApproved(u)
	}
	return err
}

// Users liefert alle Konten nach Namen sortiert.
func (s *Service) Users(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userColumns+` FROM users u ORDER BY u.name COLLATE "de-x-icu", u.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (u User, err error) { return u, row.Scan(u.fields()...) })
}

// User liefert ein Konto.
func (s *Service) User(ctx context.Context, id int64) (u User, err error) {
	err = s.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1`, id).Scan(u.fields()...)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errGone
	}
	return u, err
}

// SaveUser legt ein Konto an (ID 0) oder ändert es. Ein leeres Passwort
// bleibt unverändert.
func (s *Service) SaveUser(ctx context.Context, u User, password string) (int64, error) {
	var err error
	if u.Name, err = checkName("Der Name", u.Name); err != nil {
		return 0, err
	}
	if u.Email, err = checkEmail(u.Email); err != nil {
		return 0, err
	}
	hash := ""
	if password != "" {
		if err := checkPassword(password, password); err != nil {
			return 0, err
		}
		if hash, err = s.hash(ctx, password); err != nil {
			return 0, err
		}
	}
	if u.ID == 0 {
		u.Approved = u.Approved || u.Admin
		err := s.locked(ctx, func(tx pgx.Tx) error { return insertUser(ctx, tx, &u, hash) })
		if err == nil {
			s.started.Store(true)
		}
		return u.ID, err
	}
	return u.ID, s.change(ctx, u.ID, func(tx pgx.Tx, old *User) error {
		if emailKey(u.Email) != emailKey(old.Email) {
			// Links an die alte Adresse dürfen nicht mehr gelten.
			if _, err := tx.Exec(ctx, `DELETE FROM tokens WHERE user_id = $1`, u.ID); err != nil {
				return err
			}
		}
		if hash != "" {
			if err := replacePassword(ctx, tx, u.ID, hash, nil); err != nil {
				return err
			}
		}
		old.Name, old.Email, old.Confirmed, old.Approved, old.Admin, old.GroupID = u.Name, u.Email, u.Confirmed, u.Approved || u.Admin, u.Admin, u.GroupID
		return nil
	})
}

// SetField ändert eine einzelne Angabe in der Benutzerliste.
func (s *Service) SetField(ctx context.Context, id int64, field string, on bool, group int64) error {
	return s.change(ctx, id, func(_ pgx.Tx, u *User) error {
		switch field {
		case "freigegeben":
			if u.Admin && !on {
				return Problem("Admins sind immer freigegeben. Entziehe zuerst das Adminrecht.")
			}
			u.Approved = on
		case "admin":
			u.Admin, u.Approved = on, u.Approved || on
		case "gruppe":
			u.GroupID = group
		default:
			return Problem("Diese Angabe gibt es nicht.")
		}
		return nil
	})
}

// change ändert ein Konto und achtet darauf, dass ein Admin übrig bleibt.
func (s *Service) change(ctx context.Context, id int64, edit func(pgx.Tx, *User) error) error {
	var before, u User
	err := s.locked(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1 FOR UPDATE`, id).Scan(u.fields()...)
		if errors.Is(err, pgx.ErrNoRows) {
			return errGone
		}
		if err != nil {
			return err
		}
		before = u
		if err := edit(tx, &u); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE users SET name = $2, email = $3, email_key = $4, confirmed = $5, approved = $6, admin = $7,
				group_id = (SELECT id FROM user_groups WHERE id = $8) WHERE id = $1 AND ($8 = 0 OR EXISTS (SELECT FROM user_groups WHERE id = $8))`,
			id, u.Name, u.Email, emailKey(u.Email), u.Confirmed, u.Approved, u.Admin, u.GroupID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Problem("Diese Gruppe gibt es nicht mehr.")
		}
		if u.Approved && !before.Approved {
			if _, err := tx.Exec(ctx, `UPDATE access_requests SET state = 'angenommen' WHERE user_id = $1 AND state = 'offen'`, id); err != nil {
				return err
			}
		}
		return keepAdmin(ctx, tx)
	})
	if err == nil && u.Approved && !before.Approved {
		s.tellApproved(u)
	}
	return err
}

func keepAdmin(ctx context.Context, tx pgx.Tx) error {
	var any bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM users WHERE admin)`).Scan(&any)
	if err == nil && !any {
		return errLastAdmin
	}
	return err
}

// DeleteUser löscht ein fremdes Konto. Seine Bearbeitungen bleiben.
func (s *Service) DeleteUser(ctx context.Context, id, by int64) error {
	if id == by {
		return Problem("Dein eigenes Konto kannst du hier nicht löschen.")
	}
	return s.locked(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errGone
		}
		return keepAdmin(ctx, tx)
	})
}

// Group ordnet Konten in der Benutzerliste. Rechte ändert sie nicht.
type Group struct {
	ID   int64
	Name string
}

// Groups liefert alle Gruppen nach Namen.
func (s *Service) Groups(ctx context.Context) ([]Group, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM user_groups ORDER BY name COLLATE "de-x-icu", id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Group])
}

// SaveGroup legt eine Gruppe an (id 0) oder benennt sie um.
func (s *Service) SaveGroup(ctx context.Context, id int64, name string) error {
	name, err := checkName("Der Gruppenname", name)
	if err != nil {
		return err
	}
	key := strings.ToLower(norm.NFC.String(name))
	if id == 0 {
		_, err = s.pool.Exec(ctx, `INSERT INTO user_groups (name, key) VALUES ($1, $2)`, name, key)
	} else {
		_, err = s.pool.Exec(ctx, `UPDATE user_groups SET name = $2, key = $3 WHERE id = $1`, id, name, key)
	}
	return friendly(err)
}

// DeleteGroup löscht eine Gruppe. Ihre Konten bleiben ohne Gruppe zurück.
func (s *Service) DeleteGroup(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM user_groups WHERE id = $1`, id)
	return err
}

func (s *Service) send(to, subject, text string) {
	s.mailer.Queue(post.Message{To: to, Subject: subject, Text: text + "\n\n-- \n" + s.opt.WikiName() + "\n" + s.opt.Address})
}

// announce meldet ein neues Konto.
func (s *Service) announce(ctx context.Context, u User) {
	if u.Admin || !s.Settings().MailNew {
		return
	}
	text := u.Name + " (" + u.Email + ") hat ein Konto angelegt."
	if !u.Approved {
		text += "\nBearbeiten darf das Konto erst nach einer Freigabe."
	}
	s.notify(ctx, "Neue Registrierung: "+u.Name, text+"\n\nZur Benutzerliste: "+s.opt.Address+"/-/benutzer")
}

func (s *Service) tellApproved(u User) {
	if s.Settings().MailApproved {
		s.send(u.Email, "Dein Konto ist freigegeben", "Hallo "+u.Name+",\n\ndu kannst jetzt Seiten in "+s.opt.WikiName()+" anlegen und bearbeiten.")
	}
}

// notify schreibt den festgelegten Empfängern, sonst allen Admins. Jeder
// bekommt eine eigene Mail.
func (s *Service) notify(ctx context.Context, subject, text string) {
	if !s.mailer.Ready() {
		return
	}
	to := s.Settings().Recipients
	if len(to) == 0 {
		rows, err := s.pool.Query(ctx, `SELECT email FROM users WHERE admin ORDER BY id`)
		if err == nil {
			to, err = pgx.CollectRows(rows, pgx.RowTo[string])
		}
		if err != nil {
			slog.Error("Empfänger der Benachrichtigung nicht ermittelt", "fehler", err)
			return
		}
	}
	for _, email := range to {
		s.send(email, subject, text)
	}
}
