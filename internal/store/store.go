package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// DB is the part of database/sql that the store uses. The app passes the
// framework's connection for the context, which joins the context's
// transaction; queries use PostgreSQL's $1 placeholders.
type DB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Store is the Postgres implementation of the repositories under internal/.
type Store struct {
	db  func(ctx context.Context) DB
	now func(ctx context.Context) time.Time
	// Raw, when set, gives queries that read many rows a pgx connection.
	Raw Raw
}

// New returns a store that runs each query on db(ctx) and stamps rows with
// now(ctx).
func New(db func(ctx context.Context) DB, now func(ctx context.Context) time.Time) *Store {
	return &Store{db: db, now: now}
}

func (s *Store) exec(ctx context.Context, query string, args ...any) (int64, error) {
	result, err := s.db(ctx).ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}

	return result.RowsAffected()
}

func nullString(s sql.NullString) string {
	return s.String
}

func nullTime(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	utc := t.Time.UTC()

	return &utc
}

func nullInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}

	return &n.Int64
}

// text binds "" as NULL.
func text(s string) any {
	if s == "" {
		return nil
	}

	return s
}

func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
