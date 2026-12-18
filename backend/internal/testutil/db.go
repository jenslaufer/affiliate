// Package testutil holds helpers shared by tests.
package testutil

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/store"
)

// NewDB opens a migrated SQLite database in a temp dir and closes it with the test.
func NewDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
