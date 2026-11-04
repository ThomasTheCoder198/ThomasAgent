package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func walkCollection(t *testing.T, get func(string) *httptest.ResponseRecorder, path string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	cursor := ""
	seen := map[string]bool{}
	for attempt := 0; attempt < 20; attempt++ {
		separator := "?"
		if parsed, err := url.Parse(path); err == nil && parsed.RawQuery != "" {
			separator = "&"
		}
		request := path + separator + "limit=2"
		if cursor != "" {
			request += "&cursor=" + url.QueryEscape(cursor)
		}
		response := get(request)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var page struct {
			Data []map[string]any `json:"data"`
			Meta struct {
				Page struct {
					Cursor *string `json:"cursor"`
					Limit  int     `json:"limit"`
				} `json:"page"`
			} `json:"meta"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
		require.LessOrEqual(t, len(page.Data), 2)
		require.Equal(t, 2, page.Meta.Page.Limit)
		rows = append(rows, page.Data...)
		if page.Meta.Page.Cursor == nil {
			return rows
		}
		cursor = *page.Meta.Page.Cursor
		require.False(t, seen[cursor], "cursor must progress")
		seen[cursor] = true
	}
	t.Fatal("collection did not end")
	return nil
}

func TestCollectionHTTP_ToolsVersionsSourcesAndTenantIsolation(t *testing.T) {
	f := newCustomAppFixture(t)
	var app appDetail
	for index := 0; index < 5; index++ {
		app = f.upload(t, "org-a", appManifest("pagedapp", fmt.Sprintf("1.0.%d", index), "alpha", "bravo", "charlie", "delta", "echo"))
	}
	get := func(path string) *httptest.ResponseRecorder { return f.get(t, "org-a", path) }
	for _, collection := range []string{"tools", "versions"} {
		path := "/apps/" + app.App.ID + "/" + collection
		rows := walkCollection(t, get, path)
		require.Len(t, rows, 5)
		ids := map[any]bool{}
		for _, row := range rows {
			require.False(t, ids[row["id"]])
			ids[row["id"]] = true
		}
		require.Equal(t, http.StatusBadRequest, get(path+"?cursor=!!!").Code)
		require.Equal(t, http.StatusBadRequest, get(path+"?limit=0").Code)
		require.Equal(t, http.StatusNotFound, f.get(t, "org-b", path).Code)
	}
	metadata := decodeData[map[string]any](t, get("/apps/"+app.App.ID))
	require.NotContains(t, metadata, "tools")
	require.NotContains(t, metadata, "versions")
	server, source := uuid.New(), uuid.New()
	_, err := f.pool.Exec(t.Context(), `INSERT INTO tool_sources(id,tenant_id,kind) VALUES ($1,$2,'mcp')`, source, f.orgs["org-a"])
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), `INSERT INTO mcp_servers(id,tenant_id,source_id,slug,name,url,transport,auth_kind) VALUES ($1,$2,$3,'pagedmcp','Paged MCP','http://invalid.example','streamable_http','none')`, server, f.orgs["org-a"], source)
	require.NoError(t, err)
	composioSource := uuid.New()
	_, err = f.pool.Exec(t.Context(), `INSERT INTO tool_sources(id,tenant_id,kind) VALUES ($1,$2,'composio')`, composioSource, f.orgs["org-a"])
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), `INSERT INTO composio_connections(tenant_id,source_id,status) VALUES ($1,$2,'unknown')`, f.orgs["org-a"], composioSource)
	require.NoError(t, err)
	for _, sourceID := range []uuid.UUID{source, composioSource} {
		for index := 0; index < 5; index++ {
			_, err = f.pool.Exec(t.Context(), `INSERT INTO tools(id,tenant_id,source_id,name,policy,fingerprint,description,input_schema) VALUES ($1,$2,$3,$4,'auto','fixture','Tool','{}')`, uuid.New(), f.orgs["org-a"], sourceID, fmt.Sprintf("tool_%d", index))
			require.NoError(t, err)
		}
	}
	for _, path := range []string{"/mcp-servers/" + server.String() + "/tools", "/composio/tools"} {
		require.Len(t, walkCollection(t, get, path), 5)
		require.Equal(t, http.StatusBadRequest, get(path+"?cursor=!!!").Code)
		require.Equal(t, http.StatusBadRequest, get(path+"?limit=0").Code)
	}
	require.Equal(t, http.StatusNotFound, f.get(t, "org-b", "/mcp-servers/"+server.String()+"/tools").Code)
	require.Empty(t, decodeData[[]any](t, f.get(t, "org-b", "/composio/tools")))
	_, err = f.pool.Exec(t.Context(), `UPDATE tools SET policy='off' WHERE tenant_id=$1`, f.orgs["org-a"])
	require.NoError(t, err)
	agent := f.seedAgent(t, "org-a")
	ids := []string{app.SourceID, source.String(), composioSource.String()}
	for index := 0; index < 2; index++ {
		extra := f.upload(t, "org-a", appManifest(fmt.Sprintf("extra%d", index), "1.0.0", "one"))
		ids = append(ids, extra.SourceID)
	}
	response := f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": ids})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var selected []string
	cursor := ""
	for attempt := 0; attempt < 5; attempt++ {
		response = get(sourcesPath(agent) + "?limit=2&cursor=" + url.QueryEscape(cursor))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var page struct {
			Data agentToolSources `json:"data"`
			Meta struct {
				Page struct {
					Cursor *string `json:"cursor"`
				} `json:"page"`
			} `json:"meta"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
		require.LessOrEqual(t, len(page.Data.SourceIDs), 2)
		selected = append(selected, page.Data.SourceIDs...)
		if page.Meta.Page.Cursor == nil {
			break
		}
		cursor = *page.Meta.Page.Cursor
	}
	require.ElementsMatch(t, ids, selected)
	require.Equal(t, http.StatusBadRequest, get(sourcesPath(agent)+"?cursor=!!!").Code)
	require.Equal(t, http.StatusNotFound, f.get(t, "org-b", sourcesPath(agent)).Code)
}

func TestConversationHTTP_MessagePagesAreNewestFirstAndOwned(t *testing.T) {
	f := newChatAPIFixture(t)
	agent, conversation := uuid.New(), uuid.New()
	_, err := f.llm.pool.Exec(t.Context(), `INSERT INTO agents(id,tenant_id,name,kb_id) VALUES ($1,'org-a','Messages',$2)`, agent, uuid.New())
	require.NoError(t, err)
	ctx := conversationContext("org-a", f.user)
	_, _, err = f.store.EnsureConversation(ctx, conversation, agent, f.user)
	require.NoError(t, err)
	for index := 0; index < 5; index++ {
		appendUserMessage(t, f.llm.pool, ctx, conversation, userText(fmt.Sprintf("message-%d", index), "Text"))
	}
	path := "/api/v1/orgs/org-a/conversations/" + conversation.String() + "/messages"
	get := func(path string) *httptest.ResponseRecorder { return send(f.router, http.MethodGet, path, "", nil) }
	rows := walkCollection(t, get, path)
	require.Len(t, rows, 5)
	for index, row := range rows {
		require.Equal(t, fmt.Sprintf("message-%d", 4-index), row["id"])
	}
	require.Equal(t, http.StatusBadRequest, get(path+"?cursor=!!!").Code)
	require.Equal(t, http.StatusBadRequest, get(path+"?limit=0").Code)
	require.Equal(t, http.StatusNotFound, get("/api/v1/orgs/org-b/conversations/"+conversation.String()+"/messages").Code)
	preview := decodeData[map[string]any](t, get("/api/v1/orgs/org-a/conversations/"+conversation.String()))
	require.Len(t, preview["messages"], 2)
}
