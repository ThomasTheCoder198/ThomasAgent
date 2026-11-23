package main

import (
	attachmentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/periodic"
)

// attachmentPurgeJob removes expired, deleted and orphaned chat attachments (M5 R9). Its deadline is its own
// (CORE_ATTACHMENT_PURGE_TIMEOUT): each row is a ragx call, so a batch is slower than a conversation purge.
func (rt *coreRuntime) attachmentPurgeJob(service attachmentservice.AttachmentPurgeService) periodic.Job {
	return periodic.Job{Name: attachmentservice.PurgeJobName, Interval: rt.cfg.Attachment.PurgeInterval, Timeout: rt.cfg.Attachment.PurgeTimeout, Run: service.Purge}
}
