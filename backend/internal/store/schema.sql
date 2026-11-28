-- Schema version 1 (PRAGMA user_version). Timestamps are fixed-width UTC text
-- with nanoseconds ("2006-01-02T15:04:05.000000000Z"), so they sort as text
-- and read easily in the sqlite3 shell. Durations are integer nanoseconds.

CREATE TABLE items (
    id                  TEXT PRIMARY KEY,
    member_name         TEXT NOT NULL,
    item_name           TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    storage_duration_ns INTEGER NOT NULL,
    stored_at           TEXT NOT NULL,
    reminder_at         TEXT NOT NULL,
    expires_at          TEXT NOT NULL,
    status              TEXT NOT NULL
        CHECK (status IN ('Stored', 'ExpiringSoon', 'Expired', 'Collected', 'RemovedByAdmin')),
    ended_at            TEXT -- set once the status is terminal
);

CREATE INDEX items_by_stored_at ON items (stored_at DESC, id);
CREATE INDEX items_by_status ON items (status, stored_at DESC);

-- One notification per item and kind: the primary key makes delivery
-- idempotent when an activity is retried.
CREATE TABLE notifications (
    item_id TEXT NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    kind    TEXT NOT NULL CHECK (kind IN ('ExpiringSoon', 'Expired', 'RemovedByAdmin')),
    message TEXT NOT NULL,
    sent_at TEXT NOT NULL,
    PRIMARY KEY (item_id, kind)
);
