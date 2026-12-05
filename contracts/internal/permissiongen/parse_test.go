package permissiongen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func loadFixture(t *testing.T) Catalog {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "permissions.json"))
	require.NoError(t, err)
	catalog, err := Parse(raw)
	require.NoError(t, err)
	return catalog
}

// mutate re-encodes the fixture after change edits its generic form, so each case breaks one rule.
func mutate(t *testing.T, change func(doc map[string]any)) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "permissions.json"))
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	change(doc)
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	return out
}

func firstGroup(doc map[string]any) map[string]any {
	return doc["groups"].([]any)[0].(map[string]any)
}

func TestParse_RejectsUnknownActionAndDuplicateGroup(t *testing.T) {
	_, err := Parse(mutate(t, func(doc map[string]any) { firstGroup(doc)["actions"] = []any{"fly"} }))
	require.ErrorContains(t, err, "unknown action")

	_, err = Parse(mutate(t, func(doc map[string]any) {
		groups := doc["groups"].([]any)
		doc["groups"] = append(groups, groups[0])
	}))
	require.ErrorContains(t, err, "duplicate group")

	_, err = Parse(mutate(t, func(doc map[string]any) { firstGroup(doc)["actions"] = []any{"use", "use"} }))
	require.ErrorContains(t, err, "duplicate action")
}

func TestParse_PresetCodesMustExist(t *testing.T) {
	_, err := Parse(mutate(t, func(doc map[string]any) {
		doc["presets"].([]any)[0].(map[string]any)["permissions"] = []any{"chat.fly"}
	}))
	require.ErrorContains(t, err, "unknown code chat.fly")
}

func TestParse_RejectsBrokenReferencesAndLabels(t *testing.T) {
	cases := map[string]func(doc map[string]any){
		"requires target": func(doc map[string]any) { doc["requires"] = map[string]any{"chat.use": []any{"ghost.read"}} },
		"requires key":    func(doc map[string]any) { doc["requires"] = map[string]any{"ghost.read": []any{"chat.use"}} },
		"appProxy group": func(doc map[string]any) {
			doc["appProxy"] = []any{map[string]any{"prefix": "jobs", "group": "ghost"}}
		},
		"missing label": func(doc map[string]any) { firstGroup(doc)["label"] = map[string]any{"vi": "x", "en": ""} },
		"version":       func(doc map[string]any) { doc["version"] = 2 },
		"unknown field": func(doc map[string]any) { doc["extra"] = true },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(mutate(t, change))
			require.Error(t, err)
		})
	}
}

func TestParse_ListsCodesInCatalogOrder(t *testing.T) {
	require.Equal(t, []string{"chat.use", "mcp_keys.read", "mcp_keys.update"}, loadFixture(t).Codes())
}

// Golden files written on a Windows host may carry CRLF; renderers always emit LF.
func golden(t *testing.T, name, output string) string {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.WriteFile(path, []byte(output), 0o644))
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

func TestRenderGo_Golden(t *testing.T) {
	out, err := RenderGo(loadFixture(t))
	require.NoError(t, err)
	require.Equal(t, golden(t, "golden.go.txt", out), out)
}

func TestRenderTS_Golden(t *testing.T) {
	out := RenderTS(loadFixture(t))
	require.Equal(t, golden(t, "golden.ts.txt", out), out)
}

func TestGoConstant_SpellsMCPInitialism(t *testing.T) {
	require.Equal(t, "MCPKeysRead", GoConstant("mcp_keys.read"))
	require.Equal(t, "KnowledgeBasesUpdate", GoConstant("knowledge_bases.update"))
	require.Equal(t, "ChatUse", GoConstant("chat.use"))
}
