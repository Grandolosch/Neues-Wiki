package accounts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Draft ist ein gesicherter, noch nicht gespeicherter Text. Je Konto und
// Seite gibt es höchstens einen.
type Draft struct {
	PageID  int64 // 0, solange es die Seite nicht gibt
	Path    string
	Base    int // Änderung, auf der er beruht
	Text    string
	Cursor  int
	Changed time.Time
}

func (d Draft) key() string {
	if d.PageID != 0 {
		return ""
	}
	return pages.Key(d.Path)
}

// SaveDraft sichert einen Entwurf und ersetzt den vorigen.
func (s *Service) SaveDraft(ctx context.Context, user int64, d Draft) error {
	text := strings.ReplaceAll(strings.ToValidUTF8(d.Text, "\uFFFD"), "\x00", "")
	_, err := s.pool.Exec(ctx, `INSERT INTO drafts (user_id, page_id, path_key, path, base, text, cursor) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (user_id, page_id, path_key) DO UPDATE SET path = excluded.path, base = excluded.base, text = excluded.text,
			cursor = excluded.cursor, changed = now()`, user, d.PageID, d.key(), d.Path, d.Base, text, d.Cursor)
	return err
}

// Draft liefert den Entwurf eines Kontos oder nil.
func (s *Service) Draft(ctx context.Context, user, page int64, path string) (*Draft, error) {
	d := Draft{PageID: page, Path: path}
	err := s.pool.QueryRow(ctx, `SELECT path, base, text, cursor, changed FROM drafts WHERE user_id = $1 AND page_id = $2 AND path_key = $3`,
		user, page, d.key()).Scan(&d.Path, &d.Base, &d.Text, &d.Cursor, &d.Changed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

// DropDraft löscht einen Entwurf, auch einen aus der Zeit, bevor es die Seite gab.
func (s *Service) DropDraft(ctx context.Context, user, page int64, path string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM drafts WHERE user_id = $1 AND ((page_id = $2 AND page_id <> 0) OR (page_id = 0 AND path_key = $3))`,
		user, page, pages.Key(path))
	return err
}

// Drafts liefert alle Entwürfe eines Kontos, neueste zuerst.
func (s *Service) Drafts(ctx context.Context, user int64) ([]Draft, error) {
	rows, err := s.pool.Query(ctx, `SELECT page_id, path, base, text, cursor, changed FROM drafts WHERE user_id = $1 ORDER BY changed DESC`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Draft])
}

// CountDrafts zählt die Entwürfe aller Konten zu einer Seite.
func (s *Service) CountDrafts(ctx context.Context, page int64) (n int, err error) {
	err = s.pool.QueryRow(ctx, `SELECT count(*) FROM drafts WHERE page_id = $1`, page).Scan(&n)
	return n, err
}
