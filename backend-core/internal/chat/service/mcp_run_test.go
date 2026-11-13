package service_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// asMCPRun makes the stored conversation a key's: like the widget run, the channel comes from the row.
func asMCPRun(keyID uuid.UUID) func(*harness) {
	return func(h *harness) {
		h.store.conv.Channel, h.store.conv.MCPKeyID = convmodel.ChannelMCP, &keyID
	}
}

func TestToolQuota_MCPKeyPerToolPerHour(t *testing.T) {
	const perHour = 2
	limiter, metrics := &quotaLimiter{allowed: perHour}, &quotaMetrics{}
	withMCPQuota := func(h *harness) {
		h.deps.ToolLimiter, h.deps.MCPToolCallsPerKeyPerHour, h.deps.Metrics = limiter, perHour, metrics
	}
	key, otherKey := uuid.New(), uuid.New()

	h := newHarness(t, asMCPRun(key), withMCPQuota)
	h.appTools.offer(publicApp())
	scriptThreeEchoCalls(h)
	events := h.runAll(t, "mấy giờ?")

	require.Len(t, h.apps.calls, perHour, "the third call of one tool by one key never reaches the App")
	require.Contains(t, h.toolResponseText(t, 3, "call_3"), "tool quota reached")
	require.Len(t, eventsOf[model.ToolOutputError](events), 1, "the model sees the error and the run goes on")
	require.NotEmpty(t, eventsOf[model.Finish](events))
	require.Equal(t, map[string]int{key.String() + "|app_sample_echo_time": perHour + 1}, limiter.hits, "identity is key id|tool")
	require.Equal(t, string(errors.CodeRateLimited), h.audit.snapshot()[2].Metadata["errorCode"])

	other := newHarness(t, asMCPRun(otherKey), withMCPQuota)
	other.appTools.offer(publicApp())
	other.scriptCall("call_1", "app_sample_echo_time", `{}`, "xong")
	other.apps.reply(appclient.AppResult{Attempts: 1})
	other.runAll(t, "mấy giờ?")
	require.Len(t, other.apps.calls, 1, "another key is unaffected")
}
