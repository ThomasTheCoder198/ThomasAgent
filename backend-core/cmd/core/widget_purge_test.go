package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

func TestWidgetPurgeJob_ConfiguredSchedule(t *testing.T) {
	rt := coreRuntime{cfg: config.Config{Widget: config.WidgetConfig{PurgeInterval: time.Minute}, ConversationRetentionPurgeTimeout: time.Second}}
	calls := make(chan struct{}, 1)
	job := rt.widgetPurgeJob(fakeConversationPurger{calls})
	require.Equal(t, "widget-conversations.purge", job.Name)
	require.Equal(t, time.Minute, job.Interval)
	require.Equal(t, time.Second, job.Timeout)
	count, err := job.Run(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	require.Len(t, calls, 1)
}
