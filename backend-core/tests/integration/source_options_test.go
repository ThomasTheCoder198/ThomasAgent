package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composiorepo "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/repository"
	appdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	apprepo "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

type sourceOptionsResult struct {
	Data []appdto.SourceOptionResponse `json:"data"`
	Meta struct {
		Page   httpx.PageInfo              `json:"page"`
		Counts appdto.SourceCountsResponse `json:"counts"`
	} `json:"meta"`
}

func TestSourceOptions_PagingSearchScopesCountsAndTenantIsolation(t *testing.T) {
	t.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	f := newMCPFixture(t)
	agent := f.seedAgent(t, "org-a")
	path := "/agents/" + agent + "/source-options"
	query := func(org, params string) sourceOptionsResult {
		res := f.get(t, org, path+"?limit=10&"+params)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var result sourceOptionsResult
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
		return result
	}
	sources := make([]mcpServerView, 0, 123)
	for i := range 123 {
		body := mcpBody(fmt.Sprintf("paged%03d", i), mcpPublicURL)
		body["name"] = fmt.Sprintf("Server %03d", i/2) // equal names exercise the id tiebreaker
		sources = append(sources, f.create(t, "org-a", body))
	}
	f.create(t, "org-b", mcpBody("foreign", mcpPublicURL))
	// Seed definitions directly: this endpoint must never connect to the unchecked test URLs.
	repo := apprepo.NewToolRepo()
	for i, flags := range []struct {
		policy          appmodel.Policy
		review, missing bool
	}{
		{appmodel.PolicyAuto, false, false}, {appmodel.PolicyAsk, true, false}, {appmodel.PolicyOff, false, false}, {appmodel.PolicyAuto, false, true}, {appmodel.PolicyAuto, true, true},
	} {
		_, err := repo.UpsertExternal(f.orgContext(t, "org-a"), f.pool, appmodel.ExternalToolRow{Tool: appmodel.Tool{ID: uuid.New(), SourceID: uuid.MustParse(sources[0].SourceID), Name: fmt.Sprintf("tool%d", i), Policy: flags.policy, NeedsReview: flags.review, Missing: flags.missing, Fingerprint: fmt.Sprintf("hash%d", i)}, InputSchema: json.RawMessage(`{"type":"object"}`)})
		require.NoError(t, err)
	}
	_, err := f.pool.Exec(t.Context(), `UPDATE mcp_servers SET status='ok' WHERE tenant_id=$1 AND id<>$2`, f.orgs["org-a"], sources[0].ID)
	require.NoError(t, err)
	enabled := []string{sources[0].SourceID, sources[1].SourceID}
	require.Equal(t, http.StatusOK, f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": enabled}).Code)
	first := query("org-a", "kind=mcp")
	require.Len(t, first.Data, 10)
	require.NotNil(t, first.Meta.Page.Cursor)
	require.Equal(t, appdto.SourceCountsResponse{All: 123, Enabled: 2, Attention: 1}, first.Meta.Counts)
	found := map[uuid.UUID]bool{}
	current := first
	for {
		for _, row := range current.Data {
			require.False(t, found[row.SourceID])
			found[row.SourceID] = true
		}
		if current.Meta.Page.Cursor == nil {
			break
		}
		current = query("org-a", "kind=mcp&cursor="+url.QueryEscape(*current.Meta.Page.Cursor))
	}
	require.Len(t, found, 123)
	matched := query("org-a", "kind=mcp&q=PAGED12")
	require.Len(t, matched.Data, 3)
	require.Equal(t, 3, matched.Meta.Counts.All)
	scoped := query("org-a", "kind=mcp&scope=enabled")
	require.Len(t, scoped.Data, 2)
	require.Equal(t, 123, scoped.Meta.Counts.All)
	attention := query("org-a", "kind=mcp&scope=attention")
	require.Len(t, attention.Data, 1)
	require.Equal(t, 1, attention.Data[0].ToolCount)
	require.Equal(t, 1, attention.Data[0].ReviewCount)
	preview := decodeData[appdto.ToolSourcesPreviewResponse](t, f.post(t, "org-a", sourcesPath(agent)+"/preview", map[string]any{"sourceIds": enabled}))
	stored := decodeData[agentToolSources](t, f.get(t, "org-a", sourcesPath(agent)))
	require.Equal(t, customAppKBTools+attention.Data[0].ToolCount, preview.ToolCount)
	require.Equal(t, stored.ToolCount, preview.ToolCount)
	require.Equal(t, http.StatusNotFound, f.get(t, "org-b", path+"?kind=mcp").Code)
	require.Equal(t, http.StatusBadRequest, f.get(t, "org-a", path+"?kind=invalid").Code)
	require.Equal(t, http.StatusBadRequest, f.get(t, "org-a", path+"?kind=mcp&scope=draft").Code)
	require.Equal(t, http.StatusBadRequest, f.get(t, "org-a", path+"?kind=mcp&cursor=bad").Code)
	require.Empty(t, query("org-a", "kind=mcp&q=%25").Data, "percent is literal search text")
	// Active, inactive, deleted and foreign Apps use the same eligibility as PUT.
	manifest := func(slug string, tools ...string) string {
		return strings.ReplaceAll(appManifest(slug, "1.0.0", tools...), "http://"+customAppSampleHost, "https://apps.example.com")
	}
	active := f.upload(t, "org-a", manifest("active", "live", "disabled"))
	inactive := f.upload(t, "org-a", manifest("inactive", "old"))
	deleted := f.upload(t, "org-a", manifest("deleted", "gone"))
	f.upload(t, "org-b", manifest("foreign", "foreign"))
	_, err = f.pool.Exec(t.Context(), `UPDATE apps SET active_version_id=NULL WHERE id=$1`, inactive.App.ID)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, f.patch(t, "org-a", "/tools/"+active.toolID("disabled"), map[string]any{"policy": "off"}).Code)
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", "/apps/"+deleted.App.ID).Code)
	apps := query("org-a", "kind=app")
	require.Len(t, apps.Data, 2)
	require.Equal(t, 1, apps.Data[0].ToolCount)
	require.True(t, *apps.Data[0].HasActiveVersion)
	require.Equal(t, appdto.SourceCountsResponse{All: 2, Attention: 1}, apps.Meta.Counts)
	require.Len(t, query("org-a", "kind=app&scope=attention").Data, 1)
	require.Empty(t, query("org-a", "kind=composio").Data)
	connectionID, err := repo.InsertSource(f.orgContext(t, "org-a"), f.pool, string(appmodel.SourceKindComposio))
	require.NoError(t, err)
	err = composiorepo.NewComposioRepo().Insert(f.orgContext(t, "org-a"), f.pool, composiomodel.Connection{SourceID: connectionID, Status: composiomodel.StatusUnavailable})
	require.NoError(t, err)
	_, err = repo.UpsertExternal(f.orgContext(t, "org-a"), f.pool, appmodel.ExternalToolRow{Tool: appmodel.Tool{ID: uuid.New(), SourceID: connectionID, Name: "COMPOSIO_SEARCH_TOOLS", Policy: appmodel.PolicyAuto, Fingerprint: "composio-live"}, InputSchema: json.RawMessage(`{"type":"object"}`)})
	require.NoError(t, err)
	connection := query("org-a", "kind=composio&scope=attention")
	require.Len(t, connection.Data, 1)
	require.Equal(t, "unavailable", connection.Data[0].Status)
	require.Equal(t, 1, connection.Data[0].ToolCount)
	require.Nil(t, connection.Data[0].HasActiveVersion)
	allKinds := []string{sources[0].SourceID, active.SourceID, connectionID.String()}
	over := f.post(t, "org-a", sourcesPath(agent)+"/preview", map[string]any{"sourceIds": allKinds})
	require.Equal(t, http.StatusOK, over.Code, over.Body.String())
	require.Equal(t, customAppKBTools+3, decodeData[appdto.ToolSourcesPreviewResponse](t, over).ToolCount)
	refused := f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": allKinds})
	require.Equal(t, http.StatusBadRequest, refused.Code, refused.Body.String())
	require.Contains(t, refused.Body.String(), "TOO_MANY_TOOLS")
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+sources[0].ID).Code)
	require.Equal(t, 122, query("org-a", "kind=mcp").Meta.Counts.All)
	for i, name := range []string{"Khách hàng", "Đồng bộ", "Plain", `Khách%_\ hàng`} {
		body := mcpBody(fmt.Sprintf("accent%d", i), mcpPublicURL)
		body["name"] = name
		f.create(t, "org-a", body)
	}
	for _, tc := range []struct {
		q, name string
		count   int
	}{
		{"khach", "", 2}, {"KHÁCH", "", 2}, {"dong bo", "Đồng bộ", 1},
		{"DONG", "Đồng bộ", 1}, {"ĐỒNG", "Đồng bộ", 1},
		{`khach%_\`, `Khách%_\ hàng`, 1}, {"accent2", "Plain", 1},
	} {
		t.Run(tc.q, func(t *testing.T) {
			result := query("org-a", "kind=mcp&q="+url.QueryEscape(tc.q))
			require.Len(t, result.Data, tc.count)
			require.Equal(t, tc.count, result.Meta.Counts.All)
			if tc.name != "" {
				require.Equal(t, tc.name, result.Data[0].Name)
			}
		})
	}
	_, err = f.pool.Exec(t.Context(), `UPDATE apps SET name='Khách hàng' WHERE id=$1`, active.App.ID)
	require.NoError(t, err)
	require.Len(t, query("org-a", "kind=app&q=KHACH").Data, 1)
	// The testcontainer's official Postgres image must ship the extension and an indexable wrapper.
	var folded string
	var volatility string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT public.f_unaccent_fold('ĐỒNG bộ Khách'), provolatile::text FROM pg_proc WHERE oid='public.f_unaccent_fold(text)'::regprocedure`).Scan(&folded, &volatility))
	require.Equal(t, "dong bo khach", folded)
	require.Equal(t, "i", volatility)
}
