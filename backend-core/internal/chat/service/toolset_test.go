package service_test

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	appmanifest "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/manifest"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

func kbDefs(t *testing.T) []service.KBToolDef {
	t.Helper()
	defs, err := service.KBToolDefs()
	require.NoError(t, err)
	return defs
}

func offered(slug, tool string, policy appmodel.Policy, manifestPublic, operatorPublic bool) appmodel.OfferedAppTool {
	return appmodel.OfferedAppTool{AppID: uuid.New(), AppSlug: slug, AppName: slug, AppVersion: "1.0.0", BaseURL: "https://x.example",
		Tool: appmodel.ToolDef{Name: tool, Description: tool, Route: "/" + tool, TimeoutMS: 1000, Public: manifestPublic,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false}},
		ToolID: uuid.New(), Policy: policy, OperatorPublic: operatorPublic}
}

func names(ts service.Toolset) []string {
	var out []string
	for _, tool := range ts.Tools {
		out = append(out, tool.ModelName)
	}
	return out
}

func TestBuildToolset_SortedKBFirstThenApps(t *testing.T) {
	ts, stats, err := service.BuildToolset(kbDefs(t), []appmodel.OfferedAppTool{
		offered("zeta", "b", appmodel.PolicyAuto, false, false),
		offered("alpha", "z", appmodel.PolicyAsk, false, false),
		offered("alpha", "a", appmodel.PolicyAuto, false, false),
	}, nil, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	require.Equal(t, []string{"kb_search", "kb_read_section", "kb_outline", "kb_list_documents",
		"app_alpha_a", "app_alpha_z", "app_zeta_b"}, names(ts))
	require.Equal(t, service.ToolsetStats{Offered: 7}, stats)
}

func TestBuildToolset_ChannelAndPolicyFilters(t *testing.T) {
	apps := []appmodel.OfferedAppTool{
		offered("s", "pub_auto", appmodel.PolicyAuto, true, true),      // widget: yes
		offered("s", "pub_ask", appmodel.PolicyAsk, true, true),        // widget: no (ask)
		offered("s", "nopub_auto", appmodel.PolicyAuto, false, false),  // widget: no
		offered("s", "op_off", appmodel.PolicyAuto, true, false),       // widget: no (operator switch off)
		offered("s", "manifest_off", appmodel.PolicyAuto, false, true), // widget: no (manifest ceiling)
		offered("s", "off", appmodel.PolicyOff, true, true),            // never
	}
	app, _, err := service.BuildToolset(kbDefs(t), apps, nil, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	require.NotContains(t, names(app), "app_s_off", "off is never offered (R7)")
	require.Len(t, names(app), 4+5)

	widget, _, err := service.BuildToolset(kbDefs(t), apps, nil, chatmodel.ChannelWidget, 40)
	require.NoError(t, err)
	require.Equal(t, []string{"kb_search", "kb_read_section", "kb_outline", "kb_list_documents", "app_s_pub_auto"}, names(widget))
}

func TestBuildToolset_CapTruncatesAfterSorting(t *testing.T) {
	var apps []appmodel.OfferedAppTool
	for i := range 10 {
		apps = append(apps, offered("app", fmt.Sprintf("t%02d", i), appmodel.PolicyAuto, false, false))
	}
	ts, stats, err := service.BuildToolset(kbDefs(t), apps, nil, chatmodel.ChannelApp, 8)
	require.NoError(t, err)
	require.Len(t, ts.Tools, 8)
	require.Equal(t, "app_app_t03", ts.Tools[7].ModelName)
	require.Equal(t, service.ToolsetStats{Offered: 8, Dropped: 6}, stats)
}

func TestBuildToolset_EveryNameFitsProviders(t *testing.T) {
	ts, _, err := service.BuildToolset(kbDefs(t), []appmodel.OfferedAppTool{
		offered("abcdefghijklmnopqrst", "a2345678901234567890123456789012", appmodel.PolicyAuto, false, false),
	}, nil, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	for _, tool := range ts.Tools {
		require.Regexp(t, `^[a-zA-Z0-9_-]{1,64}$`, tool.ModelName)
	}
}

func isKBTool(tool service.OfferedTool) bool { return tool.Kind == service.ToolKindKB }

func TestBuildToolset_RefsWithoutKBKeepsAppTools(t *testing.T) {
	ts, _, err := service.BuildToolset(kbDefs(t), []appmodel.OfferedAppTool{offered("s", "a", appmodel.PolicyAuto, false, false)}, nil, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	require.Len(t, ts.Refs(), 5)
	require.Len(t, ts.RefsWithout(isKBTool), 1)
}

func TestBuildToolset_InvalidAppSchemaIsDroppedNotFatal(t *testing.T) {
	bad := offered("s", "bad", appmodel.PolicyAuto, false, false)
	bad.Tool.InputSchema = map[string]any{"type": 5}
	ts, stats, err := service.BuildToolset(kbDefs(t), []appmodel.OfferedAppTool{bad}, nil, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	require.NotContains(t, names(ts), "app_s_bad")
	require.Equal(t, 1, stats.Dropped)
}

func TestToolset_LookupFindsKBAndAppTools(t *testing.T) {
	ts, _, err := service.BuildToolset(kbDefs(t), []appmodel.OfferedAppTool{offered("s", "a", appmodel.PolicyAsk, false, false)}, nil, chatmodel.ChannelApp, 40)
	require.NoError(t, err)

	kb, ok := ts.Lookup("kb_search")
	require.True(t, ok)
	require.Equal(t, service.ToolKindKB, kb.Kind)
	require.Equal(t, appmodel.PolicyAuto, kb.Policy, "KB tools are always auto (R7)")
	require.NotNil(t, kb.KB)
	require.Nil(t, kb.App)

	app, ok := ts.Lookup("app_s_a")
	require.True(t, ok)
	require.Equal(t, service.ToolKindApp, app.Kind)
	require.Equal(t, appmodel.PolicyAsk, app.Policy)
	require.NotNil(t, app.App)
	require.NotNil(t, app.Schema, "the compiled input schema is kept for the call path")

	_, ok = ts.Lookup("app_s_missing")
	require.False(t, ok)
}

func TestKBToolDefs_CarryTheKBContract(t *testing.T) {
	defs := kbDefs(t)
	require.Len(t, defs, 4)
	for _, def := range defs {
		require.True(t, def.Public, "KB tools are public (R7)")
		require.Zero(t, def.TimeoutMS, "the KB keeps deps.ToolTimeout")
		require.Equal(t, appmodel.FailureModeSkip, def.FailureMode)
		require.NotEmpty(t, def.Schema)
		require.NotEmpty(t, def.Description)
	}
}

// ragxManifestFixture is the document ragx serves at /v1/manifest (3a.4-1), parsed the way core parses it.
func ragxManifestFixture(t *testing.T) []appmodel.ToolDef {
	t.Helper()
	raw, err := os.ReadFile("testdata/ragx-manifest.json")
	require.NoError(t, err)
	manifest, _, err := appmanifest.Parse(raw, appmanifest.Limits{MaxBytes: 1 << 20, MaxTimeout: config.MaxCustomAppTimeout})
	require.NoError(t, err)
	return manifest.Tools
}

func toolBlockJSON(t *testing.T, ts service.Toolset) string {
	t.Helper()
	var block []json.RawMessage
	for _, ref := range ts.Refs() {
		tool, ok := ref.(ai.Tool)
		require.True(t, ok)
		raw, err := json.Marshal(tool.Definition())
		require.NoError(t, err)
		block = append(block, raw)
	}
	out, err := json.Marshal(block)
	require.NoError(t, err)
	return string(out)
}

func TestKBToolDefs_ManifestAndEmbeddedProduceSameToolBlock(t *testing.T) {
	embedded := kbDefs(t)
	fromManifest := service.KBDefsFromManifest(embedded, ragxManifestFixture(t)) // the 3a.4-1 document, fixture file
	a, _, err := service.BuildToolset(embedded, nil, nil, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	b, _, err := service.BuildToolset(fromManifest, nil, nil, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	require.Equal(t, toolBlockJSON(t, a), toolBlockJSON(t, b), "same names, order and schemas: prompt cache unaffected")
}

func TestKBDefsFromManifest_TakesTheContractFieldsAndKeepsOrderAndStatus(t *testing.T) {
	embedded := kbDefs(t)
	tools := []appmodel.ToolDef{
		{Name: "kb_outline", Description: "new outline", InputSchema: map[string]any{"type": "object"}, TimeoutMS: 7000,
			FailureMode: appmodel.FailureModeAbort, Public: false},
		{Name: "kb_search", Description: "new search", InputSchema: map[string]any{"type": "object"}, TimeoutMS: 9000,
			FailureMode: appmodel.FailureModeSkip, Public: true},
	}
	got := service.KBDefsFromManifest(embedded, tools)
	require.Len(t, got, len(embedded))
	byName := map[string]service.KBToolDef{}
	for i, def := range got {
		require.Equal(t, embedded[i].Name, def.Name, "the embedded order wins")
		require.Equal(t, embedded[i].Status, def.Status, "status keys stay embedded")
		byName[string(def.Name)] = def
	}
	outline := byName["kb_outline"]
	require.Equal(t, "new outline", outline.Description)
	require.Equal(t, 7000, outline.TimeoutMS)
	require.Equal(t, appmodel.FailureModeAbort, outline.FailureMode)
	require.False(t, outline.Public)
	require.Equal(t, kbDefs(t)[1].Description, byName["kb_read_section"].Description, "a tool the manifest lacks keeps its embedded definition")
}

func externalTool(slug, name string, policy appmodel.Policy) appmodel.OfferedExternalTool {
	return appmodel.OfferedExternalTool{ToolID: uuid.New(), SourceID: uuid.New(), ServerID: uuid.New(), Kind: appmodel.SourceKindMCP,
		ServerSlug: slug, ServerName: slug + " server", Name: name, ModelName: "mcp_" + slug + "_" + name, Description: "does " + name,
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"q":{"type":"string"}}}`), Policy: policy}
}

func TestBuildToolset_KBThenAppsThenMCPSorted(t *testing.T) {
	ts, stats, err := service.BuildToolset(kbDefs(t),
		[]appmodel.OfferedAppTool{offered("zeta", "b", appmodel.PolicyAuto, false, false), offered("alpha", "a", appmodel.PolicyAuto, false, false)},
		[]appmodel.OfferedExternalTool{
			externalTool("notes", "zeta", appmodel.PolicyAsk),
			externalTool("calc", "add", appmodel.PolicyAuto),
			externalTool("notes", "alpha", appmodel.PolicyAuto),
		}, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	require.Equal(t, []string{"kb_search", "kb_read_section", "kb_outline", "kb_list_documents", "app_alpha_a", "app_zeta_b",
		"mcp_calc_add", "mcp_notes_alpha", "mcp_notes_zeta"}, names(ts))
	require.Equal(t, service.ToolsetStats{Offered: 9}, stats)

	tool, ok := ts.Lookup("mcp_notes_zeta")
	require.True(t, ok)
	require.Equal(t, service.ToolKindMCP, tool.Kind)
	require.Equal(t, appmodel.PolicyAsk, tool.Policy)
	require.NotNil(t, tool.External)
	require.Equal(t, "zeta", tool.External.Name, "the server's own name is kept for tools/call")
	require.NotNil(t, tool.Schema, "the stored schema is compiled with the App compiler")
	require.Nil(t, tool.App)
	require.Nil(t, tool.KB)
}

func TestBuildToolset_MCPToolsNeverReachTheWidget(t *testing.T) {
	ts, stats, err := service.BuildToolset(kbDefs(t), nil,
		[]appmodel.OfferedExternalTool{externalTool("notes", "read", appmodel.PolicyAuto)}, chatmodel.ChannelWidget, 40)
	require.NoError(t, err)
	require.NotContains(t, names(ts), "mcp_notes_read", "R14: auto does not matter, the widget gets no MCP tool")
	require.Zero(t, stats.Dropped, "a channel filter is not a drop")
}

func TestBuildToolset_MCPOffPolicyAndBadSchemaAreLeftOut(t *testing.T) {
	bad := externalTool("notes", "bad", appmodel.PolicyAuto)
	bad.InputSchema = json.RawMessage(`{"type":5}`)
	off := externalTool("notes", "off", appmodel.PolicyOff)
	empty := externalTool("notes", "empty", appmodel.PolicyAuto)
	empty.InputSchema = nil
	ts, stats, err := service.BuildToolset(kbDefs(t), nil,
		[]appmodel.OfferedExternalTool{bad, off, empty, externalTool("notes", "good", appmodel.PolicyAuto)}, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	require.Equal(t, []string{"kb_search", "kb_read_section", "kb_outline", "kb_list_documents", "mcp_notes_good"}, names(ts))
	require.Equal(t, 2, stats.Dropped, "a schema that does not compile or does not parse is counted, never fatal; off is not counted")
}

func TestBuildToolset_CapKeepsTheSortedPrefixAcrossKinds(t *testing.T) {
	var external []appmodel.OfferedExternalTool
	for i := range 5 {
		external = append(external, externalTool("notes", fmt.Sprintf("t%d", i), appmodel.PolicyAuto))
	}
	ts, stats, err := service.BuildToolset(kbDefs(t), []appmodel.OfferedAppTool{offered("a", "x", appmodel.PolicyAuto, false, false)}, external,
		chatmodel.ChannelApp, 8)
	require.NoError(t, err)
	require.Equal(t, []string{"kb_search", "kb_read_section", "kb_outline", "kb_list_documents", "app_a_x", "mcp_notes_t0", "mcp_notes_t1", "mcp_notes_t2"}, names(ts))
	require.Equal(t, service.ToolsetStats{Offered: 8, Dropped: 2}, stats)
}

func TestBuildToolset_RefsWithoutKBKeepsMCPTools(t *testing.T) {
	ts, _, err := service.BuildToolset(kbDefs(t), nil, []appmodel.OfferedExternalTool{externalTool("notes", "a", appmodel.PolicyAuto)}, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	require.Len(t, ts.RefsWithout(isKBTool), 1)
}

func TestBuildToolset_MCPRefCarriesDescriptionAndSchema(t *testing.T) {
	ts, _, err := service.BuildToolset(kbDefs(t), nil, []appmodel.OfferedExternalTool{externalTool("notes", "a", appmodel.PolicyAuto)}, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	block := toolBlockJSON(t, ts)
	require.Contains(t, block, "does a")
	require.Contains(t, block, `"q"`)
}

func TestToolset_StatusForMCPNamesTheServer(t *testing.T) {
	ts, _, err := service.BuildToolset(kbDefs(t), nil, []appmodel.OfferedExternalTool{externalTool("notes", "a", appmodel.PolicyAuto)}, chatmodel.ChannelApp, 40)
	require.NoError(t, err)
	key, source := ts.StatusFor("mcp_notes_a")
	require.Equal(t, chatmodel.StatusCallingApp, key)
	require.Equal(t, "notes server", source)
}

func TestBuildToolset_MCPChannelOffersOnlyPublicAutoTools(t *testing.T) {
	kb := kbDefs(t)
	require.GreaterOrEqual(t, len(kb), 2)
	for i := range kb {
		kb[i].Public = i == 0 // one public KB tool, the rest private
	}
	apps := []appmodel.OfferedAppTool{
		offered("s", "pub_auto", appmodel.PolicyAuto, true, true),      // yes
		offered("s", "pub_ask", appmodel.PolicyAsk, true, true),        // no: nobody can approve
		offered("s", "private_auto", appmodel.PolicyAuto, false, true), // no: not public in the manifest
	}
	external := []appmodel.OfferedExternalTool{externalTool("notes", "read", appmodel.PolicyAuto), composioTool("send", appmodel.PolicyAuto)}

	ts, stats, err := service.BuildToolset(kb, apps, external, chatmodel.ChannelMCP, 40)

	require.NoError(t, err)
	require.Equal(t, []string{string(kb[0].Name), "app_s_pub_auto"}, names(ts))
	require.Zero(t, stats.Dropped, "a channel filter is not a drop")
}
