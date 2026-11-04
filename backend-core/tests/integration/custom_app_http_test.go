package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCustomAppHTTP_UploadListGetActivateDelete(t *testing.T) {
	f := newCustomAppFixture(t) // org-a and org-b ready, session + CSRF, routes wired like routes.go
	res := f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")})
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	app := f.readAppDetail(t, res)
	require.Equal(t, app.App.ID, app.Audience)

	res = f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")})
	require.Equal(t, http.StatusOK, res.Code, "idempotent re-upload")

	res = f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifestWith("1.0.0", "readOnly: true")})
	require.Equal(t, http.StatusConflict, res.Code)
	requireErrorCode(t, res, "APP_VERSION_EXISTS")

	res = f.post(t, "org-a", "/apps", map[string]any{"manifest": "schemaVersion: 1\nid: x\n"})
	require.Equal(t, http.StatusBadRequest, res.Code)
	requireErrorCode(t, res, "VALIDATION_FAILED")

	v2 := f.readAppDetail(t, f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.1.0")}))
	res = f.post(t, "org-a", "/apps/"+app.App.ID+"/versions/"+v2.versionID("1.1.0")+"/activate", nil)
	require.Equal(t, http.StatusOK, res.Code)

	res = f.delete(t, "org-a", "/apps/"+app.App.ID)
	require.Equal(t, http.StatusNoContent, res.Code)
	require.Equal(t, http.StatusNotFound, f.get(t, "org-a", "/apps/"+app.App.ID).Code)
	require.Equal(t, 0, f.countRows(t, "SELECT count(*) FROM agent_tool_sources"))
}

func TestCustomAppHTTP_UnsafeMethodsNeedCSRF(t *testing.T) {
	f := newCustomAppFixture(t)
	res := f.postWithoutCSRF(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")})
	requireErrorCode(t, res, "AUTH_CSRF_INVALID")
}

// --- 3a.1-5: tool settings, per-Agent enablement and tool-call history ---

func (a appDetail) toolID(name string) string {
	for _, tool := range a.Tools {
		if tool.Name == name {
			return tool.ID
		}
	}
	return ""
}

// appManifest is a closed manifest for slug with the named tools (not readOnly, so they start at ask); its baseUrl
// is the dev-allowlisted sample host.
func appManifest(slug, version string, tools ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "schemaVersion: 1\nid: %s\nname: %s\nversion: %s\nservice: {baseUrl: \"http://%s\"}\ntools:\n", slug, slug, version, customAppSampleHost)
	for _, name := range tools {
		fmt.Fprintf(&b, "  - name: %s\n    description: Tool %s\n    route: /tools/%s\n    inputSchema:\n      type: object\n      additionalProperties: false\n", name, name, name)
	}
	return b.String()
}

func (f *customAppFixture) upload(t *testing.T, org, manifest string) appDetail {
	t.Helper()
	res := f.post(t, org, "/apps", map[string]any{"manifest": manifest})
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, res.Code, res.Body.String())
	return f.readAppDetail(t, res)
}

func (f *customAppFixture) seedAgent(t *testing.T, org string) string {
	t.Helper()
	id := uuid.NewString()
	_, err := f.pool.Exec(t.Context(), `INSERT INTO agents (id, tenant_id, name, kb_id) VALUES ($1, $2, $3, $4)`, id, f.orgs[org], "agent-"+id, uuid.New())
	require.NoError(t, err)
	return id
}

// seedToolCall writes the audit row a tool call leaves (R20) with the metadata the history reads.
func (f *customAppFixture) seedToolCall(t *testing.T, org string, at time.Time, tool string, meta map[string]any) {
	t.Helper()
	raw, err := json.Marshal(meta)
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), `INSERT INTO audit_events (tenant_id, actor, action, target_type, target_id, metadata, created_at)
		VALUES ($1, 'agent:test', 'tool.call', 'tool', $2, $3::jsonb, $4)`, f.orgs[org], tool, raw, at)
	require.NoError(t, err)
}

