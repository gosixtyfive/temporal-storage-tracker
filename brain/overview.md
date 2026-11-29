# Overview

## Purpose

temporal-storage-tracker is a **demo application** that shows how
[Temporal](https://temporal.io) workflows can drive a real-world, long-running
business process. The domain is deliberately simple and familiar so the
workflow concepts stay in focus.

## The scenario

A makerspace has a shared storage area. Members may leave items there
(projects in progress, materials, tools) for a limited time. The application
tracks each stored item and reminds the member as the storage time runs out
and after it has expired.

Each stored item is a long-running process with time-based steps, which is a
natural fit for a Temporal workflow.

## People in the scenario

**Members** leave items in the storage area and collect them again.
**Admins** look after the storage area and can remove items. These are
people in the scenario, not roles in the app: the demo has **no accounts and
no role switching**. Anyone using it can add items and collect or remove
them.

## Core features

The app has two views, with a single switch between them:

1. **Add item.** A simple form to register an item a member is leaving in
   the shared area. Each item added starts its own workflow. The form stays
   open so several items can be added in a row.
2. **Dashboard.** Every stored item with its state, how much storage time is
   left, and its notifications, highlighting items that are expiring soon or
   have expired. From here an item can be **collected** (by its member) or
   **removed** (by an admin).
3. **Notifications.** The member is notified when:
   - the item's storage time is **about to expire**,
   - the item **has expired** (once; nothing further is sent after expiry),
   - an admin **removes** the item.

   Notifications are shown on the dashboard. No email or other external
   delivery.

   **Late notifications.** If the system was down when a notification came
   due, it is sent as soon as the system is back, and its wording reflects
   that moment: a late reminder states the time actually left; a reminder
   that only goes out after the item has expired says it was delayed and that
   the item has already expired (the expiry notice follows). Notifications
   are never skipped.

## Running a demo

The intended setup is **two browser windows side by side**: one on Add item
to enter items, one on the Dashboard to watch every item move through its
lifecycle as it happens. The Temporal Web UI can sit alongside to show the
workflows themselves.

### The lifecycle

1. Start with a clean slate and short timing, so a whole lifecycle takes
   about a minute (commands in `README.md`; for example a 70-second storage
   time with the reminder 10 seconds before expiry).
2. Add a few items. Each appears on the dashboard as **Stored** with a
   countdown.
3. Collect one straight away: it ends as **Collected**.
4. Wait for the reminder: the others turn **Expiring soon**, and a
   "Reminder sent" toast appears for each.
5. Remove one while it is expiring; let another reach **Expired**, then
   collect it. The dashboard's tiles count how often items were collected
   versus removed.
6. Open an item's **Workflow** link to show its history in Temporal: the
   timers, the steps that recorded each change, and the collect or remove
   request.

### The failure demo

The point: the process lives in Temporal, not in the application, so
stopping parts of the application loses nothing.

1. **Stop the worker** (the part that runs the workflows) while items are
   counting down. The dashboard keeps working and its badge turns
   **Worker offline**. Let a reminder time and an expiry time pass: the
   items stay where they were, because nothing is running their workflows.
2. Click **Collect** on one item. The request is accepted, not lost: the
   card says it is waiting for a worker.
3. **Start the worker again.** Within a second or two everything catches
   up: the overdue reminders and expiry notices go out, the waiting collect
   is applied, and the badge is back to **Worker online**. The notices carry
   the time they actually went out, and a reminder that only went out after
   expiry says it was delayed.
4. **Stop the API** (the part the browser talks to). The dashboard shows it
   cannot reach the server but keeps the last view. The workflows carry on
   regardless.
5. **Start the API again.** The dashboard shows everything that happened
   while it was gone.
6. Optionally **stop and restart Temporal** itself: the workflows resume
   where they left off, because Temporal keeps them in its own database.

Things to mention: a collect requested while no worker is running is held
by Temporal, and would be lost only if Temporal itself restarted before a
worker picked it up. Each part restarts on its own; none needs the others to
be restarted with it.

## Storage timing

- The storage duration is **fixed** for all items.
- The "expiring soon" reminder fires at a fixed portion of that duration
  before the end.
- Real-world reference: a **7-day** duration with the reminder **1 day
  before** expiry.
- **Demo time compression.** Timings must be compressible (for example,
  minutes instead of days) so a full lifecycle can be shown live. The
  reminder keeps the same proportion of the duration (1/7 before expiry)
  at any scale.

## Item lifecycle

```
Stored ──▶ Expiring soon ──▶ Expired
   │              │              │
   ├──────────────┼──────────────┼──▶ Collected by member
   └──────────────┴──────────────┴──▶ Removed by admin
```

- **Stored**: in the storage area, within its allowed time.
- **Expiring soon**: in the final part of its time; the member has been
  reminded.
- **Expired**: past its allowed time; the member has been notified once.
- **Collected by member**: the member took the item back. Ends tracking.
- **Removed by admin**: an admin cleared the item from the storage area.
  This can happen **at any time**, not only after expiry (typically because
  the member did not collect an expired item). The member is notified.
  Ends tracking.

Storage time cannot be extended.

Collected and Removed are separate end states. The dashboard can then show
how often items are collected on time and how often an admin has to step in.

## Non-goals (for the demo)

- User accounts, authentication, or real permissions
- Production-grade notification delivery
- Physical storage management (locations, capacity)

## Open questions

_None right now._

## Resolved

- The app has two views, Add item and Dashboard, and no roles. Collect and
  remove both happen on the dashboard; there is no separate item status
  page. (Replaced an earlier Member/Admin role switch with a status view.)
- Notifications are shown in the UI only; no email.
- Storage time cannot be extended.
- An admin can remove an item at any time, and the member is notified.

- Storage duration is fixed (real world: 7 days).
- The "expiring soon" reminder fires at a fixed portion before expiry (real
  world: 1 day before).
- Exactly one notification is sent at expiry, with nothing after it.
- A reminder sent late (the system was down) is still sent, worded from the
  time it actually goes out.
- Timings are compressible for demos.
- Admin removal of an uncollected item is a separate end state from member
  collection.
