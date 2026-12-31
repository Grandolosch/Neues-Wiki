// Package talk führt Kommentare, Benachrichtigungen und Support-Tickets.
package talk

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
)

// Grenzwerte in Zeichen.
const (
	MaxText    = 5000
	MaxSubject = 200
)

const errNoComment = accounts.Problem("Diesen Kommentar gibt es nicht mehr.")

// Comment ist ein Kommentar zu einer Seite.
type Comment struct {
	ID       int64
	PageID   int64
	Parent   int64 // erster Kommentar der Gruppe, 0 bei ihm selbst
	Answers  int64 // der Kommentar, auf den er antwortet
	UserID   int64 // 0, wenn es das Konto nicht mehr oder nie gab
	Author   string
	Imported bool
	Text     string
	Created  time.Time
	Edited   bool
	Deleted  bool
	New      bool // für den Leser neu
}

const commentColumns = `c.id, c.page_id, coalesce(c.parent, 0), coalesce(c.answers, 0), coalesce(c.user_id, 0), c.author, c.imported,
	c.text, c.created, c.edited IS NOT NULL, c.deleted IS NOT NULL`

// Thread ist ein Kommentar mit allen Antworten, die älteste zuerst.
type Thread struct {
	Comment
	Replies []Comment
}

// State fasst die Kommentare einer Seite zusammen. Rev wechselt mit jeder
// Änderung.
type State struct {
	Count int
	Rev   int64
}

// Service führt alles rund um Kommentare und Tickets aus.
type Service struct {
	pool   *pgxpool.Pool
	mu     sync.RWMutex
	states map[int64]State // nur Seiten, die je einen Kommentar hatten
}

// Open zählt die vorhandenen Kommentare. So kosten Seiten ohne Kommentare
// beim Lesen keine Abfrage.
func Open(ctx context.Context, pool *pgxpool.Pool) (*Service, error) {
	s := &Service{pool: pool, states: map[int64]State{}}
	rows, err := pool.Query(ctx, `SELECT page_id, count(*) FILTER (WHERE deleted IS NULL) FROM comments GROUP BY page_id`)
	if err != nil {
		return nil, err
	}
	rev := time.Now().UnixNano()
	var page int64
	var n int
	_, err = pgx.ForEachRow(rows, []any{&page, &n}, func() error {
		s.states[page] = State{n, rev}
		return nil
	})
	return s, err
}

// State nennt die Zahl der Kommentare einer Seite.
func (s *Service) State(page int64) State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.states[page]
}

// Pages liefert die Nummern aller Seiten mit Kommentaren.
func (s *Service) Pages() []int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []int64
	for id, st := range s.states {
		if st.Count > 0 {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// touched zählt neu. Unter der Sperre, damit nie ein älterer Stand gewinnt.
func (s *Service) touched(ctx context.Context, pages ...int64) error {
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, page := range pages {
		st := s.states[page]
		st.Rev = max(st.Rev+1, time.Now().UnixNano())
		err := s.pool.QueryRow(ctx, `SELECT count(*) FROM comments WHERE page_id = $1 AND deleted IS NULL`, page).Scan(&st.Count)
		s.states[page] = st
		if err != nil {
			return err
		}
	}
	return nil
}

func checkText(what, text string, limit int) (string, error) {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "").Replace(strings.ToValidUTF8(text, ""))
	text = strings.TrimSpace(text)
	if n := len([]rune(text)); n == 0 {
		return "", accounts.Problem(what + " ist leer.")
	} else if n > limit {
		return "", accounts.Problem(what + " ist zu lang. Erlaubt sind " + strconv.Itoa(limit) + " Zeichen, es sind " + strconv.Itoa(n) + ".")
	}
	return text, nil
}

func comments(rows pgx.Rows, err error) ([]Comment, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Comment])
}

// Threads liefert die Kommentare einer Seite, die neueste Gruppe zuerst.
func (s *Service) Threads(ctx context.Context, page int64, limit, offset int) ([]Thread, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM comments WHERE page_id = $1 AND parent IS NULL`, page).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id FROM comments WHERE page_id = $1 AND parent IS NULL ORDER BY id DESC LIMIT $2 OFFSET $3`, page, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, 0, err
	}
	list, err := s.threads(ctx, ids, 0)
	return list, total, err
}

// threads lädt Gruppen in der Reihenfolge von ids und kennzeichnet, was für
// user neu ist.
func (s *Service) threads(ctx context.Context, ids []int64, user int64) ([]Thread, error) {
	all, err := comments(s.pool.Query(ctx, `SELECT `+commentColumns+`, coalesce(n.reply AND NOT n.seen, false)
		FROM comments c LEFT JOIN notices n ON n.comment_id = c.id AND n.user_id = $2
		WHERE c.id = ANY($1) OR c.parent = ANY($1) ORDER BY c.id`, ids, user))
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	for i, id := range ids {
		at[id] = i
	}
	out := make([]Thread, len(ids))
	for _, c := range all {
		if c.Parent == 0 {
			out[at[c.ID]].Comment = c
		} else {
			t := &out[at[c.Parent]]
			t.Replies = append(t.Replies, c)
		}
	}
	return out, nil
}

