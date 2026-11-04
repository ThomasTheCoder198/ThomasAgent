package controller_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
)

func TestTest_ReportsAFailedProbeAs200WithTheCode(t *testing.T) {
	server := sampleServer()
	path := "/mcp-servers/" + server.ID.String() + "/test"
	sync := &stubSync{result: mcpmodel.TestResult{ErrorCode: string(errors.CodeMCPAuthRequired)}}
	rec := do(newRouterWithSync(&stubService{server: server}, sync), http.MethodPost, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	data := dataOf(t, rec)
	require.Equal(t, false, data["ok"])
	require.Equal(t, float64(0), data["toolCount"])
	require.Equal(t, "MCP_AUTH_REQUIRED", data["errorCode"])

	sync = &stubSync{result: mcpmodel.TestResult{OK: true, ToolCount: 6}}
	data = dataOf(t, do(newRouterWithSync(&stubService{server: server}, sync), http.MethodPost, path, ""))
	require.Equal(t, true, data["ok"])
	require.Equal(t, float64(6), data["toolCount"])
	require.NotContains(t, data, "errorCode")
}

func TestRefresh_ReturnsMetadataAndMapsFailures(t *testing.T) {
	server := sampleServer()
	row := appmodel.ExternalToolRow{
		Tool:        appmodel.Tool{ID: uuid.New(), Name: "search_notes", Policy: appmodel.PolicyAuto, Kind: appmodel.SourceKindMCP, NeedsReview: true},
		Description: "Search", Annotations: []byte(`{"readOnlyHint":true}`),
	}
	view := appmodel.ToolView{Tool: row.Tool, ModelName: "mcp_notes_search_notes", External: &row}
	sync := &stubSync{detail: mcpmodel.ServerDetail{Server: server, Tools: []appmodel.ToolView{view}}}
	path := "/mcp-servers/" + server.ID.String() + "/refresh"

	rec := do(newRouterWithSync(&stubService{server: server}, sync), http.MethodPost, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	data := dataOf(t, rec)
	require.Equal(t, server.ID.String(), data["id"])
	require.NotContains(t, data, "tools", "refresh returns metadata; tools have their own paged endpoint")

	for err, status := range map[error]int{
		errors.ErrMCPUnavailable:    http.StatusBadGateway,
		errors.ErrMCPAuthRequired:   http.StatusConflict,
		errors.ErrMCPServerNotFound: http.StatusNotFound,
	} {
		rec := do(newRouterWithSync(&stubService{server: server}, &stubSync{err: err}), http.MethodPost, path, "")
		require.Equal(t, status, rec.Code, err)
	}
	require.Equal(t, http.StatusNotFound, do(newRouter(&stubService{server: server}), http.MethodPost, "/mcp-servers/not-a-uuid/refresh", "").Code)
}
