package integration

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

// offeredNames is what the chat toolset builder would be handed for the Agent right now (model name by server tool name).
func (f *mcpFixture) offeredNames(t *testing.T, org, agentID string) map[string]string {
	t.Helper()
	tools, err := f.service.OfferedExternalTools(f.orgContext(t, org), uuid.MustParse(agentID))
	require.NoError(t, err)
	out := map[string]string{}
	for _, tool := range tools {
		out[tool.Name] = tool.ModelName
		require.Equal(t, "notes", tool.ServerSlug)
		require.NotEmpty(t, tool.InputSchema, "the stored schema is what the model is shown")
		require.NotEmpty(t, tool.Description)
	}
	return out
}

func (f *mcpFixture) agentToolCount(t *testing.T, org, agentID string) int {
	t.Helper()
	return decodeData[agentToolSources](t, f.get(t, org, sourcesPath(agentID))).ToolCount
}

// Only a tool the operator may still rely on is offered: not off (R5), not changed since the operator last saw it
// (R6 needs_review), and still listed by the server (missing). Each filter also leaves the Agent's tool count. The
// fixture's cap is 6 with 4 KB tools, so the server lists two tools at a time.
func TestMCPOfferedTools_OnlyReviewedLiveListedTools(t *testing.T) {
	server := newMCPToolServer(t)
	f := newMCPFixture(t, server.host())
	search, deleteNote, addNote := mcpV1Tools()[0], mcpV1Tools()[1], mcpV1Tools()[2]
	server.set(search, deleteNote)
	created := f.create(t, "org-a", mcpBody(mcpSlugNotes, server.mcpURL()))
	detail := f.refresh(t, "org-a", created.ID)
	agent := f.seedAgent(t, "org-a")
	require.Equal(t, http.StatusOK, f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{created.SourceID}}).Code)

	require.Equal(t, map[string]string{"search_notes": "mcp_notes_search_notes", "delete_note": "mcp_notes_delete_note"}, f.offeredNames(t, "org-a", agent))
	require.Equal(t, customAppKBTools+2, f.agentToolCount(t, "org-a", agent))

	// off: the operator turned delete_note off.
	off := f.patch(t, "org-a", mcpToolsPath+detail.tool(t, "delete_note").ID, map[string]any{"policy": "off"})
	require.Equal(t, http.StatusOK, off.Code, off.Body.String())
	require.Equal(t, map[string]string{"search_notes": "mcp_notes_search_notes"}, f.offeredNames(t, "org-a", agent))

	// needs_review: the server changes search_notes and adds add_note, which is offered as a new tool.
	changed := mcpTool("search_notes", "Search notes and tags", &mcp.ToolAnnotations{ReadOnlyHint: true})
	server.set(changed, deleteNote, addNote)
	withReview := f.refresh(t, "org-a", created.ID)
	require.True(t, withReview.tool(t, "search_notes").NeedsReview)
	require.Equal(t, map[string]string{"add_note": "mcp_notes_add_note"}, f.offeredNames(t, "org-a", agent), "the changed tool is withheld, the new one offered")

	// missing: the server stops listing add_note.
	server.set(changed, deleteNote)
	refreshed := f.refresh(t, "org-a", created.ID)
	require.True(t, refreshed.tool(t, "add_note").Missing)
	require.Empty(t, f.offeredNames(t, "org-a", agent), "a changed tool, a missing tool and an off tool are all withheld")
	require.Equal(t, customAppKBTools, f.agentToolCount(t, "org-a", agent), "and not counted toward the cap (R18)")

	// Reviewing the changed tool offers it again.
	reviewed := f.patch(t, "org-a", mcpToolsPath+refreshed.tool(t, "search_notes").ID, map[string]any{"reviewed": true})
	require.Equal(t, http.StatusOK, reviewed.Code, reviewed.Body.String())
	require.Equal(t, map[string]string{"search_notes": "mcp_notes_search_notes"}, f.offeredNames(t, "org-a", agent))
}

// A deleted server leaves every Agent, and another org sees nothing of an Agent that is not its own.
func TestMCPOfferedTools_DeletedServerAndTenantIsolation(t *testing.T) {
	server := newMCPToolServer(t)
	f := newMCPFixture(t, server.host())
	server.set(mcpV1Tools()[:2]...)
	created := f.create(t, "org-a", mcpBody(mcpSlugNotes, server.mcpURL()))
	f.refresh(t, "org-a", created.ID)
	agent := f.seedAgent(t, "org-a")
	require.Equal(t, http.StatusOK, f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{created.SourceID}}).Code)
	require.Len(t, f.offeredNames(t, "org-a", agent), 2)

	foreign, err := f.service.OfferedExternalTools(f.orgContext(t, "org-b"), uuid.MustParse(agent))
	require.NoError(t, err)
	require.Empty(t, foreign, "org B cannot read org A's offered tools by Agent id")

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+created.ID).Code)
	require.Empty(t, f.offeredNames(t, "org-a", agent))
}

// An enabled source whose server row is soft-deleted offers nothing even if the Agent link survived (liveness is in the
// query, not only in the delete cleanup).
func TestMCPOfferedTools_SoftDeletedServerOffersNothing(t *testing.T) {
	server := newMCPToolServer(t)
	f := newMCPFixture(t, server.host())
	server.set(mcpV1Tools()[:2]...)
	created := f.create(t, "org-a", mcpBody(mcpSlugNotes, server.mcpURL()))
	f.refresh(t, "org-a", created.ID)
	agent := f.seedAgent(t, "org-a")
	require.Equal(t, http.StatusOK, f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{created.SourceID}}).Code)

	_, err := f.pool.Exec(t.Context(), `UPDATE mcp_servers SET deleted_at = now() WHERE id = $1`, created.ID)
	require.NoError(t, err)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM agent_tool_sources WHERE source_id = $1`, created.SourceID), "the link survived")
	require.Empty(t, f.offeredNames(t, "org-a", agent))
}