// Comment liefert einen Kommentar.
func (s *Service) Comment(ctx context.Context, id int64) (Comment, error) {
	list, err := comments(s.pool.Query(ctx, `SELECT `+commentColumns+`, false FROM comments c WHERE c.id = $1`, id))
	if err == nil && len(list) == 0 {
		err = errNoComment
	}
	if err != nil {
		return Comment{}, err
	}
	return list[0], nil
}

// Before zählt, wie viele Gruppen derselben Seite vor der des Kommentars stehen.
func (s *Service) Before(ctx context.Context, c Comment) (n int, err error) {
	err = s.pool.QueryRow(ctx, `SELECT count(*) FROM comments WHERE page_id = $1 AND parent IS NULL AND id > $2`, c.PageID, c.group()).Scan(&n)
	return n, err
}

func (c Comment) group() int64 {
	if c.Parent != 0 {
		return c.Parent
	}
	return c.ID
}

// Write speichert einen Kommentar. answers ist 0 oder der Kommentar, auf den
// er antwortet. editors sind die Konten, die an der Seite geschrieben haben.
func (s *Service) Write(ctx context.Context, by accounts.User, page, answers int64, text string, editors []int64) (int64, error) {
	text, err := checkText("Der Kommentar", text, MaxText)
	if err != nil {
		return 0, err
	}
	var id int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7032, $1)`, int32(by.ID)); err != nil { //nolint:gosec // nur eine Sperre
			return err
		}
		// Ein doppelter Klick soll keinen zweiten Kommentar ergeben.
		err := tx.QueryRow(ctx, `SELECT id FROM comments WHERE user_id = $1 AND page_id = $2 AND coalesce(answers, 0) = $3 AND text = $4
			AND deleted IS NULL AND created > now() - interval '1 minute' LIMIT 1`, by.ID, page, answers, text).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var parent *int64
		var to []int64 // wer eine Antwort bekommt
		if answers != 0 {
			var group int64
			var answered *int64
			var gone bool
			err := tx.QueryRow(ctx, `SELECT coalesce(parent, id), user_id, deleted IS NOT NULL FROM comments WHERE id = $1 AND page_id = $2 FOR SHARE`, answers, page).Scan(&group, &answered, &gone)
			if errors.Is(err, pgx.ErrNoRows) || gone {
				return errNoComment
			}
			if err != nil {
				return err
			}
			parent = &group
			if answered != nil {
				to = append(to, *answered)
			}
			var opener *int64
			if err := tx.QueryRow(ctx, `SELECT user_id FROM comments WHERE id = $1 AND deleted IS NULL`, group).Scan(&opener); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if opener != nil {
				to = append(to, *opener)
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO comments (page_id, parent, answers, user_id, author, text) VALUES ($1, $2, nullif($3, 0), $4, $5, $6) RETURNING id`,
			page, parent, answers, by.ID, by.Name, text).Scan(&id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO notices (user_id, comment_id, reply)
			SELECT id, $1, coalesce(id = ANY($2), false) FROM users WHERE id <> $4 AND (id = ANY($2) OR id = ANY($3))`, id, to, editors, by.ID)
		return err
	})
	if err != nil {
		return 0, err
	}
	return id, s.touched(ctx, page)
}

// MayChange meldet, ob jemand einen Kommentar ändern und löschen darf.
func (c Comment) MayChange(u accounts.User) bool {
	return !c.Deleted && u.ID != 0 && (u.Admin || c.UserID == u.ID)
}

// Edit ändert den Text eines Kommentars.
func (s *Service) Edit(ctx context.Context, by accounts.User, id int64, text string) error {
	text, err := checkText("Der Kommentar", text, MaxText)
	if err != nil {
		return err
	}
	return s.alter(ctx, by, id, `UPDATE comments SET text = $2, edited = now() WHERE id = $1 AND text <> $2`, id, text)
}

// Delete entfernt den Text eines Kommentars. Ein Platzhalter bleibt stehen.
func (s *Service) Delete(ctx context.Context, by accounts.User, id int64) error {
	return s.alter(ctx, by, id, `WITH n AS (DELETE FROM notices WHERE comment_id = $1)
		UPDATE comments SET text = '', edited = NULL, deleted = now() WHERE id = $1`, id)
}

func (s *Service) alter(ctx context.Context, by accounts.User, id int64, query string, args ...any) error {
	var c Comment
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		list, err := comments(tx.Query(ctx, `SELECT `+commentColumns+`, false FROM comments c WHERE c.id = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if len(list) == 0 || list[0].Deleted {
			return errNoComment
		}
		if c = list[0]; !c.MayChange(by) {
			return accounts.Problem("Du kannst nur eigene Kommentare ändern und löschen.")
		}
		_, err = tx.Exec(ctx, query, args...)
		return err
	})
	if err != nil {
		return err
	}
	return s.touched(ctx, c.PageID)
}

