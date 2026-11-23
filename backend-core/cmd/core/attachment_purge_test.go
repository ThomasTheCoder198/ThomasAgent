package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

type fakeAttachmentPurger struct{ calls chan struct{} }

func (f fakeAttachmentPurger) Purge(context.Context) (int64, error) {
	f.calls <- struct{}{}
	return 5, nil
}

func TestAttachmentPurgeJob_ConfiguredSchedule(t *testing.T) {
	rt := coreRuntime{cfg: config.Config{Attachment: config.AttachmentConfig{PurgeInterval: time.Hour, PurgeTimeout: 5 * time.Minute}}}
	calls := make(chan struct{}, 1)
	job := rt.attachmentPurgeJob(fakeAttachmentPurger{calls})
	require.Equal(t, "attachments.purge", job.Name)
	require.Equal(t, time.Hour, job.Interval)
	require.Equal(t, 5*time.Minute, job.Timeout)
	count, err := job.Run(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 5, count)
	require.Len(t, calls, 1)
}

func TestWorkerJobs_RegistersAttachmentPurge(t *testing.T) {
	names := func(rt *coreRuntime, purger fakeAttachmentPurger) []string {
		var out []string
		jobs := rt.workerJobs(nil, nil, purger, nil)
		for _, job := range jobs {
			out = append(out, job.Name)
		}
		return out
	}
	rt := &coreRuntime{cfg: config.Config{Attachment: config.AttachmentConfig{PurgeInterval: time.Hour, PurgeTimeout: time.Minute}}}
	require.Contains(t, names(rt, fakeAttachmentPurger{make(chan struct{}, 1)}), "attachments.purge")
}
