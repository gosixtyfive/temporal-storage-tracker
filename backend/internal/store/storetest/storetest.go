// Package storetest provides SQLite stores for tests in other packages.
package storetest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/store"
)

// New opens a store on a fresh database file in the test's temporary
// directory. It is closed and removed when the test ends.
func New(t testing.TB) *store.SQLite {
	t.Helper()
	s, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
