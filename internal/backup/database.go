package backup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Grandolosch/Neues-Wiki/internal/store"
)

// tables sind alle Tabellen, deren Inhalt es nur in der Datenbank gibt. Die
// Reihenfolge beachtet, welche auf welche verweist.
var tables = []string{"settings", "user_groups", "users", "access_requests", "drafts", "comments", "notices", "tickets", "ticket_messages", "ticket_reads", "stat_days", "stat_pages"}

// skipped fehlen in der Sicherung mit Absicht: Seiten, Links und Ähnliches entstehen neu
// aus den Versionen, Anmeldungen sollen eine
// Rückkehr nicht überleben, und Messwerte sind das Aufheben nicht wert.
var skipped = []string{"migrations", "pages", "links", "page_uses", "index_state", "net_layout", "sessions", "tokens", "devices", "stat_traffic", "stat_loads"}

type table struct {
	Name     string   `json:"tabelle"`
	Columns  []string `json:"spalten"`
	Rows     int64    `json:"zeilen"`
	SHA256   string   `json:"pruefsumme"`
	Sequence int64    `json:"letzte_nummer,omitempty"`
}

// checkTables verhindert, dass eine neue Tabelle in der Sicherung vergessen wird.
func checkTables(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = current_schema()`)
	if err != nil {
		return err
	}
	have, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, t := range have {
		if !slices.Contains(tables, t) && !slices.Contains(skipped, t) {
			return fmt.Errorf("die Tabelle %s fehlt in der Liste der Sicherung", t)
		}
	}
	return nil
}

// dump schreibt alle Tabellen in dir, alle vom selben Augenblick.
func dump(ctx context.Context, pool *pgxpool.Pool, dir string) (list []table, migrations []string, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := checkTables(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT name FROM migrations ORDER BY name`)
		if err != nil {
			return err
		}
		if migrations, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		for _, name := range tables {
			t, err := dumpTable(ctx, tx, name, filepath.Join(dir, name+".txt"))
			if err != nil {
				return fmt.Errorf("tabelle %s: %w", name, err)
			}
			list = append(list, t)
		}
		return nil
	})
	return list, migrations, err
}

func dumpTable(ctx context.Context, tx pgx.Tx, name, file string) (t table, err error) {
	t.Name = name
	rows, err := tx.Query(ctx, `SELECT column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = $1 ORDER BY ordinal_position`, name)
	if err != nil {
		return t, err
	}
	if t.Columns, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return t, err
	}
	if slices.Contains(t.Columns, "id") {
		if err := tx.QueryRow(ctx, `SELECT coalesce(pg_sequence_last_value(pg_get_serial_sequence($1, 'id')::regclass), 0)`, name).Scan(&t.Sequence); err != nil {
			return t, err
		}
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return t, err
	}
	defer f.Close()
	sum := sha256.New()
	tag, err := tx.Conn().PgConn().CopyTo(ctx, io.MultiWriter(f, sum), `COPY `+name+` (`+quoted(t.Columns)+`) TO STDOUT`)
	if err != nil {
		return t, err
	}
	t.Rows, t.SHA256 = tag.RowsAffected(), hex.EncodeToString(sum.Sum(nil))
	return t, f.Sync()
}

func quoted(columns []string) string {
	out := make([]string, len(columns))
	for i, c := range columns {
		out[i] = pgx.Identifier{c}.Sanitize()
	}
	return strings.Join(out, ", ")
}

// load legt im aktuellen, leeren Schema die damaligen Tabellen an, füllt sie
// und bringt sie danach auf den heutigen Stand.
func load(ctx context.Context, tx pgx.Tx, dir string, list []table, migrations []string) error {
	if err := store.Migrate(ctx, tx, migrations); err != nil {
		return err
	}
	for _, t := range list {
		if !slices.Contains(tables, t.Name) {
			return fmt.Errorf("unbekannte Tabelle %q", t.Name)
		}
		// Vorgaben, die beim Anlegen entstanden sind, ersetzt die Sicherung.
		if _, err := tx.Exec(ctx, `DELETE FROM `+t.Name); err != nil {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(dir, t.Name+".txt"))
		if err != nil {
			return err
		}
		if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != t.SHA256 {
			return fmt.Errorf("die Tabelle %s ist in der Sicherung beschädigt", t.Name)
		}
		tag, err := tx.Conn().PgConn().CopyFrom(ctx, bufio.NewReader(bytes.NewReader(raw)), `COPY `+t.Name+` (`+quoted(t.Columns)+`) FROM STDIN`)
		if err != nil {
			return fmt.Errorf("tabelle %s: %w", t.Name, err)
		}
		if tag.RowsAffected() != t.Rows {
			return fmt.Errorf("tabelle %s: %d statt %d Zeilen", t.Name, tag.RowsAffected(), t.Rows)
		}
		if t.Sequence > 0 {
			if _, err := tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence($1, 'id')::regclass, $2)`, t.Name, t.Sequence); err != nil {
				return err
			}
		}
	}
	return store.Migrate(ctx, tx, nil)
}

// rehearse spielt die Tabellen zur Probe in ein eigenes Schema zurück. Die
// Transaktion wird immer verworfen, es bleibt nichts zurück.
func rehearse(ctx context.Context, pool *pgxpool.Pool, dir string, list []table, migrations []string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, `CREATE SCHEMA sicherungsprobe; SET LOCAL search_path TO sicherungsprobe`); err != nil {
		return err
	}
	return load(ctx, tx, dir, list, migrations)
}

// replaceDatabase ersetzt den ganzen Inhalt der Datenbank oder gar nichts.
func replaceDatabase(ctx context.Context, pool *pgxpool.Pool, dir string, info Info) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = current_schema()`)
		if err != nil {
			return err
		}
		have, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, t := range have {
			if _, err := tx.Exec(ctx, `DROP TABLE `+pgx.Identifier{t}.Sanitize()+` CASCADE`); err != nil {
				return err
			}
		}
		return load(ctx, tx, dir, info.Tables, info.Migrations)
	})
}
