package talk

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
)

// Zustände eines Tickets. Alles außer Open liegt im Archiv.
const (
	Pending   = "offen"
	Withdrawn = "zurückgezogen"
	Closed    = "geschlossen"
	Done      = "erledigt"
)

// Arten von Nachrichten.
const (
	Text   = "nachricht"
	Note   = "notiz"
	System = "system"
)

const errNoTicket = accounts.Problem("Dieses Ticket gibt es nicht.")

// Ticket ist ein vertrauliches Gespräch zwischen einem Konto und den Admins.
type Ticket struct {
	ID       int64
	UserID   int64
	Owner    string
	Subject  string
	State    string
	Created  time.Time
	Last     time.Time // letzte Aktivität, die der Leser sehen darf
	Unread   int
	Answered bool // ein Admin hat schon geschrieben
}

// Open meldet, ob das Ticket noch nicht im Archiv liegt.
func (t Ticket) Open() bool { return t.State == Pending }

// Message ist ein Beitrag in einem Ticket.
type Message struct {
	ID      int64
	UserID  int64 // 0, wenn es das Konto nicht mehr gibt
	Author  string
	Support bool
	Kind    string
	Text    string // bei Systemnachrichten der neue Zustand
	Created time.Time
	New     bool
}

// Notizen sieht nur, wer Admin ist und wem das Ticket nicht selbst gehört.
// $1 ist der Leser, $2 meldet, ob er Admin ist.
const (
	ticketVisible  = `(t.user_id = $1 OR $2)`
	messageVisible = `(m.kind <> 'notiz' OR ($2 AND t.user_id <> $1))`
	ticketQuery    = `SELECT t.id, t.user_id, u.name, t.subject, t.state, t.created, m.last, m.unread, m.answered
		FROM tickets t JOIN users u ON u.id = t.user_id
		LEFT JOIN ticket_reads r ON r.ticket_id = t.id AND r.user_id = $1
		CROSS JOIN LATERAL (SELECT coalesce(max(m.created), t.created) AS last,
			count(*) FILTER (WHERE m.id > coalesce(r.last, 0) AND m.user_id IS DISTINCT FROM $1 AND (t.state = 'offen' OR t.user_id = $1)) AS unread,
			coalesce(bool_or(m.support AND m.kind = 'nachricht'), false) AS answered
			FROM ticket_messages m WHERE m.ticket_id = t.id AND ` + messageVisible + `) m
		WHERE ` + ticketVisible
)

// Tickets liefert offene oder archivierte Tickets, die mit der jüngsten
// Aktivität zuerst. Admins sehen alle, sonst jeder nur die eigenen.
func (s *Service) Tickets(ctx context.Context, who accounts.User, archive bool, limit, offset int) (list []Ticket, total int, err error) {
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tickets t WHERE `+ticketVisible+` AND (state <> 'offen') = $3`, who.ID, who.Admin, archive).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, ticketQuery+` AND (t.state <> 'offen') = $3 ORDER BY m.last DESC, t.id DESC LIMIT $4 OFFSET $5`, who.ID, who.Admin, archive, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket])
	return list, total, err
}

// Ticket liefert ein Ticket mit seinen Nachrichten und merkt sich, dass sie
// gelesen sind. Wer es nicht sehen darf, erfährt auch nicht, dass es es gibt.
func (s *Service) Ticket(ctx context.Context, who accounts.User, id int64) (Ticket, []Message, error) {
	var t Ticket
	rows, err := s.pool.Query(ctx, ticketQuery+` AND t.id = $3`, who.ID, who.Admin, id)
	if err != nil {
		return t, nil, err
	}
	if t, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Ticket]); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = errNoTicket
		}
		return t, nil, err
	}
	rows, err = s.pool.Query(ctx, `SELECT m.id, coalesce(m.user_id, 0), m.author, m.support, m.kind, m.text, m.created,
			m.user_id IS DISTINCT FROM $1 AND m.id > coalesce((SELECT last FROM ticket_reads WHERE ticket_id = t.id AND user_id = $1), 0)
		FROM ticket_messages m JOIN tickets t ON t.id = m.ticket_id WHERE t.id = $3 AND `+ticketVisible+` AND `+messageVisible+` ORDER BY m.id`, who.ID, who.Admin, id)
	if err != nil {
		return t, nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
	if err != nil || len(list) == 0 {
		return t, list, err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO ticket_reads (ticket_id, user_id, last) SELECT id, $2, $3 FROM tickets WHERE id = $1
		ON CONFLICT (ticket_id, user_id) DO UPDATE SET last = excluded.last WHERE ticket_reads.last < excluded.last`, id, who.ID, list[len(list)-1].ID)
	return t, list, err
}

// NoTicket meldet, ob ein Ticket fehlt oder nicht sichtbar ist.
func NoTicket(err error) bool { return errors.Is(err, errNoTicket) }

