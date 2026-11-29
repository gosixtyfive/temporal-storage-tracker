package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver (pure Go)
)

// schemaVersion is the schema this binary creates and understands, recorded
// in PRAGMA user_version.
const schemaVersion = 1

//go:embed schema.sql
var schemaSQL string

// timeLayout stores timestamps as fixed-width UTC text with nanoseconds:
// sortable as strings, exact, and readable in the sqlite3 shell.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

// connOptions apply to every pooled connection, so separate processes (the
// API and the worker) can share one database file:
//   - busy_timeout waits up to 5s for another writer instead of failing
//   - WAL lets readers proceed while a write is in progress
//   - synchronous=NORMAL is safe with WAL and avoids an fsync per commit
//   - _txlock=immediate takes the write lock when a transaction begins, so two
//     transactions never deadlock upgrading from read to write ("database is
//     locked")
const connOptions = "_pragma=busy_timeout(5000)" +
	"&_pragma=journal_mode(WAL)" +
	"&_pragma=foreign_keys(1)" +
	"&_pragma=synchronous(NORMAL)" +
	"&_txlock=immediate"

// SQLite is a Store backed by a SQLite database file. It is safe for
// concurrent use, including by several processes sharing the file on one
// machine.
type SQLite struct {
	db *sql.DB
}

var _ Store = (*SQLite)(nil)

// OpenSQLite opens (creating if needed) the database at path and ensures its
// schema. The directory must exist. It refuses a database created by a newer
// version of this program.
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	if path == "" {
		return nil, errors.New("store: SQLite path is required")
	}
	if strings.Contains(path, "?") {
		return nil, fmt.Errorf("store: SQLite path must not contain '?': %q", path)
	}
	db, err := sql.Open("sqlite", path+"?"+connOptions)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	s := &SQLite{db: db}
	if err := retryBusy(ctx, func() error { return s.migrate(ctx) }); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: %s: %w", path, err)
	}
	return s, nil
}

// openRetryFor bounds how long OpenSQLite retries while the file is busy.
const openRetryFor = 5 * time.Second

// retryBusy runs f until it does not fail with SQLITE_BUSY, for up to
// openRetryFor. Opening a brand-new database from two processes at once (the
// API and the worker after make reset) collides: switching a new file to WAL
// takes an exclusive lock and does not honor busy_timeout. Once the file is in
// WAL mode, the busy timeout handles normal contention.
func retryBusy(ctx context.Context, f func() error) error {
	deadline := time.Now().Add(openRetryFor)
	wait := 10 * time.Millisecond
	for {
		err := f()
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
		wait = min(2*wait, 200*time.Millisecond)
	}
}

// isBusy reports whether err is SQLite's SQLITE_BUSY (code 5, including its
// extended codes).
func isBusy(err error) bool {
	var coded interface{ Code() int }
	return errors.As(err, &coded) && coded.Code()&0xff == 5
}

// Close closes the database.
func (s *SQLite) Close() error {
	return s.db.Close()
}

func (s *SQLite) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	switch {
	case version == schemaVersion:
		return nil
	case version > schemaVersion:
		return fmt.Errorf("database schema version %d is newer than this program supports (%d)", version, schemaVersion)
	case version != 0:
		return fmt.Errorf("no migration from schema version %d", version)
	}
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fmt.Errorf("set schema version: %w", err)
	}
	return tx.Commit()
}

func (s *SQLite) CreateItem(ctx context.Context, item Item) error {
	if item.ID == "" {
		return errors.New("store: item ID is required")
	}
	if item.Status == "" {
		item.Status = StatusStored
	}
	if !item.Status.Valid() {
		return fmt.Errorf("store: invalid status %q", item.Status)
	}
	// Notifications passed in are ignored: they
	// are added one at a time with AddNotification.
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO items (id, member_name, item_name, description, storage_duration_ns,
		                   stored_at, reminder_at, expires_at, status, ended_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING`, // idempotent: a retried create keeps the original
		item.ID, item.MemberName, item.ItemName, item.Description, int64(item.StorageDuration),
		formatTime(item.StoredAt), formatTime(item.ReminderAt), formatTime(item.ExpiresAt),
		string(item.Status), formatTimePtr(item.EndedAt))
	if err != nil {
		return fmt.Errorf("store: create item %s: %w", item.ID, err)
	}
	return nil
}

func (s *SQLite) SetStatus(ctx context.Context, id string, status Status, at time.Time) error {
	if !status.Valid() {
		return fmt.Errorf("store: invalid status %q", status)
	}
	var endedAt any
	if status.Terminal() {
		endedAt = formatTime(at)
	}
	// The terminal guard lives in the WHERE clause: a late write never
	// overwrites an end state.
	res, err := s.db.ExecContext(ctx, `
		UPDATE items SET status = ?, ended_at = COALESCE(?, ended_at)
		WHERE id = ? AND status NOT IN ('Collected', 'RemovedByAdmin')`,
		string(status), endedAt, id)
	if err != nil {
		return fmt.Errorf("store: set status of %s: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	// Nothing changed: either the item has already ended (a no-op) or it does
	// not exist.
	return s.mustExist(ctx, s.db, id)
}

func (s *SQLite) AddNotification(ctx context.Context, id string, n Notification) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.mustExist(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO notifications (item_id, kind, message, sent_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (item_id, kind) DO NOTHING`, // idempotent: one notification per kind
		id, string(n.Kind), n.Message, formatTime(n.SentAt)); err != nil {
		return fmt.Errorf("store: add notification to %s: %w", id, err)
	}
	return tx.Commit()
}

