package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// openSQLite opens a store on a fresh database file that is removed after the
// test.
func openSQLite(t *testing.T, path string) *SQLite {
	t.Helper()
	s, err := OpenSQLite(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

func tempDBPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "store.db")
}

func TestSQLiteStore(t *testing.T) {
	testStoreContract(t, func(t *testing.T) Store { return openSQLite(t, tempDBPath(t)) })
}

func TestSQLitePersistsAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := tempDBPath(t)

	s, err := OpenSQLite(ctx, path)
	require.NoError(t, err)
	require.NoError(t, s.CreateItem(ctx, newItem("item-1", t0)))
	require.NoError(t, s.AddNotification(ctx, "item-1", Notification{Kind: KindExpiringSoon, Message: "soon", SentAt: t0.Add(time.Hour)}))
	require.NoError(t, s.SetStatus(ctx, "item-1", StatusCollected, t0.Add(2*time.Hour)))
	want := mustGet(t, s, "item-1")
	require.NoError(t, s.Close())

	reopened := openSQLite(t, path)
	assert.Equal(t, want, mustGet(t, reopened, "item-1"))
}

func TestSQLiteTimestampsRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openSQLite(t, tempDBPath(t))

	// Nanosecond precision and a non-UTC zone: stored as UTC, read back equal
	// as an instant.
	zone := time.FixedZone("UTC-6", -6*60*60)
	storedAt := time.Date(2026, 11, 28, 3, 4, 5, 123456789, zone)
	it := newItem("item-1", storedAt)
	require.NoError(t, s.CreateItem(ctx, it))
	sentAt := storedAt.Add(time.Nanosecond)
	require.NoError(t, s.AddNotification(ctx, "item-1", Notification{Kind: KindExpired, SentAt: sentAt}))
	endedAt := storedAt.Add(time.Minute + 7*time.Nanosecond)
	require.NoError(t, s.SetStatus(ctx, "item-1", StatusRemovedByAdmin, endedAt))

	got := mustGet(t, s, "item-1")
	assert.True(t, got.StoredAt.Equal(storedAt), "stored_at %s", got.StoredAt)
	assert.Equal(t, time.UTC, got.StoredAt.Location())
	assert.True(t, got.ReminderAt.Equal(it.ReminderAt))
	assert.True(t, got.ExpiresAt.Equal(it.ExpiresAt))
	assert.True(t, got.Notifications[0].SentAt.Equal(sentAt))
	require.NotNil(t, got.EndedAt)
	assert.True(t, got.EndedAt.Equal(endedAt))
	assert.Equal(t, 7*24*time.Hour, got.StorageDuration)

	// The file holds readable, fixed-width UTC text.
	raw := rawDB(t, s)
	var text string
	require.NoError(t, raw.QueryRow("SELECT stored_at FROM items").Scan(&text))
	assert.Equal(t, "2026-11-28T09:04:05.123456789Z", text)
}

// Two handles on one file stand in for the API and worker processes: the
// "worker" writes lifecycle changes while the "API" creates items and reads.
func TestSQLiteTwoHandlesOneFile(t *testing.T) {
	ctx := context.Background()
	path := tempDBPath(t)
	api := openSQLite(t, path)
	worker := openSQLite(t, path)
	const items = 40

	var wg sync.WaitGroup
	for i := range items {
		id := fmt.Sprintf("item-%02d", i)
		wg.Go(func() {
			require.NoError(t, api.CreateItem(ctx, newItem(id, t0.Add(time.Duration(i)*time.Second))))
			assert.NoError(t, worker.AddNotification(ctx, id, Notification{Kind: KindExpiringSoon, SentAt: t0}))
			assert.NoError(t, worker.SetStatus(ctx, id, StatusExpiringSoon, t0))
			var inner sync.WaitGroup
			inner.Go(func() { assert.NoError(t, worker.SetStatus(ctx, id, StatusCollected, t0)) })
			inner.Go(func() { assert.NoError(t, worker.SetStatus(ctx, id, StatusExpired, t0)) })
			inner.Wait()
		})
		wg.Go(func() {
			// The dashboard polling while all this happens.
			for range 5 {
				_, err := api.ListItems(ctx, ListFilter{})
				assert.NoError(t, err)
			}
		})
	}
	wg.Wait()

	for _, s := range []*SQLite{api, worker} {
		all, err := s.ListItems(ctx, ListFilter{})
		require.NoError(t, err)
		require.Len(t, all, items)
		for _, it := range all {
			assert.Equal(t, StatusCollected, it.Status, it.ID)
			assert.Len(t, it.Notifications, 1)
		}
	}
}

func TestSQLiteRefusesNewerSchema(t *testing.T) {
	path := tempDBPath(t)
	s := openSQLite(t, path)
	_, err := rawDB(t, s).Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion+1))
	require.NoError(t, err)
	require.NoError(t, s.Close())

	_, err = OpenSQLite(context.Background(), path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "newer than this program supports")
}

func TestSQLiteOpenValidation(t *testing.T) {
	ctx := context.Background()
	_, err := OpenSQLite(ctx, "")
	assert.Error(t, err)
	_, err = OpenSQLite(ctx, filepath.Join(t.TempDir(), "odd?name.db"))
	assert.Error(t, err)
	_, err = OpenSQLite(ctx, filepath.Join(t.TempDir(), "missing-dir", "store.db"))
	assert.Error(t, err, "the directory must exist")
}

func TestSQLiteUsesWAL(t *testing.T) {
	s := openSQLite(t, tempDBPath(t))
	var mode string
	require.NoError(t, rawDB(t, s).QueryRow("PRAGMA journal_mode").Scan(&mode))
	assert.Equal(t, "wal", mode)
}

func rawDB(t *testing.T, s *SQLite) *sql.DB {
	t.Helper()
	return s.db
}

// Several processes (here: handles) opening a brand-new database file at the
// same moment, as the API and worker do after make reset, must all succeed.
// Switching a new file to WAL needs an exclusive lock that ignores
// busy_timeout, so without retries one of them fails with SQLITE_BUSY.
func TestSQLiteConcurrentFirstOpen(t *testing.T) {
	for round := range 20 {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("fresh-%d.db", round))
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for range 8 {
			wg.Go(func() {
				s, err := OpenSQLite(context.Background(), path)
				if err != nil {
					errs <- err
					return
				}
				// Use it, so a handle that opened but cannot work also fails.
				errs <- s.CreateItem(context.Background(), newItem("item-1", t0))
				s.Close()
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err, "round %d", round)
		}
	}
}
