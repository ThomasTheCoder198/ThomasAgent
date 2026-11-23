package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

type fakeMCPPurger struct{ calls chan struct{} }

func (f fakeMCPPurger) PurgeInactiveMCPConversations(context.Context) (int64, error) {
	f.calls <- struct{}{}
	return 4, nil
}

func TestMCPPurgeJob_ConfiguredSchedule(t *testing.T) {
	rt := coreRuntime{cfg: config.Config{MCPServer: config.MCPServerConfig{PurgeInterval: 24 * time.Hour}, ConversationRetentionPurgeTimeout: time.Second}}
	calls := make(chan struct{}, 1)
	job := rt.mcpPurgeJob(fakeMCPPurger{calls})
	require.Equal(t, "mcp-conversations.purge", job.Name)
	require.Equal(t, 24*time.Hour, job.Interval)
	require.Equal(t, time.Second, job.Timeout)
	count, err := job.Run(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 4, count)
	require.Len(t, calls, 1)
}

func TestWorkerJobs_RegisterTheMCPPurgeOnlyWhenTheServerIsEnabled(t *testing.T) {
	names := func(rt *coreRuntime) []string {
		var out []string
		for _, job := range rt.workerJobs(nil, nil, nil, nil) {
			out = append(out, job.Name)
		}
		return out
	}
	require.NotContains(t, names(&coreRuntime{}), mcpPurgeJobName)
	enabled := &coreRuntime{cfg: config.Config{MCPServer: config.MCPServerConfig{Enabled: true, PurgeInterval: time.Hour}}}
	require.Contains(t, names(enabled), mcpPurgeJobName)
}
