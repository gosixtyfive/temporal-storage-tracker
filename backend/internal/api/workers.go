package api

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"

	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/storage"
	"github.com/gosixtyfive/temporal-storage-tracker/backend/internal/temporalclient"
)

// WorkerState is what the dashboard's worker indicator shows.
type WorkerState string

const (
	WorkerOnline  WorkerState = "online"
	WorkerOffline WorkerState = "offline"
	// WorkerUnknown: Temporal could not say, for example because worker
	// heartbeats are not enabled on the server.
	WorkerUnknown WorkerState = "unknown"
)

// WorkerStatus is the result of a worker check. Detail explains an unknown
// state.
type WorkerStatus struct {
	State  WorkerState `json:"status"`
	Detail string      `json:"detail,omitempty"`
}

// staleAfter is how long without a heartbeat before a worker that never said
// goodbye (it was killed) counts as gone: three missed heartbeats.
const staleAfter = 3 * temporalclient.WorkerHeartbeatInterval

// workerAlive decides from Temporal's worker heartbeat data. A cleanly
// stopped worker reports SHUTTING_DOWN or SHUTDOWN at once; a killed one stays
// RUNNING but its heartbeats stop, so its last heartbeat ages.
//
// The age is measured from the heartbeat's own timestamp, which comes from the
// worker's clock (fine when the API and worker share a machine, as in the
// demo). The heartbeat's "elapsed since last heartbeat" field is the gap
// between consecutive heartbeats, recorded when one arrives, so it does not
// grow after a worker dies and cannot be used for this.
func workerAlive(status enums.WorkerStatus, heartbeatAge time.Duration) bool {
	return status == enums.WORKER_STATUS_RUNNING && heartbeatAge < staleAfter
}

// WorkerStatus asks Temporal whether a worker is serving the storage-tracker
// task queue, using worker heartbeats (an experimental Temporal feature).
func (t *temporalWorkflows) WorkerStatus(ctx context.Context) (WorkerStatus, error) {
	ns := temporalclient.Namespace()
	svc := t.c.WorkflowService()

	list, err := svc.ListWorkers(ctx, &workflowservice.ListWorkersRequest{
		Namespace: ns,
		PageSize:  100,
		Query:     fmt.Sprintf("TaskQueue = '%s'", storage.TaskQueue),
	})
	if err != nil {
		if featureDisabled(err) {
			return WorkerStatus{
				State:  WorkerUnknown,
				Detail: "Worker heartbeats are not enabled on this Temporal server (run it with make temporal).",
			}, nil
		}
		return WorkerStatus{}, classify(err)
	}

	for _, w := range list.GetWorkers() {
		// The list carries the status but not the heartbeat age; only workers
		// still claiming to run need the detail.
		if w.GetTaskQueue() != storage.TaskQueue || w.GetStatus() != enums.WORKER_STATUS_RUNNING {
			continue
		}
		desc, err := svc.DescribeWorker(ctx, &workflowservice.DescribeWorkerRequest{
			Namespace:         ns,
			WorkerInstanceKey: w.GetWorkerInstanceKey(),
		})
		if err != nil {
			var notFound *serviceerror.NotFound
			if errors.As(err, &notFound) {
				continue // gone between the two calls
			}
			return WorkerStatus{}, classify(err)
		}
		hb := desc.GetWorkerInfo().GetWorkerHeartbeat()
		if workerAlive(hb.GetStatus(), time.Since(hb.GetHeartbeatTime().AsTime())) {
			return WorkerStatus{State: WorkerOnline}, nil
		}
	}
	return WorkerStatus{State: WorkerOffline}, nil
}

// featureDisabled reports whether the server rejected ListWorkers because the
// feature is off or not implemented (an older server).
func featureDisabled(err error) bool {
	var unimplemented *serviceerror.Unimplemented
	var denied *serviceerror.PermissionDenied
	var precondition *serviceerror.FailedPrecondition
	return errors.As(err, &unimplemented) || errors.As(err, &denied) || errors.As(err, &precondition)
}
