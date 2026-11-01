package main

import (
	"context"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/periodic"
)

// approvalSweepJobName is the periodic job that expires tool approvals nobody decided (M3a R4).
const approvalSweepJobName = "tool-approvals.expire"

type approvalExpirer interface {
	ExpireDue(context.Context) (int64, error)
}

func (rt *coreRuntime) approvalSweepJob(service approvalExpirer) periodic.Job {
	return periodic.Job{Name: approvalSweepJobName, Interval: rt.cfg.ToolApproval.SweepInterval, Timeout: rt.cfg.ToolApproval.SweepTimeout, Run: service.ExpireDue}
}
