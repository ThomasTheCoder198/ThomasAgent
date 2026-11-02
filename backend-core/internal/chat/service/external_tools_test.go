package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// fakeExternalTools is the run's ExternalToolSource.
type fakeExternalTools struct {
	tools []appmodel.OfferedExternalTool
	err   error
}

func (f *fakeExternalTools) OfferedExternalTools(context.Context, uuid.UUID) ([]appmodel.OfferedExternalTool, error) {
	return f.tools, f.err
}

func offeredExternalFixture() appmodel.OfferedExternalTool {
	return appmodel.OfferedExternalTool{ToolID: uuid.New(), SourceID: uuid.New(), ServerID: uuid.New(), Kind: appmodel.SourceKindMCP,
		ServerSlug: "sample", ServerName: "Sample", Name: "get_time", ModelName: "mcp_sample_get_time", Description: "time",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`), Policy: appmodel.PolicyAuto}
}

// 3b.3-1 only offers MCP tools: the run has no external caller yet, so a call is refused like an unknown tool, nothing is
// dialled and the audit row says rejected (3b.3-2 replaces this with the real call).
func TestRun_OfferedMCPToolIsInTheToolBlockButARefusedCall(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.deps.ExternalTools = &fakeExternalTools{tools: []appmodel.OfferedExternalTool{offeredExternalFixture()}}
	})
	h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "ok")

	_, err := h.execute(t, tenantContext(), "mấy giờ?")

	require.NoError(t, err)
	require.Contains(t, h.offeredToolNames(0), "mcp_sample_get_time")
	require.Empty(t, h.apps.calls)
	require.Empty(t, h.tools.calls, "a refused MCP call never reaches ragx")
	require.Equal(t, "rejected", h.audit.only(t).Metadata["status"])
}

func TestRun_ExternalSourceFailureKeepsTheOtherTools(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.deps.ExternalTools = &fakeExternalTools{err: errors.New("db down")}
	})
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return searchData(false, chunkSpec{"c-1", 1, "nội dung"}), nil
	}
	h.scriptCall("call_1", "kb_search", `{"query":"x"}`, "ok")

	_, err := h.execute(t, tenantContext(), "x")

	require.NoError(t, err)
	require.Contains(t, h.offeredToolNames(0), "kb_search")
	require.NotContains(t, h.offeredToolNames(0), "mcp_sample_get_time")
	require.Equal(t, 1, h.logs.count("chat external tools unavailable"))
}
