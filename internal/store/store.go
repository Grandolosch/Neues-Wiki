// Package store kapselt alle Zugriffe auf PostgreSQL.
package store

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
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

// Content ist, was die Suche und die Verzeichnisse von einer Seite brauchen.
type Content struct {
	ID       int64
	Path     string
	Source   string
	Headings []markup.Heading
	Links    []markup.Link
}

// Contents liest alle Seiten.
func (s *Store) Contents(ctx context.Context) ([]Content, error) {
	var out []Content
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, path, source, headings FROM pages ORDER BY id`)
		if err != nil {
			return err
		}
		at := map[int64]int{}
		var c Content
		if _, err := pgx.ForEachRow(rows, []any{&c.ID, &c.Path, &c.Source, &c.Headings}, func() error {
			at[c.ID] = len(out)
			out = append(out, c)
			c.Headings = nil // sonst teilen sich die Seiten den Speicher
			return nil
		}); err != nil {
			return err
		}
		if rows, err = tx.Query(ctx, `SELECT from_page, target_key, resolved, places, lines FROM links ORDER BY from_page, target_key`); err != nil {
			return err
		}
		var id int64
		var l markup.Link
		var places, lines []int32
		_, err = pgx.ForEachRow(rows, []any{&id, &l.Target, &l.Resolved, &places, &lines}, func() error {
			l.Places = make([]markup.Place, len(places))
			for i := range places {
				l.Places[i] = markup.Place{Nr: int(places[i]), Line: int(lines[i])}
			}
			p := &out[at[id]]
			p.Links = append(p.Links, l)
			return nil
		})
		return err
	})
	return out, err
}

// Setting liest eine Einstellung. Fehlt sie, bleibt into unverändert.
func (s *Store) Setting(ctx context.Context, name string, into any) (found bool, err error) {
	var raw []byte
	err = s.pool.QueryRow(ctx, `SELECT value FROM settings WHERE name = $1`, name).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, into)
}

// SetSetting speichert eine Einstellung.
func (s *Store) SetSetting(ctx context.Context, name string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO settings (name, value) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, raw)
	return err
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
				places, lines := make([]int32, len(l.Places)), make([]int32, len(l.Places))
				for i, p := range l.Places {
					places[i], lines[i] = int32(p.Nr), int32(p.Line) //nolint:gosec // Texte sind höchstens 5 MB lang
				}
				linkRows = append(linkRows, []any{r.ID, key, pages.Base(key), l.Resolved, places, lines})
			}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"pages"}, []string{"id", "key", "path", "title", "hash", "source", "html",
			"headings", "description", "etag", "render_id"}, pgx.CopyFromRows(pageRows)); err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"page_uses"}, []string{"from_page", "what"}, pgx.CopyFromRows(useRows)); err != nil {
			return err
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"links"}, []string{"from_page", "target_key", "target_base", "resolved", "places", "lines"}, pgx.CopyFromRows(linkRows))
		return err
	})
}

// NetLayout ist eine gespeicherte Anordnung des globalen Netzes.
type NetLayout struct {
	Print  uint64
	Size   int
	Points map[string][2]float32
}

// NetLayout liest eine Anordnung. Fehlt sie, ist das Ergebnis leer.
func (s *Store) NetLayout(ctx context.Context, model string) (NetLayout, error) {
	var l NetLayout
	var print int64
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT print, size, points FROM net_layout WHERE model = $1`, model).Scan(&print, &l.Size, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	l.Print = uint64(print) //nolint:gosec // nur ein anderer Name für dieselben Bits
	return l, json.Unmarshal(raw, &l.Points)
}

// SetNetLayout speichert eine Anordnung.
func (s *Store) SetNetLayout(ctx context.Context, model string, l NetLayout) error {
	raw, err := json.Marshal(l.Points)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO net_layout (model, print, size, points) VALUES ($1, $2, $3, $4)
		ON CONFLICT (model) DO UPDATE SET print = excluded.print, size = excluded.size, points = excluded.points`,
		model, int64(l.Print), l.Size, raw) //nolint:gosec // nur ein anderer Name für dieselben Bits
	return err
}
