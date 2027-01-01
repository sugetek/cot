// Package pgtest gives tests a Postgres database, when there is one.
package pgtest

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/tuanna-hsp/cot/internal/ident"
)

// Env names the variable with the URL (postgres://...) of a database that
// tests may write to. Without it, they use SQLite.
const Env = "COT_TEST_DATABASE_URL"

// URL returns the URL of an empty schema for this test, which is dropped at
// its end, or "" if tests use SQLite.
func URL(t testing.TB) string {
	t.Helper()
	base := os.Getenv(Env)
	if base == "" {
		return ""
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("%s is not a URL", Env)
	}
	schema := "test_" + ident.Random(16)
	exec := func(q string) {
		ctx := context.Background()
		c, err := pgx.Connect(ctx, base)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close(ctx)
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE SCHEMA ` + schema)
	t.Cleanup(func() { exec(`DROP SCHEMA ` + schema + ` CASCADE`) })
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}
