package main

import (
	"context"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/periodic"
)

const mcpPurgeJobName = "mcp-conversations.purge"

type mcpConversationPurger interface {
	PurgeInactiveMCPConversations(context.Context) (int64, error)
}

func (rt *coreRuntime) mcpPurgeJob(service mcpConversationPurger) periodic.Job {
	return periodic.Job{Name: mcpPurgeJobName, Interval: rt.cfg.MCPServer.PurgeInterval, Timeout: rt.cfg.ConversationRetentionPurgeTimeout, Run: service.PurgeInactiveMCPConversations}
}
