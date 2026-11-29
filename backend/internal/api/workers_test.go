package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
)

func TestWorkerAlive(t *testing.T) {
	assert.True(t, workerAlive(enums.WORKER_STATUS_RUNNING, 0))
	assert.True(t, workerAlive(enums.WORKER_STATUS_RUNNING, staleAfter-time.Millisecond))
	// Killed: still RUNNING, but no heartbeat for three intervals.
	assert.False(t, workerAlive(enums.WORKER_STATUS_RUNNING, staleAfter))
	// Stopped cleanly: says so at once.
	assert.False(t, workerAlive(enums.WORKER_STATUS_SHUTTING_DOWN, 0))
	assert.False(t, workerAlive(enums.WORKER_STATUS_SHUTDOWN, 0))
	assert.False(t, workerAlive(enums.WORKER_STATUS_UNSPECIFIED, 0))
}

func TestFeatureDisabled(t *testing.T) {
	assert.True(t, featureDisabled(serviceerror.NewUnimplemented("no")))
	assert.True(t, featureDisabled(serviceerror.NewPermissionDenied("ListWorkers is disabled", "")))
	assert.True(t, featureDisabled(serviceerror.NewFailedPrecondition("disabled")))
	assert.False(t, featureDisabled(serviceerror.NewUnavailable("down")))
}
