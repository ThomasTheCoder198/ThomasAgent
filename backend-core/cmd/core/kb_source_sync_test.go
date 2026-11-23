package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	googleservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

type fakeGoogleSync struct{ calls chan struct{} }

func (f fakeGoogleSync) SyncDue(context.Context) (int64, error) {
	f.calls <- struct{}{}
	return 3, nil
}

func googleSyncRuntime(configured bool) *coreRuntime {
	google := config.GoogleConfig{SyncInterval: time.Hour, SyncTimeout: 10 * time.Minute}
	if configured {
		google.ClientID, google.ClientSecret = "client", "secret"
	}
	return &coreRuntime{cfg: config.Config{Google: google}}
}

func jobNames(rt *coreRuntime, sync googleservice.SyncService) []string {
	var out []string
	for _, job := range rt.workerJobs(nil, nil, nil, sync) {
		out = append(out, job.Name)
	}
	return out
}

func TestGoogleSyncJob_ConfiguredSchedule(t *testing.T) {
	calls := make(chan struct{}, 1)
	job := googleSyncRuntime(true).googleSyncJob(fakeGoogleSync{calls})
	require.Equal(t, "kb-sources.sync", job.Name)
	require.Equal(t, time.Hour, job.Interval)
	require.Equal(t, 10*time.Minute, job.Timeout)
	count, err := job.Run(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	require.Len(t, calls, 1)
}

// The worker builds the sync service only when the owner supplied an OAuth client: without one the job is not scheduled.
func TestWorkerJobs_RegistersSyncOnlyWhenGoogleIsConfigured(t *testing.T) {
	off := googleSyncRuntime(false)
	service, err := off.newWorkerGoogleSync(nil, nil, nil, nil)
	require.NoError(t, err)
	require.Nil(t, service, "no OAuth client: no sync service")
	require.NotContains(t, jobNames(off, service), "kb-sources.sync")
	require.Contains(t, jobNames(googleSyncRuntime(true), fakeGoogleSync{make(chan struct{}, 1)}), "kb-sources.sync")
}
