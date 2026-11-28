package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// DefaultPath is where the database lives when STORE_PATH is not set,
// relative to the working directory. The Makefile sets STORE_PATH to
// data/storage-tracker.db under the repository root.
const DefaultPath = "data/storage-tracker.db"

// PathFromEnv returns STORE_PATH, or DefaultPath if it is not set.
func PathFromEnv() string {
	if p := os.Getenv("STORE_PATH"); p != "" {
		return p
	}
	return DefaultPath
}

// Open opens the SQLite store at path, creating its directory if needed.
func Open(ctx context.Context, path string) (*SQLite, error) {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("store: create directory for %s: %w", path, err)
		}
	}
	return OpenSQLite(ctx, path)
}
