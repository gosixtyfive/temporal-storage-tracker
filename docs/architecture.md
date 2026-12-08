# Architecture

How temporal-storage-tracker is built and how its parts connect. For what the
application does, see [`../brain/overview.md`](../brain/overview.md).

## Stack

| Layer | Technology |
|-------|------------|
| Workflow engine | Temporal, run locally with `temporal server start-dev` |
| Backend | Go: Temporal Go SDK and the standard `net/http` server |
| Frontend | Nuxt (Vue 3) |
| Persistence | SQLite item store behind a Go interface (`STORE_PATH`) |

## Components

```
┌──────────────┐  HTTP/JSON  ┌───────────────┐  start / Update   ┌─────────────────┐
│ Nuxt frontend│ ──────────▶ │  Go API       │ ────────────────▶ │ Temporal server │
│ (Add item,   │   /api/*    │  (cmd/api)    │                   │ (dev server)    │
│  Dashboard)  │ ◀────────── │               │                   │                 │
└──────────────┘             └──────┬────────┘                   └────────┬────────┘
                                    │ reads                               │ task queue
                                    ▼                                     │ storage-tracker
                             ┌───────────────┐   writes (activities) ┌────▼────────────┐
                             │ SQLite store  │ ◀──────────────────── │  Go worker      │
                             │ data/*.db     │                       │  (cmd/worker)   │
                             └───────────────┘                       └─────────────────┘
```

- **Nuxt frontend.** Two pages: Add item and the Dashboard. It talks only to
  the Go API. During development, Nuxt proxies `/api/*` to the Go API, so the
  browser needs no CORS setup.
- **Go API** (`cmd/api`). Reads items from the store. Every change goes
  through Temporal: it starts workflows and sends Updates.
- **Go worker** (`cmd/worker`). Hosts `StorageItemWorkflow` and its
  activities on the `storage-tracker` task queue; the activities write the
  store.
- **Store** (`internal/store`). The application's record of items and
  notifications: one SQLite file that both processes open.
- **Temporal server.** The local dev server. It runs the process: timers,
  retries, and durable workflow state.

## Data model

**The store is the system of record for reads; the workflow is the only
writer.** Each stored item has one row in the store and one
`StorageItemWorkflow` execution. The workflow ID is the item ID
(`item-<uuid>`).

- The workflow writes to the store only through **activities**: its first
  step creates the item, later steps change its status and deliver
  notifications. Because the workflow is the single writer, the store never
  disagrees with the workflow's decisions.
- The API **reads** the store for the item view and the dashboard, and
  **changes** items only through Temporal (start a workflow, send an Update).