type agentToolSources struct {
	SourceIDs []string `json:"sourceIds"`
	ToolCount int      `json:"toolCount"`
	MaxTools  int      `json:"maxTools"`
}

func sourcesPath(agentID string) string { return "/agents/" + agentID + "/tool-sources" }

func TestCustomAppHTTP_ToolPolicyAndPublicOverHTTP(t *testing.T) {
	f := newCustomAppFixture(t)
	app := f.upload(t, "org-a", sampleManifest("1.0.0"))
	note, echo := app.toolID("create_note"), app.toolID("echo_time")

	res := f.patch(t, "org-a", "/tools/"+note, map[string]any{"policy": "off"})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	updated := decodeData[struct {
		Policy    string `json:"policy"`
		ModelName string `json:"modelName"`
	}](t, res)
	require.Equal(t, "off", updated.Policy)
	require.Equal(t, "app_sample_create_note", updated.ModelName)
	require.Equal(t, "off", storedToolPolicies(t, f, app.App.ID)["create_note"])
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.policy.changed' AND target_id = $1
		AND metadata->>'from' = 'ask' AND metadata->>'to' = 'off' AND metadata->>'reason' = 'operator'`, note))

	res = f.patch(t, "org-a", "/tools/"+note, map[string]any{"public": true})
	require.Equal(t, http.StatusBadRequest, res.Code, "the manifest does not make create_note public")
	require.Equal(t, "public", firstField(t, res)["field"])
	require.Equal(t, "NOT_PUBLIC_IN_MANIFEST", firstField(t, res)["code"])

	res = f.patch(t, "org-a", "/tools/"+echo, map[string]any{"public": true})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM tools WHERE id = $1 AND public`, echo))

	for name, body := range map[string]map[string]any{
		"no field":        {},
		"unknown policy":  {"policy": "sometimes"},
		"unknown field":   {"policy": "ask", "name": "x"},
		"policy not text": {"policy": 3},
	} {
		res = f.patch(t, "org-a", "/tools/"+note, body)
		require.Equal(t, http.StatusBadRequest, res.Code, name)
		requireErrorCode(t, res, "VALIDATION_FAILED")
	}
	res = f.patch(t, "org-a", "/tools/"+note, map[string]any{})
	require.Equal(t, "body", firstField(t, res)["field"])
	require.Equal(t, "REQUIRED", firstField(t, res)["code"])

	require.Equal(t, http.StatusNotFound, f.patch(t, "org-a", "/tools/not-a-uuid", map[string]any{"policy": "ask"}).Code)
	res = f.patch(t, "org-a", "/tools/"+uuid.NewString(), map[string]any{"policy": "ask"})
	require.Equal(t, http.StatusNotFound, res.Code)
	requireErrorCode(t, res, "TOOL_NOT_FOUND")
	res = f.do(http.MethodPatch, "org-a", "/tools/"+note, map[string]any{"policy": "ask"}, map[string]string{"Cookie": f.headers["Cookie"]})
	requireErrorCode(t, res, "AUTH_CSRF_INVALID")

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", appPath(app)).Code)
	res = f.patch(t, "org-a", "/tools/"+note, map[string]any{"policy": "ask"})
	require.Equal(t, http.StatusNotFound, res.Code, "a deleted app's tool cannot be changed")
	requireErrorCode(t, res, "TOOL_NOT_FOUND")
}

// firstField is the first entry of details.fields of a VALIDATION_FAILED response.
func firstField(t *testing.T, res *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	details, ok := errorOf(t, res)["details"].(map[string]any)
	require.True(t, ok, res.Body.String())
	fields, ok := details["fields"].([]any)
	require.True(t, ok && len(fields) > 0, res.Body.String())
	return fields[0].(map[string]any)
}