func (s *SQLite) GetItem(ctx context.Context, id string) (Item, error) {
	items, err := s.queryItems(ctx, "WHERE id = ?", id)
	if err != nil {
		return Item{}, err
	}
	if len(items) == 0 {
		return Item{}, ErrNotFound
	}
	return items[0], nil
}

func (s *SQLite) ListItems(ctx context.Context, f ListFilter) ([]Item, error) {
	if f.Status != "" {
		return s.queryItems(ctx, "WHERE status = ? ORDER BY stored_at DESC, id", string(f.Status))
	}
	return s.queryItems(ctx, "ORDER BY stored_at DESC, id")
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *SQLite) mustExist(ctx context.Context, q queryer, id string) error {
	var one int
	err := q.QueryRowContext(ctx, "SELECT 1 FROM items WHERE id = ?", id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// queryItems reads the items matching clause and their notifications, in two
// queries (not one per item), inside one read transaction so both see the
// same snapshot.
func (s *SQLite) queryItems(ctx context.Context, clause string, args ...any) ([]Item, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT id, member_name, item_name, description, storage_duration_ns,
		       stored_at, reminder_at, expires_at, status, ended_at
		FROM items `+clause, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query items: %w", err)
	}
	items := []Item{}
	index := map[string]int{}
	for rows.Next() {
		var (
			it                              Item
			duration                        int64
			storedAt, reminderAt, expiresAt string
			status                          string
			endedAt                         sql.NullString
		)
		if err := rows.Scan(&it.ID, &it.MemberName, &it.ItemName, &it.Description, &duration,
			&storedAt, &reminderAt, &expiresAt, &status, &endedAt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("store: scan item: %w", err)
		}
		it.StorageDuration = time.Duration(duration)
		it.Status = Status(status)
		if err := parseTimes(
			[]string{storedAt, reminderAt, expiresAt},
			[]*time.Time{&it.StoredAt, &it.ReminderAt, &it.ExpiresAt}); err != nil {
			rows.Close()
			return nil, fmt.Errorf("store: item %s: %w", it.ID, err)
		}
		if endedAt.Valid {
			t, err := time.Parse(timeLayout, endedAt.String)
			if err != nil {
				rows.Close()
				return nil, fmt.Errorf("store: item %s ended_at: %w", it.ID, err)
			}
			it.EndedAt = &t
		}
		index[it.ID] = len(items)
		items = append(items, it)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return items, nil
	}

	// Notifications for these items, oldest first (rowid breaks ties in the
	// order they were added).
	ids := make([]any, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	nrows, err := tx.QueryContext(ctx, `
		SELECT item_id, kind, message, sent_at FROM notifications
		WHERE item_id IN (`+placeholders(len(ids))+`)
		ORDER BY sent_at, rowid`, ids...)
	if err != nil {
		return nil, fmt.Errorf("store: query notifications: %w", err)
	}
	defer nrows.Close()
	for nrows.Next() {
		var itemID, kind, message, sentAt string
		if err := nrows.Scan(&itemID, &kind, &message, &sentAt); err != nil {
			return nil, fmt.Errorf("store: scan notification: %w", err)
		}
		t, err := time.Parse(timeLayout, sentAt)
		if err != nil {
			return nil, fmt.Errorf("store: notification sent_at: %w", err)
		}
		it := &items[index[itemID]]
		it.Notifications = append(it.Notifications, Notification{
			Kind: NotificationKind(kind), Message: message, SentAt: t,
		})
	}
	return items, nrows.Err()
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

func formatTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

func parseTimes(values []string, dst []*time.Time) error {
	for i, v := range values {
		t, err := time.Parse(timeLayout, v)
		if err != nil {
			return err
		}
		*dst[i] = t
	}
	return nil
}
