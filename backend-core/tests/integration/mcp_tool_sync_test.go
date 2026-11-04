package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

const (
	mcpToolsPath    = "/tools/"
	mcpGoodKey      = "test-key"
	mcpSchemaObject = `{"type":"object","properties":{"q":{"type":"string"}}}`
)

// mcpToolServer is an in-process MCP server whose tool list a test replaces between refreshes. A new MCP session reads
// the list when it initializes, so each refresh sees the current one.
type mcpToolServer struct {
	*httptest.Server
	mu    sync.Mutex
	tools []*mcp.Tool
	// requireKey makes the server answer 401 unless the request carries X-Api-Key: mcpGoodKey.
	requireKey bool
}

func (s *mcpToolServer) set(tools ...*mcp.Tool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = tools
}

func (s *mcpToolServer) host() string   { return strings.TrimPrefix(s.URL, "http://") }
func (s *mcpToolServer) mcpURL() string { return s.URL + "/mcp" }

func newMCPToolServer(t *testing.T) *mcpToolServer {
	t.Helper()
	s := &mcpToolServer{}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		server := mcp.NewServer(&mcp.Implementation{Name: "notes", Version: "1"}, nil)
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, tool := range s.tools {
			server.AddTool(tool, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{}, nil
			})
		}
		return server
	}, nil)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.requireKey && r.Header.Get("X-Api-Key") != mcpGoodKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func mcpTool(name, description string, annotations *mcp.ToolAnnotations) *mcp.Tool {
	return &mcp.Tool{Name: name, Description: description, InputSchema: json.RawMessage(mcpSchemaObject), Annotations: annotations}
}

func mcpV1Tools() []*mcp.Tool {
	return []*mcp.Tool{
		mcpTool("search_notes", "Search notes", &mcp.ToolAnnotations{ReadOnlyHint: true}),
		mcpTool("delete_note", "Delete a note", &mcp.ToolAnnotations{DestructiveHint: new(bool)}),
		mcpTool("add_note", "Add a note", nil),
	}
}

type mcpToolView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ModelName   string `json:"modelName"`
	Description string `json:"description"`
	Policy      string `json:"policy"`
	Public      bool   `json:"public"`
	ReadOnly    bool   `json:"readOnly"`
	Source      string `json:"source"`
	NeedsReview bool   `json:"needsReview"`
	Missing     bool   `json:"missing"`
}

type mcpDetailView struct {
	mcpServerView
	Tools []mcpToolView `json:"tools"`
}

type mcpTestView struct {
	OK        bool   `json:"ok"`
	ToolCount int    `json:"toolCount"`
	ErrorCode string `json:"errorCode"`
}

func (v mcpDetailView) tool(t *testing.T, name string) mcpToolView {
	t.Helper()
	for _, tool := range v.Tools {
		if tool.Name == name {
			return tool
		}
	}
	require.FailNow(t, "tool not listed", name)
	return mcpToolView{}
}

func (f *mcpFixture) refresh(t *testing.T, org, serverID string) mcpDetailView {
	t.Helper()
	res := f.post(t, org, mcpListPath+"/"+serverID+"/refresh", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	return f.withTools(t, org, serverID, decodeData[mcpDetailView](t, res))
}

// withTools adds the stored tools the detail no longer embeds, read from the paged sub-resource.
func (f *mcpFixture) withTools(t *testing.T, org, serverID string, view mcpDetailView) mcpDetailView {
	t.Helper()
	res := f.get(t, org, mcpListPath+"/"+serverID+"/tools")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	view.Tools = decodeData[[]mcpToolView](t, res)
	return view
}

func (f *mcpFixture) detail(t *testing.T, org, serverID string) mcpDetailView {
	t.Helper()
	return f.withTools(t, org, serverID, decodeData[mcpDetailView](t, f.get(t, org, mcpListPath+"/"+serverID)))
}

func (f *mcpFixture) probe(t *testing.T, org, serverID string) mcpTestView {
	t.Helper()
	res := f.post(t, org, mcpListPath+"/"+serverID+"/test", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	return decodeData[mcpTestView](t, res)
}

func (f *mcpFixture) toolActions(t *testing.T, org string) []string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT action FROM audit_events WHERE tenant_id = $1 AND action LIKE 'tool.%' ORDER BY created_at, id`, f.orgs[org])
	require.NoError(t, err)
	defer rows.Close()
	actions := []string{}
	for rows.Next() {
		var action string
		require.NoError(t, rows.Scan(&action))
		actions = append(actions, action)
	}
	return actions
}

func (f *mcpFixture) serverStatus(t *testing.T, serverID string) (status, code string, checked bool) {
	t.Helper()
	var errCode *string
	var at *string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT status, last_error_code, last_checked_at::text FROM mcp_servers WHERE id = $1`, serverID).Scan(&status, &errCode, &at))
	if errCode != nil {
		code = *errCode
	}
	return status, code, at != nil
}

