package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathFromEnv(t *testing.T) {
	t.Setenv("STORE_PATH", "")
	assert.Equal(t, DefaultPath, PathFromEnv())
	t.Setenv("STORE_PATH", "/tmp/x.db")
	assert.Equal(t, "/tmp/x.db", PathFromEnv())
}

func TestOpenCreatesDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "dir", "store.db")
	s, err := Open(context.Background(), path)
	require.NoError(t, err)
	require.NoError(t, s.Close())
	assert.FileExists(t, path)
}
