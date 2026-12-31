// Package store kapselt alle Zugriffe auf PostgreSQL.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Beliebige feste Zahl: Zwei gleichzeitig startende Programme sollen die
// Tabellen nicht doppelt anlegen.
const migrationLock = 7031998

// ErrNotFound meldet, dass es die Seite nicht gibt.
var ErrNotFound = errors.New("seite nicht gefunden")

// Store ist die Verbindung zur Datenbank.
type Store struct{ pool *pgxpool.Pool }

// Page ist eine Seite, wie die Ansicht sie braucht.
type Page struct {
	ID                                   int64
	Path, Title, HTML, Description, ETag string
	Headings                             []markup.Heading
}

// Entry ist eine Zeile in einem Verzeichnis.
type Entry struct{ Path, Title string }

// State ist der eingelesene Stand einer Seite.
type State struct {
	ID                   int64
	Path, Hash, RenderID string
}

// Record ist eine Seite, die gespeichert werden soll.
type Record struct {
	State
	Source, ETag string
	Result       markup.Result
	Uses         []string // Anhänge und Verzeichnisse, von denen das HTML abhängt
}

// Open verbindet sich und legt fehlende Tabellen an. Die Datenbank darf beim
// Start noch einige Sekunden brauchen.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		if err = pool.Ping(wait); err == nil {
			break
		}
		select {
		case <-wait.Done():
			pool.Close()
			return nil, fmt.Errorf("datenbank nicht erreichbar: %w", err)
		case <-time.After(500 * time.Millisecond):
		}
	}
	s := &Store{pool}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("tabellen anlegen: %w", err)
	}
	return s, nil
}

// Pool gibt anderen Paketen Zugriff auf ihre eigenen Tabellen.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Close trennt die Verbindung.
func (s *Store) Close() { s.pool.Close() }

// Ping prüft die Verbindung.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
			return err
		}
		return Migrate(ctx, tx, nil)
	})
}

// Migrate bringt die Tabellen im aktuellen Schema auf den Stand, den only
// beschreibt. Ist only nil, ist das der neueste.
func Migrate(ctx context.Context, tx pgx.Tx, only []string) error {
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS migrations (name text PRIMARY KEY, applied timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	files, err := fs.Glob(migrations, "migrations/*.sql") // alphabetisch sortiert
	if err != nil {
		return err
	}
	for _, o := range only {
		if !slices.Contains(files, o) {
			return fmt.Errorf("%s ist unbekannt, die Daten stammen aus einer neueren Fassung des Programms", o)
		}
	}
	for _, f := range files {
		if only != nil && !slices.Contains(only, f) {
			continue
		}
		tag, err := tx.Exec(ctx, `INSERT INTO migrations (name) VALUES ($1) ON CONFLICT DO NOTHING`, f)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		sql, err := migrations.ReadFile(f)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
	}
	return nil
}

// Page lädt eine Seite.
func (s *Store) Page(ctx context.Context, key string) (Page, error) {
	var p Page
	err := s.pool.QueryRow(ctx, `SELECT id, path, title, html, description, etag, headings FROM pages WHERE key = $1`, key).
		Scan(&p.ID, &p.Path, &p.Title, &p.HTML, &p.Description, &p.ETag, &p.Headings)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// List liefert alle Seiten unterhalb eines Ordners, auch aus Unterordnern.
// Ordner in exclude werden ausgelassen.
func (s *Store) List(ctx context.Context, folder string, exclude []string, limit, offset int) (entries []Entry, total int, err error) {
	where := `key LIKE $1 AND NOT key LIKE ANY($2)`
	not := make([]string, len(exclude))
	for i, e := range exclude {
		not[i] = prefixPattern(e)
	}
	args := []any{prefixPattern(folder), not}
	if err = s.pool.QueryRow(ctx, `SELECT count(*) FROM pages WHERE `+where, args...).Scan(&total); err != nil || total == 0 {
		return nil, total, err
	}
	rows, err := s.pool.Query(ctx, `SELECT path, title FROM pages WHERE `+where+
		` ORDER BY title COLLATE "de-x-icu", id LIMIT $3 OFFSET $4`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	entries, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Entry])
	return entries, total, err
}

func prefixPattern(folder string) string {
	if folder == "" {
		return "%"
	}
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(folder) + "/%"
}

// States liefert den eingelesenen Stand aller Seiten.
func (s *Store) States(ctx context.Context) (map[int64]State, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, path, hash, render_id FROM pages`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[State])
	if err != nil {
		return nil, err
	}
	m := make(map[int64]State, len(list))
	for _, st := range list {
		m[st.ID] = st
	}
	return m, nil
}

// Affected nennt die Seiten mit einem Link auf einen der Namen oder mit einem
// der Bestandteile in uses. Links werden ohne Ordner verglichen, weil eine
// neue Seite auch Links ohne Ordner verändert.
func (s *Store) Affected(ctx context.Context, bases, uses []string) ([]int64, error) {
	if len(bases)+len(uses) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT from_page FROM links WHERE target_base = ANY($1)
		UNION SELECT from_page FROM page_uses WHERE what = ANY($2)`, bases, uses)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// Seen ist die letzte Änderung, die in der Datenbank angekommen ist.
func (s *Store) Seen(ctx context.Context) (nr int, err error) {
	err = s.pool.QueryRow(ctx, `SELECT coalesce(max(change), 0) FROM index_state`).Scan(&nr)
	return nr, err
}

// Apply speichert neue und geänderte Seiten und entfernt gelöschte. Leser
// sehen entweder den alten oder den neuen Stand, nie eine Mischung.
// Alles bis zur Änderung head ist damit eingearbeitet.
func (s *Store) Apply(ctx context.Context, changed []Record, removed []int64, head int) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO index_state (one, change) VALUES (true, $1) ON CONFLICT (one) DO UPDATE SET change = $1`, head); err != nil {
			return err
		}
		if len(changed)+len(removed) == 0 {
			return nil
		}
		ids := append([]int64(nil), removed...)
		for _, r := range changed {
			ids = append(ids, r.ID)
		}
		// Erst alles entfernen, damit zwei Seiten ihre Namen tauschen können.
		if _, err := tx.Exec(ctx, `DELETE FROM pages WHERE id = ANY($1)`, ids); err != nil {
			return err
		}
		pageRows := make([][]any, len(changed))
		var linkRows, useRows [][]any
		for i, r := range changed {
			headings := r.Result.Headings
			if headings == nil {
				headings = []markup.Heading{}
			}
			pageRows[i] = []any{r.ID, pages.Key(r.Path), r.Path, pages.Base(r.Path), r.Hash, r.Source, r.Result.HTML,
				headings, r.Result.Description, r.ETag, r.RenderID}
			for _, u := range r.Uses {
				useRows = append(useRows, []any{r.ID, u})
			}
			for _, l := range r.Result.Links {
				key := pages.Key(l.Target)
				linkRows = append(linkRows, []any{r.ID, key, pages.Base(key), pages.Key(l.Resolved)})
			}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"pages"}, []string{"id", "key", "path", "title", "hash", "source", "html",
			"headings", "description", "etag", "render_id"}, pgx.CopyFromRows(pageRows)); err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"page_uses"}, []string{"from_page", "what"}, pgx.CopyFromRows(useRows)); err != nil {
			return err
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"links"}, []string{"from_page", "target_key", "target_base", "resolved"}, pgx.CopyFromRows(linkRows))
		return err
	})
}