func TestMCPToolSync_TestRefreshReviewEndToEnd(t *testing.T) {
	server := newMCPToolServer(t)
	f := newMCPFixture(t, server.host())
	server.set(mcpV1Tools()...)
	created := f.create(t, "org-a", mcpBody(mcpSlugNotes, server.mcpURL()))

	// Test connects and lists but writes only the health fields.
	probe := f.probe(t, "org-a", created.ID)
	require.Equal(t, mcpTestView{OK: true, ToolCount: 3}, probe)
	status, _, checked := f.serverStatus(t, created.ID)
	require.Equal(t, "ok", status)
	require.True(t, checked)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1`, created.SourceID), "test stores no tool")
	require.Empty(t, f.toolActions(t, "org-a"))

	// First refresh: R5 default policies, nothing public, one audit row per tool.
	first := f.refresh(t, "org-a", created.ID)
	require.Len(t, first.Tools, 3)
	require.Equal(t, 3, first.ToolCount)
	require.Equal(t, "auto", first.tool(t, "search_notes").Policy)
	require.Equal(t, "ask", first.tool(t, "delete_note").Policy)
	require.Equal(t, "ask", first.tool(t, "add_note").Policy)
	require.Equal(t, "mcp_notes_search_notes", first.tool(t, "search_notes").ModelName)
	require.True(t, first.tool(t, "search_notes").ReadOnly)
	for _, tool := range first.Tools {
		require.Equal(t, "mcp", tool.Source)
		require.False(t, tool.Public)
		require.False(t, tool.NeedsReview)
	}
	for name, where := range map[string]string{"a sha256 fingerprint": `fingerprint ~ '^[0-9a-f]{64}$'`, "the listed schema": `input_schema IS NOT NULL`,
		"no pending review": `NOT needs_review`, "nothing missing": `NOT missing`, "a description": `description <> ''`} {
		require.Equal(t, 3, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1 AND `+where, created.SourceID), name)
	}
	require.Equal(t, []string{"tool.discovered", "tool.discovered", "tool.discovered"}, f.toolActions(t, "org-a"))

	// The same list again changes nothing and audits nothing.
	f.refresh(t, "org-a", created.ID)
	require.Len(t, f.toolActions(t, "org-a"), 3)

	// The operator trusts search_notes; the server then changes it, drops add_note and adds export_notes.
	search := first.tool(t, "search_notes")
	patched := f.patch(t, "org-a", mcpToolsPath+search.ID, map[string]any{"policy": "auto"})
	require.Equal(t, http.StatusOK, patched.Code, patched.Body.String())
	server.set(
		mcpTool("search_notes", "Search notes and tags", &mcp.ToolAnnotations{ReadOnlyHint: true}),
		mcpV1Tools()[1],
		mcpTool("export_notes", "Export notes", nil),
	)
	second := f.refresh(t, "org-a", created.ID)
	require.True(t, second.tool(t, "search_notes").NeedsReview, "a changed definition waits for review")
	require.Equal(t, "auto", second.tool(t, "search_notes").Policy, "its policy is untouched")
	require.Equal(t, "Search notes and tags", second.tool(t, "search_notes").Description)
	require.Equal(t, "ask", second.tool(t, "export_notes").Policy)
	require.True(t, second.tool(t, "add_note").Missing)
	require.False(t, second.tool(t, "delete_note").NeedsReview)
	require.Equal(t, 3, second.ToolCount, "a missing tool is not counted")
	require.ElementsMatch(t, []string{"tool.discovered", "tool.discovered", "tool.discovered", "tool.changed", "tool.discovered", "tool.missing"}, f.toolActions(t, "org-a"))

	// GET shows the same flags.
	read := f.detail(t, "org-a", created.ID)
	require.True(t, read.tool(t, "search_notes").NeedsReview)
	require.True(t, read.tool(t, "add_note").Missing)

	// Reviewing clears the flag and is audited; a repeat is a no-op.
	reviewed := f.patch(t, "org-a", mcpToolsPath+search.ID, map[string]any{"reviewed": true})
	require.Equal(t, http.StatusOK, reviewed.Code, reviewed.Body.String())
	require.False(t, decodeData[mcpToolView](t, reviewed).NeedsReview)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.reviewed' AND target_id = $1`, search.ID))
	f.patch(t, "org-a", mcpToolsPath+search.ID, map[string]any{"reviewed": true})
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.reviewed' AND target_id = $1`, search.ID))

	// Any policy change clears a pending review as well.
	server.set(mcpTool("search_notes", "Search everything", &mcp.ToolAnnotations{ReadOnlyHint: true}), mcpV1Tools()[1], mcpTool("export_notes", "Export notes", nil))
	require.True(t, f.refresh(t, "org-a", created.ID).tool(t, "search_notes").NeedsReview)
	asked := decodeData[mcpToolView](t, f.patch(t, "org-a", mcpToolsPath+search.ID, map[string]any{"policy": "ask"}))
	require.False(t, asked.NeedsReview)
	require.Equal(t, "ask", asked.Policy)
	require.Equal(t, "mcp_notes_search_notes", asked.ModelName)

	// A tool of an MCP server is never public (R14); reviewed:false is refused.
	require.Equal(t, http.StatusBadRequest, f.patch(t, "org-a", mcpToolsPath+search.ID, map[string]any{"public": true}).Code)
	require.Equal(t, http.StatusBadRequest, f.patch(t, "org-a", mcpToolsPath+search.ID, map[string]any{"reviewed": false}).Code)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1 AND public`, created.SourceID))
}

func TestMCPToolSync_ForeignOrgGetsNotFoundEverywhere(t *testing.T) {
	server := newMCPToolServer(t)
	f := newMCPFixture(t, server.host())
	server.set(mcpV1Tools()...)
	created := f.create(t, "org-a", mcpBody(mcpSlugNotes, server.mcpURL()))
	detail := f.refresh(t, "org-a", created.ID)
	tool := detail.tool(t, "search_notes")
	before := f.countRows(t, `SELECT count(*) FROM audit_events WHERE tenant_id = $1`, f.orgs["org-a"])

	for name, res := range map[string]*httptest.ResponseRecorder{
		"test":    f.post(t, "org-b", mcpListPath+"/"+created.ID+"/test", nil),
		"refresh": f.post(t, "org-b", mcpListPath+"/"+created.ID+"/refresh", nil),
		"get":     f.get(t, "org-b", mcpListPath+"/"+created.ID),
	} {
		require.Equal(t, http.StatusNotFound, res.Code, name)
		requireErrorCode(t, res, "MCP_SERVER_NOT_FOUND")
	}
	res := f.patch(t, "org-b", mcpToolsPath+tool.ID, map[string]any{"policy": "off"})
	require.Equal(t, http.StatusNotFound, res.Code)
	requireErrorCode(t, res, "TOOL_NOT_FOUND")

	require.Equal(t, "auto", f.detail(t, "org-a", created.ID).tool(t, "search_notes").Policy)
	require.Equal(t, before, f.countRows(t, `SELECT count(*) FROM audit_events WHERE tenant_id = $1`, f.orgs["org-a"]))
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM tools t JOIN tool_sources s ON s.id = t.source_id WHERE s.tenant_id = $1`, f.orgs["org-b"]))
}

