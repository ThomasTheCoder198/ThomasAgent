package main

import (
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/periodic"
)

const widgetPurgeJobName = "widget-conversations.purge"

func (rt *coreRuntime) widgetPurgeJob(service conversationPurger) periodic.Job {
	return periodic.Job{Name: widgetPurgeJobName, Interval: rt.cfg.Widget.PurgeInterval, Timeout: rt.cfg.ConversationRetentionPurgeTimeout, Run: service.PurgeInactiveConversations}
}
