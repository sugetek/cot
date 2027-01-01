package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
)

// Queries are written once, for SQLite. On Postgres, db and tx translate
// their placeholders and clean their text; the few queries that differ in more
// than that ask pg.

type db struct {
	*sql.DB
	pg bool
}

type tx struct {
	*sql.Tx
	pg bool
}

func (d *db) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	q, args = translate(d.pg, q, args)
	return d.DB.ExecContext(ctx, q, args...)
}

func (d *db) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	q, args = translate(d.pg, q, args)
	return d.DB.QueryContext(ctx, q, args...)
}

func (d *db) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	q, args = translate(d.pg, q, args)
	return d.DB.QueryRowContext(ctx, q, args...)
}

func (t *tx) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	q, args = translate(t.pg, q, args)
	return t.Tx.ExecContext(ctx, q, args...)
}

func (t *tx) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	q, args = translate(t.pg, q, args)
	return t.Tx.QueryContext(ctx, q, args...)
}

func (t *tx) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	q, args = translate(t.pg, q, args)
	return t.Tx.QueryRowContext(ctx, q, args...)
}

// lock makes other transactions that lock the same row wait for this one.
// SQLite needs no such lock, because it runs one writing transaction at a
// time. table is never user input.
func (t *tx) lock(ctx context.Context, table, id string) error {
	if !t.pg {
		return nil
	}
	var x int
	// Not FOR UPDATE, which would also stop inserts that refer to the row.
	err := t.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE id=? FOR NO KEY UPDATE`, id).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the statements that follow say so
	}
	return err
}

func translate(pg bool, q string, args []any) (string, []any) {
	if !pg || len(args) == 0 {
		return q, args
	}
	clean := make([]any, len(args))
	for i, a := range args {
		if s, ok := a.(string); ok {
			a = cleanText(s)
		}
		clean[i] = a
	}
	return rebind(q), clean
}

// cleanText drops what Postgres refuses in text and SQLite keeps: NUL, and
// bytes that are not UTF-8, such as those of a command's output.
func cleanText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
}

// rebind turns the placeholders ? and ?1 into $1, outside of quoted text.
func rebind(q string) string {
	var b strings.Builder
	n, quoted := 0, false
	for i := 0; i < len(q); i++ {
		c := q[i]
		if c == '\'' {
			quoted = !quoted
		}
		if c != '?' || quoted {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('$')
		if i+1 < len(q) && q[i+1] >= '0' && q[i+1] <= '9' {
			continue // numbered already
		}
		n++
		b.WriteString(strconv.Itoa(n))
	}
	return b.String()
}