func TestCustomAppHTTP_AgentToolSources(t *testing.T) {
	f := newCustomAppFixture(t)
	sample := f.upload(t, "org-a", sampleManifest("1.0.0"))
	other := f.upload(t, "org-a", appManifest("other", "1.0.0", "ping"))
	foreign := f.upload(t, "org-b", sampleManifest("1.0.0"))
	agent, foreignAgent := f.seedAgent(t, "org-a"), f.seedAgent(t, "org-b")

	res := f.get(t, "org-a", sourcesPath(agent))
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, agentToolSources{SourceIDs: []string{}, ToolCount: customAppKBTools, MaxTools: customAppMaxTools}, decodeData[agentToolSources](t, res), "an App is enabled for no Agent by default")

	res = f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{sample.SourceID}})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, agentToolSources{SourceIDs: []string{sample.SourceID}, ToolCount: customAppKBTools + 2, MaxTools: customAppMaxTools}, decodeData[agentToolSources](t, res))
	require.Equal(t, decodeData[agentToolSources](t, f.get(t, "org-a", sourcesPath(agent))), decodeData[agentToolSources](t, res), "GET reads back what PUT stored")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM agent_tool_sources WHERE agent_id = $1 AND source_id = $2`, agent, sample.SourceID))
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM audit_events WHERE action = 'agent.tool_sources.changed' AND target_id = $1`, agent))

	res = f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{sample.SourceID, other.SourceID}})
	require.Equal(t, http.StatusBadRequest, res.Code, "4 KB + 2 + 1 is above the cap of 6")
	require.Equal(t, "TOO_MANY_TOOLS", firstField(t, res)["code"])
	require.Equal(t, "sourceIds", firstField(t, res)["field"])

	res = f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{foreign.SourceID}})
	require.Equal(t, http.StatusBadRequest, res.Code, "another org's source")
	require.Equal(t, "INVALID", firstField(t, res)["code"])
	res = f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{uuid.NewString()}})
	require.Equal(t, "INVALID", firstField(t, res)["code"], "an unknown id looks the same")
	res = f.put(t, "org-a", sourcesPath(agent), map[string]any{})
	require.Equal(t, http.StatusBadRequest, res.Code)
	require.Equal(t, "REQUIRED", firstField(t, res)["code"], "a missing list is not a request to clear")

	res = f.put(t, "org-a", sourcesPath(foreignAgent), map[string]any{"sourceIds": []string{sample.SourceID}})
	require.Equal(t, http.StatusNotFound, res.Code)
	requireErrorCode(t, res, "AGENT_NOT_FOUND")
	require.Equal(t, http.StatusNotFound, f.get(t, "org-a", sourcesPath(foreignAgent)).Code)
	require.Equal(t, http.StatusNotFound, f.get(t, "org-a", sourcesPath("not-a-uuid")).Code)

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", appPath(other)).Code)
	res = f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{other.SourceID}})
	require.Equal(t, http.StatusNotFound, res.Code, "a deleted app's source")
	requireErrorCode(t, res, "APP_NOT_FOUND")
	require.Equal(t, []string{sample.SourceID}, decodeData[agentToolSources](t, f.get(t, "org-a", sourcesPath(agent))).SourceIDs, "refused requests change nothing")

	res = f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{}})
	require.Equal(t, http.StatusOK, res.Code)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM agent_tool_sources WHERE agent_id = $1`, agent))
}

// OfferedTools is one SQL join over agent_tool_sources, tool_sources, apps, app_versions and tools; this runs it on
// the real schema (the service tests use fakes).
func TestCustomAppHTTP_OfferedToolsAreEnabledActiveAndNotOff(t *testing.T) {
	f := newCustomAppFixture(t)
	ctx := orgContext(f.orgs["org-a"])
	agent := uuid.MustParse(f.seedAgent(t, "org-a"))
	app := f.upload(t, "org-a", appManifest("alpha", "1.0.0", "t0", "t1"))

	offered, err := f.service.OfferedTools(ctx, agent)
	require.NoError(t, err)
	require.Empty(t, offered, "an App is enabled for no Agent by default")

	require.Equal(t, http.StatusOK, f.put(t, "org-a", sourcesPath(agent.String()), map[string]any{"sourceIds": []string{app.SourceID}}).Code)
	offered, err = f.service.OfferedTools(ctx, agent)
	require.NoError(t, err)
	require.Len(t, offered, 2)
	require.Equal(t, "t0", offered[0].Tool.Name)
	require.Equal(t, "/tools/t0", offered[0].Tool.Route, "the definition comes from the active version's manifest")
	require.Equal(t, "alpha", offered[0].AppSlug)
	require.Equal(t, "1.0.0", offered[0].AppVersion)
	require.Equal(t, "http://"+customAppSampleHost, offered[0].BaseURL)
	require.Equal(t, app.App.ID, offered[0].AppID.String())

	require.Equal(t, http.StatusOK, f.patch(t, "org-a", "/tools/"+app.toolID("t0"), map[string]any{"policy": "off"}).Code)
	offered, err = f.service.OfferedTools(ctx, agent)
	require.NoError(t, err)
	require.Len(t, offered, 1, "an off tool is not offered")
	require.Equal(t, "t1", offered[0].Tool.Name)

	// The next version drops t1 and is activated: its row stays, but it is not offered (R16).
	f.upload(t, "org-a", appManifest("alpha", "2.0.0", "t0"))
	require.Equal(t, http.StatusCreated, f.post(t, "org-a", "/apps", map[string]any{"manifest": appManifest("alpha", "3.0.0", "t0", "t2"), "activate": true}).Code)
	offered, err = f.service.OfferedTools(ctx, agent)
	require.NoError(t, err)
	require.Len(t, offered, 1, "t0 is off, t1 is gone from 3.0.0, and t2 is new")
	require.Equal(t, "t2", offered[0].Tool.Name)
	require.Equal(t, "3.0.0", offered[0].AppVersion)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1 AND name = 't1'`, app.SourceID))

	other, err := f.service.OfferedTools(orgContext(f.orgs["org-b"]), agent)
	require.NoError(t, err)
	require.Empty(t, other, "another org reads nothing through this Agent id")

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", appPath(app)).Code)
	offered, err = f.service.OfferedTools(ctx, agent)
	require.NoError(t, err)
	require.Empty(t, offered, "a deleted app offers nothing")
}

