// Package storetest opens stores for the tests of other packages.
package storetest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tuanna-hsp/cot/internal/store"
	"github.com/tuanna-hsp/cot/internal/store/pgtest"
)

// Open returns an empty store that is closed when the test ends: SQLite, or
// Postgres if pgtest.Env is set.
func Open(t testing.TB) *store.Store {
	t.Helper()
	var st *store.Store
	var err error
	if url := pgtest.URL(t); url != "" {
		st, err = store.OpenPostgres(context.Background(), url)
	} else {
		st, err = store.Open(filepath.Join(t.TempDir(), "cot.db"))
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}
