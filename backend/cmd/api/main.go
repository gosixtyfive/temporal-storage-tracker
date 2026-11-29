// Command api serves the HTTP API the frontend uses. It reads items from the
// SQLite store (STORE_PATH) and makes every change through Temporal: starting
// workflows and sending Updates. The workflows' activities run in the separate
// worker process (cmd/worker). See docs/architecture.md#components.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/api"
	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/store"
	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/temporalclient"
)

const defaultStorageDuration = 7 * 24 * time.Hour

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	storageDuration, err := parseStorageDuration(os.Getenv("STORAGE_DURATION"))
	if err != nil {
		return err
	}

	c, err := temporalclient.Dial(logger)
	if err != nil {
		return fmt.Errorf("connect to Temporal: %w", err)
	}
	defer c.Close()

	// The API only reads the store; the worker's activities write it.
	storePath := store.PathFromEnv()
	st, err := store.Open(context.Background(), storePath)
	if err != nil {
		return err
	}
	defer st.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	api.New(api.Config{
		Store:           st,
		Workflows:       api.NewWorkflows(c),
		StorageDuration: storageDuration,
		Logger:          logger,
	}).Register(mux)

	addr := ":" + getenv("PORT", "8080")
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("api listening", "addr", addr, "store", storePath, "storageDuration", storageDuration)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http: %w", err)
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// parseStorageDuration reads STORAGE_DURATION as a Go duration (for example
// "168h" or "7m"), defaulting to 7 days. The API passes it into each workflow
// it starts.
func parseStorageDuration(s string) (time.Duration, error) {
	if s == "" {
		return defaultStorageDuration, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid STORAGE_DURATION %q: %w", s, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("STORAGE_DURATION must be positive, got %q", s)
	}
	return d, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