// Mine liefert die Gruppen, in denen ein Konto geschrieben hat, die mit der
// jüngsten Aktivität zuerst.
func (s *Service) Mine(ctx context.Context, user int64, limit, offset int) (list []Thread, total int, err error) {
	rows, err := s.pool.Query(ctx, `WITH mine AS (SELECT DISTINCT coalesce(parent, id) AS id FROM comments WHERE user_id = $1 AND deleted IS NULL)
		SELECT m.id, count(*) OVER () FROM mine m
		ORDER BY (SELECT max(c.id) FROM comments c WHERE c.id = m.id OR c.parent = m.id) DESC LIMIT $2 OFFSET $3`, user, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	var ids []int64
	var id int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &total}, func() error { ids = append(ids, id); return nil }); err != nil {
		return nil, 0, err
	}
	list, err = s.threads(ctx, ids, user)
	return list, total, err
}

// OnMyPages liefert die jüngsten Kommentare anderer auf Seiten, die ein Konto
// bearbeitet hat.
func (s *Service) OnMyPages(ctx context.Context, user int64, limit int) ([]Comment, error) {
	return comments(s.pool.Query(ctx, `SELECT `+commentColumns+`, NOT n.seen FROM notices n JOIN comments c ON c.id = n.comment_id
		WHERE n.user_id = $1 AND NOT n.reply ORDER BY n.seen, c.id DESC LIMIT $2`, user, limit))
}

// See merkt sich, dass ein Konto diese Kommentare gesehen hat.
func (s *Service) See(ctx context.Context, user int64, ids ...int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE notices SET seen = true WHERE user_id = $1 AND comment_id = ANY($2) AND NOT seen`, user, ids)
	return err
}

// Latest liefert die neuesten Kommentare des ganzen Wikis.
func (s *Service) Latest(ctx context.Context, limit, offset int) (list []Comment, total int, err error) {
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM comments WHERE deleted IS NULL`).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err = comments(s.pool.Query(ctx, `SELECT `+commentColumns+`, false FROM comments c WHERE deleted IS NULL ORDER BY c.id DESC LIMIT $1 OFFSET $2`, limit, offset))
	return list, total, err
}

// Move ordnet alle Kommentare einer Seite einer anderen zu.
func (s *Service) Move(ctx context.Context, from, to int64) error {
	if _, err := s.pool.Exec(ctx, `UPDATE comments SET page_id = $2 WHERE page_id = $1`, from, to); err != nil {
		return err
	}
	return s.touched(ctx, from, to)
}

func oneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

// StrayReplies liefert neue Antworten in Gruppen, in denen kein eigener
// Kommentar mehr steht.
func (s *Service) StrayReplies(ctx context.Context, user int64) ([]Comment, error) {
	return comments(s.pool.Query(ctx, `SELECT `+commentColumns+`, true FROM notices n JOIN comments c ON c.id = n.comment_id
		WHERE n.user_id = $1 AND n.reply AND NOT n.seen AND NOT EXISTS (SELECT FROM comments o
			WHERE o.user_id = $1 AND o.deleted IS NULL AND (o.id = c.parent OR o.parent = c.parent)) ORDER BY c.id DESC`, user))
}

// Count zählt alle Kommentare, die noch einen Text haben.
func (s *Service) Count(ctx context.Context) (n int, err error) {
	err = s.pool.QueryRow(ctx, `SELECT count(*) FROM comments WHERE deleted IS NULL`).Scan(&n)
	return n, err
}

// Everything liefert alle Kommentare je Seite, auch die gelöschten ohne Text.
func (s *Service) Everything(ctx context.Context) (map[int64][]Thread, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+commentColumns+`, false FROM comments c ORDER BY c.id`)
	list, err := comments(rows, err)
	if err != nil {
		return nil, err
	}
	out := map[int64][]Thread{}
	at := map[int64]int{} // erster Kommentar -> Platz in der Liste seiner Seite
	for _, c := range list {
		if c.Parent == 0 {
			at[c.ID] = len(out[c.PageID])
			out[c.PageID] = append(out[c.PageID], Thread{Comment: c})
		} else {
			t := &out[c.PageID][at[c.Parent]]
			t.Replies = append(t.Replies, c)
		}
	}
	return out, nil
}