func TestMCPToolSync_FailuresRecordStatusAndLeaveToolsAlone(t *testing.T) {
	server := newMCPToolServer(t)
	server.requireKey = true
	f := newMCPFixture(t, server.host())
	server.set(mcpV1Tools()...)
	body := mcpBody(mcpSlugNotes, server.mcpURL())
	body["authKind"], body["headerName"] = "header", mcpHeaderField
	created := f.create(t, "org-a", body)

	// No secret stored yet: core cannot even build the header.
	require.Equal(t, mcpTestView{ErrorCode: "MCP_AUTH_REQUIRED"}, f.probe(t, "org-a", created.ID))
	status, code, _ := f.serverStatus(t, created.ID)
	require.Equal(t, []string{"auth_required", "MCP_AUTH_REQUIRED"}, []string{status, code})

	// A wrong key: the server answers 401.
	require.Equal(t, http.StatusNoContent, f.put(t, "org-a", mcpListPath+"/"+created.ID+"/secret", map[string]any{"value": "wrong-key"}).Code)
	require.Equal(t, mcpTestView{ErrorCode: "MCP_AUTH_REQUIRED"}, f.probe(t, "org-a", created.ID))
	res := f.post(t, "org-a", mcpListPath+"/"+created.ID+"/refresh", nil)
	require.Equal(t, http.StatusConflict, res.Code)
	requireErrorCode(t, res, "MCP_AUTH_REQUIRED")

	// The right key through the vault.
	require.Equal(t, http.StatusNoContent, f.put(t, "org-a", mcpListPath+"/"+created.ID+"/secret", map[string]any{"value": mcpGoodKey}).Code)
	require.Equal(t, mcpTestView{OK: true, ToolCount: 3}, f.probe(t, "org-a", created.ID))
	require.Len(t, f.refresh(t, "org-a", created.ID).Tools, 3)
	status, code, _ = f.serverStatus(t, created.ID)
	require.Equal(t, []string{"ok", ""}, []string{status, code})

	// The server goes away: unreachable, and the stored tools stay as they were.
	server.Close()
	require.Equal(t, mcpTestView{ErrorCode: "MCP_UNAVAILABLE"}, f.probe(t, "org-a", created.ID))
	res = f.post(t, "org-a", mcpListPath+"/"+created.ID+"/refresh", nil)
	require.Equal(t, http.StatusBadGateway, res.Code)
	requireErrorCode(t, res, "MCP_UNAVAILABLE")
	status, code, _ = f.serverStatus(t, created.ID)
	require.Equal(t, []string{"unreachable", "MCP_UNAVAILABLE"}, []string{status, code})
	require.Equal(t, 3, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1 AND NOT missing`, created.SourceID))
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.missing'`), "an outage does not mark tools missing")
}

func TestMCPToolSync_RefusesADestinationOutsideTheAllowlist(t *testing.T) {
	server := newMCPToolServer(t)
	f := newMCPFixture(t) // the test server is not allowlisted
	server.set(mcpV1Tools()...)
	parsed, err := url.Parse(server.mcpURL())
	require.NoError(t, err)
	// A row that predates a narrowed allowlist: the guard at call time refuses it even though Create once accepted it.
	created := f.create(t, "org-a", mcpBody("legacy", mcpPublicURL))
	_, err = f.pool.Exec(t.Context(), `UPDATE mcp_servers SET url = $2 WHERE id = $1`, created.ID, parsed.String())
	require.NoError(t, err)

	require.Equal(t, mcpTestView{ErrorCode: "MCP_DESTINATION_REJECTED"}, f.probe(t, "org-a", created.ID))
	status, code, _ := f.serverStatus(t, created.ID)
	require.Equal(t, []string{"error", "MCP_DESTINATION_REJECTED"}, []string{status, code})
}
