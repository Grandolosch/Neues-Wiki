// Package storetest stellt Tests eine eigene, leere Datenbank bereit.
package storetest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Grandolosch/Neues-Wiki/internal/store"
)

var counter atomic.Int64

// Open legt in der Testdatenbank ein eigenes Schema an und räumt es danach
// weg. Ohne WIKI_TESTDATENBANK wird der Test übersprungen.
func Open(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("WIKI_TESTDATENBANK")
	if dsn == "" {
		t.Skip("WIKI_TESTDATENBANK ist nicht gesetzt")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("test_%d_%d", os.Getpid(), counter.Add(1))
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close(ctx)
	})
	return db
}