// Create legt ein Ticket für das Konto owner an. Für andere können das nur Admins.
func (s *Service) Create(ctx context.Context, by accounts.User, owner int64, subject, text string) (id int64, err error) {
	if by.ID == 0 || owner != by.ID && !by.Admin {
		return 0, errNoTicket
	}
	if subject, err = checkText("Der Betreff", oneLine(subject), MaxSubject); err != nil {
		return 0, err
	}
	if text, err = checkText("Die Nachricht", text, MaxText); err != nil {
		return 0, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7032, $1)`, int32(by.ID)); err != nil { //nolint:gosec // nur eine Sperre
			return err
		}
		// Ein doppelter Klick soll kein zweites Ticket ergeben.
		err := tx.QueryRow(ctx, `SELECT t.id FROM tickets t JOIN ticket_messages m ON m.ticket_id = t.id
			WHERE t.user_id = $1 AND t.subject = $2 AND m.user_id = $3 AND m.text = $4 AND t.state = 'offen' AND t.created > now() - interval '1 minute' LIMIT 1`,
			owner, subject, by.ID, text).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO tickets (user_id, subject) SELECT id, $2 FROM users WHERE id = $1 RETURNING id`, owner, subject).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return accounts.Problem("Dieses Konto gibt es nicht mehr.")
		}
		if err != nil {
			return err
		}
		return post(ctx, tx, by, id, owner != by.ID, Text, text)
	})
	return id, err
}

func post(ctx context.Context, tx pgx.Tx, by accounts.User, ticket int64, support bool, kind, text string) error {
	_, err := tx.Exec(ctx, `INSERT INTO ticket_messages (ticket_id, user_id, author, support, kind, text) VALUES ($1, $2, $3, $4, $5, $6)`,
		ticket, by.ID, by.Name, support, kind, text)
	return err
}

// within sperrt ein Ticket, damit Nachrichten in der Reihenfolge ihrer
// Nummern erscheinen, und führt eine Änderung daran aus. support meldet, ob
// jemand als Admin und nicht als Besitzer handelt.
func (s *Service) within(ctx context.Context, by accounts.User, id int64, do func(tx pgx.Tx, state string, support bool) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var owner int64
		var state string
		err := tx.QueryRow(ctx, `SELECT user_id, state FROM tickets WHERE id = $1 FOR UPDATE`, id).Scan(&owner, &state)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && owner != by.ID && !by.Admin {
			return errNoTicket
		}
		if err != nil {
			return err
		}
		return do(tx, state, owner != by.ID)
	})
}

// Answer schreibt in ein Ticket. Eine Nachricht holt es aus dem Archiv
// zurück, eine interne Notiz nicht.
func (s *Service) Answer(ctx context.Context, by accounts.User, id int64, text string, note bool) error {
	return s.within(ctx, by, id, func(tx pgx.Tx, state string, support bool) error {
		text, err := checkText("Die Nachricht", text, MaxText)
		if err != nil {
			return err
		}
		if note {
			if !support {
				return accounts.Problem("Interne Notizen schreiben nur Admins.")
			}
			return post(ctx, tx, by, id, true, Note, text)
		}
		// Auch hier zählt ein doppelter Klick nur einmal.
		var twice bool
		err = tx.QueryRow(ctx, `SELECT coalesce((SELECT user_id = $2 AND kind = 'nachricht' AND text = $3 AND created > now() - interval '1 minute'
			FROM ticket_messages WHERE ticket_id = $1 ORDER BY id DESC LIMIT 1), false)`, id, by.ID, text).Scan(&twice)
		if err != nil || twice {
			return err
		}
		if state != Pending {
			if err := setState(ctx, tx, by, id, support, Pending); err != nil {
				return err
			}
		}
		return post(ctx, tx, by, id, support, Text, text)
	})
}

func setState(ctx context.Context, tx pgx.Tx, by accounts.User, id int64, support bool, state string) error {
	if _, err := tx.Exec(ctx, `UPDATE tickets SET state = $2 WHERE id = $1`, id, state); err != nil {
		return err
	}
	return post(ctx, tx, by, id, support, System, state)
}

// Finish legt ein Ticket ins Archiv: Admins als erledigt, der Besitzer als
// geschlossen oder, solange kein Admin geantwortet hat, als zurückgezogen.
func (s *Service) Finish(ctx context.Context, by accounts.User, id int64) error {
	return s.within(ctx, by, id, func(tx pgx.Tx, state string, support bool) error {
		if state != Pending {
			return nil
		}
		next := Done
		if !support {
			var answered bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM ticket_messages WHERE ticket_id = $1 AND support AND kind = 'nachricht')`, id).Scan(&answered); err != nil {
				return err
			}
			next = Withdrawn
			if answered {
				next = Closed
			}
		}
		return setState(ctx, tx, by, id, support, next)
	})
}

// Remove löscht ein archiviertes Ticket endgültig.
func (s *Service) Remove(ctx context.Context, by accounts.User, id int64) error {
	return s.within(ctx, by, id, func(tx pgx.Tx, state string, _ bool) error {
		if !by.Admin {
			return accounts.Problem("Tickets löschen dürfen nur Admins.")
		}
		if state == Pending {
			return accounts.Problem("Endgültig löschen lässt sich nur ein Ticket im Archiv.")
		}
		_, err := tx.Exec(ctx, `DELETE FROM tickets WHERE id = $1`, id)
		return err
	})
}