type toolCallsPage struct {
	Data []struct {
		ID         string  `json:"id"`
		At         string  `json:"at"`
		Tool       string  `json:"tool"`
		Status     string  `json:"status"`
		ErrorCode  string  `json:"errorCode"`
		Source     string  `json:"source"`
		AppVersion string  `json:"appVersion"`
		ApprovalID string  `json:"approvalId"`
		Channel    string  `json:"channel"`
		DurationMS int64   `json:"durationMs"`
		RunID      *string `json:"runId"`
	} `json:"data"`
	Meta struct {
		Page struct {
			Cursor *string `json:"cursor"`
			Limit  int     `json:"limit"`
		} `json:"page"`
	} `json:"meta"`
}

func (p toolCallsPage) tools() []string {
	out := make([]string, 0, len(p.Data))
	for _, row := range p.Data {
		out = append(out, row.Tool)
	}
	return out
}

func decodeToolCalls(t *testing.T, res *httptest.ResponseRecorder) toolCallsPage {
	t.Helper()
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var page toolCallsPage
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &page), res.Body.String())
	return page
}

func TestCustomAppHTTP_ToolCallsAreTenantScopedFilteredAndPaged(t *testing.T) {
	f := newCustomAppFixture(t)
	appA, appB := f.upload(t, "org-a", sampleManifest("1.0.0")), f.upload(t, "org-b", sampleManifest("1.0.0"))
	base := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	runID := uuid.NewString()
	for i, tool := range []string{"c0", "c1", "c2", "c3", "c4"} { // c4 is the newest
		meta := map[string]any{"source": "app", "appId": appA.App.ID, "appVersion": "1.0.0", "tool": tool, "status": "success", "durationMs": 12 + i, "runId": runID, "channel": "app"}
		if i == 2 {
			meta["appId"] = uuid.NewString() // a call of some other app of the org
		}
		f.seedToolCall(t, "org-a", base.Add(time.Duration(i)*time.Minute), "app_sample_"+tool, meta)
	}
	f.seedToolCall(t, "org-a", base.Add(-time.Hour), "kb_search", map[string]any{"source": "kb", "tool": "kb_search", "status": "error", "errorCode": "KB_TIMEOUT"})
	f.seedToolCall(t, "org-b", base.Add(10*time.Minute), "app_sample_b0", map[string]any{"source": "app", "appId": appB.App.ID, "tool": "b0", "status": "success"})
	_, err := f.pool.Exec(t.Context(), `INSERT INTO audit_events (tenant_id, actor, action, target_type) VALUES ($1, 'user:x', 'app.deleted', 'app')`, f.orgs["org-a"])
	require.NoError(t, err)

	first := decodeToolCalls(t, f.get(t, "org-a", "/tool-calls"))
	require.Equal(t, []string{"c4", "c3"}, first.tools(), "newest first, default page size, only tool.call rows of this org")
	require.Equal(t, customAppCallsLimit, first.Meta.Page.Limit)
	require.NotNil(t, first.Meta.Page.Cursor)
	row := first.Data[0]
	require.Equal(t, "success", row.Status)
	require.Equal(t, "app", row.Source)
	require.Equal(t, "1.0.0", row.AppVersion)
	require.Equal(t, "app", row.Channel)
	require.Equal(t, int64(16), row.DurationMS)
	require.NotNil(t, row.RunID)
	require.Equal(t, runID, *row.RunID)

	tooMany := f.get(t, "org-a", "/tool-calls?limit="+strconv.Itoa(customAppCallsMax+1))
	require.Equal(t, http.StatusBadRequest, tooMany.Code, "a limit above the maximum is refused, not capped")

	second := decodeToolCalls(t, f.get(t, "org-a", "/tool-calls?limit="+strconv.Itoa(customAppCallsMax)+"&cursor="+*first.Meta.Page.Cursor))
	require.Equal(t, []string{"c2", "c1", "c0"}, second.tools(), "no row repeats")
	require.Equal(t, customAppCallsMax, second.Meta.Page.Limit)
	require.NotNil(t, second.Meta.Page.Cursor, "one older row remains")
	third := decodeToolCalls(t, f.get(t, "org-a", "/tool-calls?cursor="+*second.Meta.Page.Cursor))
	require.Equal(t, []string{"kb_search"}, third.tools())
	require.Equal(t, "KB_TIMEOUT", third.Data[0].ErrorCode)
	require.Nil(t, third.Data[0].RunID)
	require.Nil(t, third.Meta.Page.Cursor, "the last page has no cursor")

	filtered := decodeToolCalls(t, f.get(t, "org-a", "/tool-calls?limit=3&appId="+appA.App.ID))
	require.Equal(t, []string{"c4", "c3", "c1"}, filtered.tools(), "appId keeps one app's calls")

	require.Empty(t, decodeToolCalls(t, f.get(t, "org-a", "/tool-calls?appId="+appB.App.ID)).Data, "another org's app has no rows here")
	onlyB := decodeToolCalls(t, f.get(t, "org-b", "/tool-calls"))
	require.Equal(t, []string{"b0"}, onlyB.tools())

	for _, query := range []string{"?limit=0", "?limit=-1", "?limit=abc", "?appId=nope", "?cursor=not-a-cursor"} {
		res := f.get(t, "org-a", "/tool-calls"+query)
		require.Equal(t, http.StatusBadRequest, res.Code, query)
		requireErrorCode(t, res, "VALIDATION_FAILED")
	}
	empty := decodeToolCalls(t, f.get(t, "org-b", "/tool-calls?appId="+uuid.NewString()))
	require.NotNil(t, empty.Data, "an empty page is [], not null")
}
