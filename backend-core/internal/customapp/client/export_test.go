package client

import (
	"time"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
)

// EffectiveTimeoutForTest exposes the timeout a call to def would get, so the config cap is testable without a server.
func (c *AppClient) EffectiveTimeoutForTest(def appmodel.ToolDef) time.Duration {
	return c.effectiveTimeout(def)
}
