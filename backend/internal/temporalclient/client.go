// Package temporalclient builds the Temporal client shared by the API and the
// worker, configured from the environment.
package temporalclient

import (
	"log/slog"
	"os"
	"time"

	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
)

const (
	defaultHostPort  = "localhost:7233"
	defaultNamespace = "default"
)

// WorkerHeartbeatInterval is how often workers created from this client report
// themselves to Temporal (an experimental SDK feature). The dashboard's worker
// indicator treats a worker as gone after a few missed heartbeats. The server
// must have frontend.WorkerHeartbeatsEnabled and frontend.ListWorkersEnabled
// set (make temporal does this).
const WorkerHeartbeatInterval = 2 * time.Second

// Namespace returns the Temporal namespace in use (TEMPORAL_NAMESPACE).
func Namespace() string {
	return getenv("TEMPORAL_NAMESPACE", defaultNamespace)
}

// Dial connects to Temporal using TEMPORAL_ADDRESS and TEMPORAL_NAMESPACE,
// defaulting to the local dev server.
func Dial(logger *slog.Logger) (client.Client, error) {
	return client.Dial(client.Options{
		HostPort:                getenv("TEMPORAL_ADDRESS", defaultHostPort),
		Namespace:               Namespace(),
		Logger:                  tlog.NewStructuredLogger(logger),
		WorkerHeartbeatInterval: WorkerHeartbeatInterval,
	})
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
