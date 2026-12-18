// Package store opens the SQLite database and applies migrations.
//
// Conventions for every table:
//   - IDs are UUID v7 text (NewID).
//   - Times are RFC 3339 UTC text, e.g. 2026-11-23T10:00:00Z. Text of that
//     shape sorts chronologically, so range queries compare strings.
//   - Money is INTEGER minor units next to a lowercase currency text column.
//   - Rates are INTEGER basis points (3000 = 30 %).
//   - Booleans are INTEGER 0/1. JSON blobs are TEXT.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Q is satisfied by *sql.DB and *sql.Tx.
type Q interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// NewID returns a new UUID v7 string.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }

// Open opens (creating if needed) the database at path and applies migrations.
// Transactions start with BEGIN IMMEDIATE so writers queue on busy_timeout
// instead of failing on lock upgrade.
func Open(path string) (*sql.DB, error) {
	// The path goes into a file: URL unescaped; '#' or '?' would cut it short and open another file.
	if strings.ContainsAny(path, "#?") {
		return nil, fmt.Errorf("database path %q must not contain '#' or '?'", path)
	}
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: path, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	files, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, f := range files {
		var done int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, f).Scan(&done); err != nil {
			return err
		}
		if done > 0 {
			continue
		}
		body, err := migrationsFS.ReadFile(f)
		if err != nil {
			return err
		}
		if err := applyMigration(ctx, db, f, string(body)); err != nil {
			return fmt.Errorf("migration %s: %w", f, err)
		}
	}
	return nil
}

// fkOffMarker flags a migration that must run with foreign keys disabled, e.g. one that
// rebuilds a referenced table (SQLite's 12-step ALTER). The pragma is per-connection and
// a no-op inside a transaction, so such a migration runs on a dedicated connection with
// the pragma toggled around a single transaction that also records the version.
const fkOffMarker = "-- migrate:fkoff"

func applyMigration(ctx context.Context, db *sql.DB, version, body string) error {
	if strings.HasPrefix(strings.TrimSpace(body), fkOffMarker) {
		return applyMigrationFKOff(ctx, db, version, body)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, body); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
		version, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

func applyMigrationFKOff(ctx context.Context, db *sql.DB, version, body string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	// Re-enable on the same connection before it returns to the pool, whatever happens.
	defer conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`)
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, body); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
		version, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// InTx runs fn in a transaction and commits when fn returns nil.
func InTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
