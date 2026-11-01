package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/periodic"
)

type fakeApprovalExpirer struct{ calls chan struct{} }

func (f fakeApprovalExpirer) ExpireDue(context.Context) (int64, error) {
	f.calls <- struct{}{}
	return 2, nil
}

func approvalSweepRuntime(t *testing.T, log *syncBuffer) coreRuntime {
	t.Helper()
	logger, err := logging.NewLogger(log, "info", "core-test", "test", nil)
	require.NoError(t, err)
	return coreRuntime{cfg: config.Config{ToolApproval: config.ApprovalConfig{SweepInterval: time.Millisecond, SweepTimeout: 3 * time.Second}}, log: logger}
}

func TestApprovalSweepJob_HasTheNameTheIntervalAndTheTimeoutOfTheConfig(t *testing.T) {
	app := approvalSweepRuntime(t, &syncBuffer{})

	job := app.approvalSweepJob(fakeApprovalExpirer{calls: make(chan struct{}, 1)})

	require.Equal(t, "tool-approvals.expire", job.Name)
	require.Equal(t, time.Millisecond, job.Interval)
	require.Equal(t, 3*time.Second, job.Timeout)
}

func TestApprovalSweepJob_RunsExpireDueAndStops(t *testing.T) {
	output := &syncBuffer{}
	app := approvalSweepRuntime(t, output)
	calls := make(chan struct{}, 10)
	ctx, cancel := context.WithCancel(t.Context())
	finished := make(chan struct{})
	runner := periodic.Runner{Redis: startWorkerTestRedis(t), Log: app.log}
	go func() {
		_ = runner.Run(ctx, []periodic.Job{app.approvalSweepJob(fakeApprovalExpirer{calls})})
		close(finished)
	}()
	select {
	case <-calls:
	case <-time.After(time.Second):
		t.Fatal("the sweep did not run")
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("the sweep did not stop")
	}
	records := output.find(t, "periodic job completed")
	require.NotEmpty(t, records)
	require.Equal(t, approvalSweepJobName, records[0]["job"])
	require.EqualValues(t, 2, records[0][logging.FieldCount])
}
