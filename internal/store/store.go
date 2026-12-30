// Package store kapselt alle Zugriffe auf PostgreSQL.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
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
	Path, Title, HTML, Description, ETag string
	Headings                             []markup.Heading
}

// Entry ist eine Zeile in einem Verzeichnis.
type Entry struct{ Path, Title string }

// FileState ist der zuletzt eingelesene Stand einer Datei.
type FileState struct {
	Path, File, RenderID string
	Size, Time           int64
}

// Record ist eine Seite, die gespeichert werden soll.
type Record struct {
	FileState
	Source, ETag string
	Result       markup.Result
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

// Close trennt die Verbindung.
func (s *Store) Close() { s.pool.Close() }

// Ping prüft die Verbindung.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS migrations (name text PRIMARY KEY, applied timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		files, err := fs.Glob(migrations, "migrations/*.sql") // alphabetisch sortiert
		if err != nil {
			return err
		}
		for _, f := range files {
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
	})
}

// Page lädt eine Seite.
func (s *Store) Page(ctx context.Context, key string) (Page, error) {
	var p Page
	err := s.pool.QueryRow(ctx, `SELECT path, title, html, description, etag, headings FROM pages WHERE key = $1`, key).
		Scan(&p.Path, &p.Title, &p.HTML, &p.Description, &p.ETag, &p.Headings)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// Source lädt den unformatierten Text einer Seite.
func (s *Store) Source(ctx context.Context, key string) (string, error) {
	var src string
	err := s.pool.QueryRow(ctx, `SELECT source FROM pages WHERE key = $1`, key).Scan(&src)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return src, err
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

// Files liefert den eingelesenen Stand aller Dateien, nach Vergleichsform.
func (s *Store) Files(ctx context.Context) (map[string]FileState, error) {
	rows, err := s.pool.Query(ctx, `SELECT path, file, render_id, file_size, file_time FROM pages`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[FileState])
	if err != nil {
		return nil, err
	}
	m := make(map[string]FileState, len(list))
	for _, f := range list {
		m[pages.Key(f.Path)] = f
	}
	return m, nil
}

// LinkingTo nennt die Seiten mit einem Link auf einen der Namen. Verglichen
// wird ohne Ordner, weil eine neue Seite auch Links ohne Ordner verändert.
func (s *Store) LinkingTo(ctx context.Context, bases []string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT p.key FROM links l JOIN pages p ON p.id = l.from_page WHERE l.target_base = ANY($1)`, bases)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Apply speichert neue und geänderte Seiten und entfernt gelöschte. Leser
// sehen entweder den alten oder den neuen Stand, nie eine Mischung.
func (s *Store) Apply(ctx context.Context, changed []Record, removed []string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if len(removed) > 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM pages WHERE key = ANY($1)`, removed); err != nil {
				return err
			}
		}
		b := &pgx.Batch{}
		flush := func() error {
			err := tx.SendBatch(ctx, b).Close()
			b = &pgx.Batch{}
			return err
		}
		for _, r := range changed {
			key := pages.Key(r.Path)
			headings := r.Result.Headings
			if headings == nil {
				headings = []markup.Heading{}
			}
			b.Queue(`INSERT INTO pages (key, path, title, folder, file, file_size, file_time, source, html, headings, description, etag, render_id)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
				ON CONFLICT (key) DO UPDATE SET path=EXCLUDED.path, title=EXCLUDED.title, folder=EXCLUDED.folder, file=EXCLUDED.file,
					file_size=EXCLUDED.file_size, file_time=EXCLUDED.file_time, source=EXCLUDED.source, html=EXCLUDED.html,
					headings=EXCLUDED.headings, description=EXCLUDED.description, etag=EXCLUDED.etag, render_id=EXCLUDED.render_id`,
				key, r.Path, pages.Base(r.Path), pages.Folder(key), r.File, r.Size, r.Time, r.Source, r.Result.HTML,
				headings, r.Result.Description, r.ETag, r.RenderID)
			b.Queue(`DELETE FROM links WHERE from_page = (SELECT id FROM pages WHERE key = $1)`, key)
			if n := len(r.Result.Links); n > 0 {
				targets, bases, resolved := make([]string, n), make([]string, n), make([]string, n)
				for i, l := range r.Result.Links {
					targets[i] = pages.Key(l.Target)
					bases[i] = pages.Base(targets[i])
					resolved[i] = pages.Key(l.Resolved)
				}
				b.Queue(`INSERT INTO links (from_page, target_key, target_base, resolved)
					SELECT p.id, t.* FROM pages p, unnest($2::text[], $3::text[], $4::text[]) t WHERE p.key = $1`,
					key, targets, bases, resolved)
			}
			if b.Len() >= 1500 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		if b.Len() == 0 {
			return nil
		}
		return flush()
	})
}