- Activities may be retried, so every store write is idempotent (see
  [Store](#store)).

| Need | Mechanism |
|------|-----------|
| Item details, state, notifications | Store read |
| Dashboard list and filter by state | Store read |
| Store an item | Start `StorageItemWorkflow`; its first activity creates the row |
| Member collects / admin removes | Workflow **Update** `collect` / `remove` |
| Reminder timing | Durable workflow **timers** |
| Status changes and notifications | **Activities** writing to the store |

Workflow internals are described in
[`storage-workflow.md`](storage-workflow.md).

## Store

A small Go interface in `internal/store`, implemented with SQLite. The
workflow and the API depend only on the interface.

```go
type Store interface {
    CreateItem(ctx context.Context, item Item) error
    SetStatus(ctx context.Context, id string, status Status, at time.Time) error
    AddNotification(ctx context.Context, id string, n Notification) error
    GetItem(ctx context.Context, id string) (Item, error) // ErrNotFound
    ListItems(ctx context.Context, f ListFilter) ([]Item, error)
}
```

- `Item` holds the input fields, `StoredAt`, `ReminderAt`, `ExpiresAt`,
  `Status`, `EndedAt` and its `Notifications` (kind, message, sent at).
- The domain types `Status` and `NotificationKind` live in `internal/store`.
  The workflow package imports the store (its activities write to it), so the
  store must not import the workflow package.
- **Idempotent writes.** `CreateItem` with an existing ID is a no-op.
  `AddNotification` is a no-op if the item already has a notification of
  that kind.
- **Terminal guard.** `SetStatus` never changes an item that is already
  `Collected` or `RemovedByAdmin`, so a late write cannot overwrite a
  terminal status. Setting a terminal status also sets `EndedAt`.
- **Timestamps come from the caller** (the workflow clock), not the store.
- `ListItems` returns items newest first, optionally filtered by status.
- **SQLite** (`store.Open`, pure-Go `modernc.org/sqlite`, no C compiler).
  The API and worker open `STORE_PATH` (default `data/storage-tracker.db`;
  the Makefile puts it under the repo root, in the gitignored `data/`) and
  create the directory if needed. Schema in `internal/store/schema.sql`
  (version tracked with `PRAGMA user_version`; a newer database is
  refused). Timestamps are fixed-width UTC text with nanoseconds, readable
  in the `sqlite3` shell. The guards are in SQL: `ON CONFLICT DO NOTHING`
  for creates and notifications (primary key item + kind), and
  `WHERE status NOT IN (terminal)` for status changes.
- **Sharing the file.** Every connection uses WAL mode (readers never wait
  for a writer), a 5-second busy timeout, foreign keys and `BEGIN IMMEDIATE`
  write transactions (no "database is locked" from two transactions both
  upgrading to write). Opening a *new* file from two processes at once (the
  API and worker right after `make reset`) collides on the one-time switch
  to WAL, which ignores the busy timeout, so `OpenSQLite` retries for up to
  5 seconds while the file is busy.
- **Many browsers.** Browsers never touch the file; they reach it through
  the API. Any number of dashboards polling every 2 seconds are concurrent
  reads, which WAL serves without blocking; the writes (new items, status
  changes, notifications) are small and take turns. This holds for
  processes on one machine; SQLite over a network share is not supported.
- The store's behavior is pinned down by a shared test suite
  (`internal/store/store_contract_test.go`); other packages' tests get a
  fresh store on a temporary file from `internal/store/storetest`.

The store survives restarts of the API and the worker, so running workflows
pick up where they left off. If an activity finds no item (for example, the
database file was deleted while workflows were still running), it fails with
a non-retryable `ItemNotFound` error and the workflow fails.

## When a part stops

What the failure demo shows, and why. All verified on a dev server.

| Stopped | Dashboard | Workflows | When it restarts |
|---------|-----------|-----------|------------------|
| **Worker** | Keeps working; badge shows offline (within 1s on Ctrl-C, ~6s if killed); items stop changing | Timers still fire in Temporal, but nothing acts on them | Overdue reminders and expiry notices go out at once; status catches up within a second |
| **API** | "Cannot reach the server; retrying" banner over the last known state | Unaffected: the worker keeps writing the store | The next poll shows the current state |
| **Temporal server** (with `make temporal`'s state file) | Reads still work; badge unknown; Collect/Remove time out (`504`) | Paused | Workflows resume from their history; the badge is back online within a few seconds, once the worker's next heartbeat arrives |
| **Frontend** | Gone | Unaffected | Reloads the current state |

- **Collect/Remove with no worker** are accepted, not lost: Temporal holds
  the Update and the workflow applies it when a worker returns. The API
  answers `202` and the card shows it is waiting (see
  [HTTP API](#http-api)).
- **Late timestamps.** Notifications and status changes are stamped when the
  worker actually handles them, so after an outage they show the time the
  worker came back, and a late reminder is worded from the time actually
  left (see [`storage-workflow.md`](storage-workflow.md)).

## HTTP API

| Method | Path | Does | Used by |
|--------|------|------|---------|
| `POST` | `/api/items` | Start `StorageItemWorkflow`; returns `201` with the new ID | Add item |
| `GET` | `/api/items` | List items from the store; optional `?status=` | Dashboard |
| `GET` | `/api/items/{id}` | Read the item from the store | (not used by the UI) |
| `POST` | `/api/items/{id}/collect` | Update `collect`, then return the item | Dashboard |
| `POST` | `/api/items/{id}/remove` | Update `remove`, then return the item | Dashboard |
| `GET` | `/api/config` | Current timing | Dashboard header |
| `GET` | `/api/worker` | Whether a worker is serving the task queue: `{"status": "online" \| "offline" \| "unknown", "detail"?}` | Dashboard header |

- **New items appear shortly after creation.** `POST /api/items` returns as
  soon as the workflow has started, before its first activity has written
  the row. Until then the item is missing from the store (`GET
  /api/items/{id}` returns `404`). The dashboard simply shows it on its next
  poll, so the UI has no "pending" state.
- Updates return the item as read from the store after the Update completes,
  or an error, so the UI can react without waiting for the next poll. The
  handler checks the store first: unknown items get `404` and ended items
  `409` without calling Temporal.

**JSON.** camelCase keys, RFC 3339 timestamps in UTC, durations in seconds.
`endedAt` is `null` until the item ends; `notifications` is always a list.
Lists are wrapped as `{"items": [...]}`; errors are `{"error": "message"}`.

**Errors.**

| Status | When |
|--------|------|
| `400` | Invalid JSON, missing or too-long fields, unknown `?status=` |
| `404` | ID not of the form `item-<uuid>`, or no such item in the store (yet) |
| `409` | Item already ended: found in the store, rejected by the workflow's validator (`ItemEnded`), or the workflow had already completed (`NotFound` from Temporal) |
| `503` | Temporal reports itself unavailable |
| `504` | A Temporal call did not finish within 10 seconds |

Every Temporal call has a 10-second timeout, because an Update blocks until
a worker runs it. If the Temporal server is down, the SDK keeps retrying the
connection until that timeout, so in practice an outage shows up as `504`
rather than `503`.

**Updates with no worker running (`202`).** Collect and Remove need a worker
to run the Update. With none running, the request times out, but Temporal
keeps the Update and the workflow applies it as soon as a worker starts
again (verified: a Collect sent with the worker down was applied on its
restart). So when an Update times out and the worker check says the worker
is offline, the API answers `202 Accepted` with
`{"queued": true, "detail": "..."}` instead of `504`. Caveat: Temporal holds
such an Update in the server's memory until a worker accepts it, so a
restart of the Temporal server itself in the meantime loses it.

**Worker status.** `GET /api/worker` uses Temporal's worker heartbeats (an
experimental feature): workers report themselves every 2 seconds
(`temporalclient.WorkerHeartbeatInterval`), and the API lists the workers on
the `storage-tracker` task queue (`ListWorkers`, then `DescribeWorker` for
the heartbeat time). A worker counts as online while its status is
`RUNNING` and its last heartbeat is under 6 seconds old (three intervals).
Measured: a cleanly stopped worker reports `SHUTTING_DOWN` at once, so it
shows offline within a second; a killed one stays `RUNNING` but stops
heartbeating, so it shows offline after about 6 seconds. The heartbeat
timestamp comes from the worker's clock, which is fine when everything runs
on one machine. If the server does not offer the feature, or Temporal cannot
be reached, the status is `unknown`. Task-queue poller listings were
rejected: they still list a stopped worker a minute later.

The handlers (`internal/api`) depend on a small `Workflows` interface rather
than the Temporal client, so tests use a SQLite store on a temporary file
with a fake in place of Temporal.

## Frontend

| Route | View |
|-------|------|
| `/` | Redirects to `/dashboard` |
| `/add` | Add item form |
| `/dashboard` | All items with state, time left, notifications, and Collect / Remove actions; the current storage timing in its header |

- **No roles.** A single switch in the header moves between Add item and
  Dashboard. Anyone can do anything (see `brain/overview.md`).
- **Demo layout.** Meant to be used in two windows side by side: one adding
  items, one watching the dashboard.
- **Add item.** Asks for the member name in plain text (there are no
  accounts), the item name, and an optional description. After a successful
  add it stays on the form, clears it except for the member name, and shows a
  toast, so several items can be entered in a row.
- **Dashboard.** A responsive grid of item cards rather than a table, so it
  still works in a half-width window next to Add item. Each card shows the
  item, a status badge, time left (a countdown with a progress bar; "expired
  N ago" after expiry; the end time once ended), its notifications, a link to
  the item's workflow in the Temporal Web UI, and Collect / Remove while the
  item is active. Ended cards are dimmed. Above the cards, one tile per
  status shows its count and filters the list (in the browser; the API's
  `?status=` is not needed). Actions take one click, with no confirmation;
  a `409` shows the server's message and refreshes.
- **Live updates.** The dashboard polls `GET /api/items` every 2 seconds
  (no overlapping requests, paused while the tab is hidden, refreshed when
  it becomes visible). A shared 1-second clock drives the countdowns, using
  the browser's clock against the API's timestamps. When a poll brings a new
  notification, the dashboard shows a toast and briefly highlights that card.
  If the server cannot be reached, it keeps the last data and shows a
  "retrying" banner.
- **Worker badge.** The dashboard header shows "Worker online / offline /
  unknown" from `GET /api/worker`, polled like the items. While a Collect or
  Remove is queued (`202`), the card says it is waiting for a worker and its
  buttons are disabled until the item ends.
- **Client-side only.** Nuxt runs with `ssr: false`. Every view is live data
  from the API, so server rendering would add nothing; nothing needs SEO.
- **UI library.** Nuxt UI (built on Tailwind) for forms, badges, tables and
  toasts.
- **API access.** A Nuxt route rule proxies `/api/**` to the Go API
  (`http://localhost:8080` by default, overridable by environment variable).
  A `useApi()` composable holds typed versions of the API's JSON and turns
  `{"error": ...}` responses into errors that carry the status code. When the
  Go API is down, the proxy answers `502` without an API error body; the
  client reports that, like a failed request, as "could not reach the server".
- **Add item focus.** Nuxt UI's form disables its inputs while the submit
  handler runs, so the page moves focus back to Item name only after the
  form has finished loading.

## Time compression

The storage duration is configured on the API with `STORAGE_DURATION` (a Go
duration). The default is `168h` (7 days); a demo might use `7m`.

- The "expiring soon" reminder fires at **1/7 of the duration before expiry**
  (1 day out of 7; 1 minute out of 7 minutes).
- The API passes the duration into each workflow as **input** when it starts
  the workflow. Each item keeps the timing it was created with, and changing
  the setting never affects running workflows. That avoids non-determinism.

## Local development

Run each in its own terminal from the repo root (see the `Makefile`):

```bash
make temporal           # Temporal dev server (Web UI on :8233); state in data/temporal.db
make api                # HTTP API on :8080; STORAGE_DURATION defaults to 7m here
make worker             # Temporal worker: runs the workflows, writes the store
make frontend-install   # once: frontend dependencies from the lockfile
make frontend           # Nuxt dev server on http://localhost:3000
```

**One terminal: `make demo`.** `process-compose.yaml` runs the same four parts
under [process-compose](https://github.com/F1bonacc1/process-compose), with
`STORAGE_DURATION=70s`. The API and worker wait for Temporal's health check
(`temporal operator cluster health`) and run as built binaries
(`go build -o bin/... && exec`), not `go run`, so a stop or kill reaches the
real process rather than the `go run` wrapper. Disabled one-shot actions:
`worker-kill` (`pkill -9 -f '^bin/worker'`, to show a crash, where the badge
goes offline only after the heartbeat goes stale), `worker-2` (a second
worker on the task queue) and `reset` (`make reset`, with its guards).
process-compose's own control server defaults to `:8080`, the API's port, so
`make demo` moves it to `:8070`; CLI calls need `-p 8070`, for example
`process-compose -p 8070 process start worker-kill`. A readiness probe that
keeps failing gets its process killed, which is why the API probe accepts the
`204` that `/healthz` returns.

`make test`, `make vet` and `make build` cover the backend;
`make frontend-check` typechecks and unit-tests the frontend.

**Runtime data.** Everything the running app keeps lives in `data/` under the
repo root (gitignored): the item store (`storage-tracker.db`) and the Temporal
dev server's own database (`temporal.db`, via `start-dev --db-filename`).
Both survive restarts, so items and their workflows carry on after stopping
any part of the stack. `make reset` deletes `data/` for a clean demo; it
refuses while anything listens on the Temporal (`:7233`) or API (`:8080`)
port or a worker is running, so stop `make temporal`, `make api` and
`make worker` first. A Temporal dev server started without `--db-filename`
keeps workflows in memory and loses them when it stops. `make temporal` also
turns on the worker heartbeat settings (`frontend.WorkerHeartbeatsEnabled`,
`frontend.ListWorkersEnabled`) for the dashboard's worker badge; recent dev
servers have them on by default.

Environment variables:

| Variable | Used by | Default |
|----------|---------|---------|
| `TEMPORAL_ADDRESS` | API, worker | `localhost:7233` |
| `TEMPORAL_NAMESPACE` | API, worker | `default` |
| `STORAGE_DURATION` | API | `168h` (`make api` overrides it to `7m`) |
| `PORT` | API | `8080` |
| `STORE_PATH` | API, worker | `data/storage-tracker.db` (the Makefile uses `data/` under the repo root) |
| `NUXT_API_TARGET` | frontend (read at startup) | `http://localhost:8080` |
| `NUXT_PUBLIC_TEMPORAL_UI_URL` | frontend | `http://localhost:8233` |
| `NUXT_PUBLIC_TEMPORAL_NAMESPACE` | frontend | `default` |

**Frontend dependencies and npm versions.** `npm ci` installs from the
lockfile and works with npm 10. Adding or upgrading a dependency changes the
lockfile, and npm 10.9 crashes while resolving this dependency tree
(`Cannot read properties of null (reading 'edgesOut')`), so use npm 11 for
that: `npx -y npm@11 install <pkg>`. Some packages also ask for Node 22.21 or
later; 22.18 works but prints a warning.

The Temporal Web UI (http://localhost:8233) shows workflow histories next to
the app. That is a large part of the demo.

## Repository layout

```
Makefile                     Local dev targets
process-compose.yaml         The whole stack in one terminal (make demo)
backend/                     Go module github.com/gosixtyfive/temporal-storage-tracker/backend
  cmd/api/                   HTTP API (reads the store, starts workflows, sends Updates)
  cmd/worker/                Temporal worker (workflow + activities that write the store)
  internal/storage/          Workflow, activities, shared types, task queue name
  internal/store/            Store interface and SQLite implementation (schema.sql)
  internal/store/storetest/  Fresh SQLite stores for other packages' tests
  internal/temporalclient/   Temporal client setup from the environment
  internal/api/              HTTP handlers
frontend/                    Nuxt app
  app/pages/                 Routes: / (redirect), /add, /dashboard
  app/components/            Header with the view switch, item cards, worker badge
  app/composables/           useApi(), usePoller() and its users, useNow()
  app/utils/                 API types and client, dashboard logic, form checks, formatting
  test/                      Vitest unit tests for app/utils
brain/                       What the project does
docs/                        How it is built
  images/                    Screenshots used in the README
```

## Key decisions

- **Application store, written only by the workflow.** The workflow
  orchestrates; the store holds the data the UI reads. This is how a real
  system would be built, and it keeps the API to simple reads. (It replaced
  an earlier design where Temporal held all state and the dashboard ran one
  Query per item.)
- **SQLite store behind an interface.** Persistent, so a demo can stop the
  API or worker and show the workflows carrying on, yet still a single file with
  no database server to run. (Replaced an in-memory store.)
- **Separate API and worker processes.** The usual way to deploy a Temporal
  app, and what the failure demo needs: stopping the worker freezes every
  workflow's progress while the dashboard keeps working, and restarting it
  catches up; stopping the API leaves the workflows running. Both share the
  SQLite file. (Replaced a single process, which the original in-memory store
  forced.)
- **Two views, no roles.** Add item and Dashboard, with collect and remove
  on the dashboard. A demo runs them in two windows side by side, which shows
  the workflows better than one page per item. (Replaced a Member/Admin role
  switch with a separate item status view.)
- **Worker badge from Temporal's worker heartbeats.** It shows what Temporal
  itself knows, and it is fast (offline within 1s on a clean stop, ~6s if
  killed). The feature is experimental; without it the badge says
  "unknown". Rejected: task-queue poller listings (a stopped worker stays
  listed for a minute) and our own heartbeat in SQLite (not Temporal's view).
- **Queued Updates answer `202`, not an error.** Temporal holds an Update
  until a worker runs it, so with no worker it is pending, not failed;
  telling the user "timed out" would invite a second click.
- **No custom search attributes.** The dashboard filters in the store, so
  Temporal visibility is not needed.
- **Updates rather than Signals** for collect and remove. Updates can reject
  invalid transitions and return the new state synchronously, which a form
  submission needs.
- **Duration passed as workflow input** rather than read from config inside
  the workflow. This keeps the workflow deterministic.
