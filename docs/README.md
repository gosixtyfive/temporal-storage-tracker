# Docs: How the project is built

This directory describes **how** temporal-storage-tracker is built: its
architecture, components, how they connect, data flow, and technical decisions.
What the project does belongs in [`../brain/`](../brain/README.md).

## Index

- [architecture.md](architecture.md): stack, components, SQLite store, what
  happens when a part stops, HTTP API, frontend, time compression, local
  development, and key decisions
- [storage-workflow.md](storage-workflow.md): `StorageItemWorkflow` states,
  flow, concurrency rules, Updates, Query, activities, notification wording
  (including late reminders), and testing
