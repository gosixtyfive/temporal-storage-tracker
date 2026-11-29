// Command worker hosts StorageItemWorkflow and its activities on the
// storage-tracker task queue. The activities write to the SQLite store
// (STORE_PATH), the same file the API reads. Stopping the worker pauses every
// workflow's progress, not the workflows themselves: Temporal keeps their
// timers, and a restarted worker picks up where they left off.
// See docs/architecture.md#components.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"go.temporal.io/sdk/worker"

	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/storage"
	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/store"
	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/temporalclient"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("worker stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	c, err := temporalclient.Dial(logger)
	if err != nil {
		return fmt.Errorf("connect to Temporal: %w", err)
	}
	defer c.Close()

	storePath := store.PathFromEnv()
	st, err := store.Open(context.Background(), storePath)
	if err != nil {
		return err
	}
	defer st.Close()

	w := worker.New(c, storage.TaskQueue, worker.Options{})
	w.RegisterWorkflow(storage.StorageItemWorkflow)
	w.RegisterActivity(&storage.Activities{Store: st})

	logger.Info("worker starting", "taskQueue", storage.TaskQueue, "store", storePath)
	// Run blocks until SIGINT/SIGTERM, then stops polling and lets in-flight
	// activities finish before returning.
	if err := w.Run(worker.InterruptCh()); err != nil {
		return fmt.Errorf("worker: %w", err)
	}
	return nil
}
