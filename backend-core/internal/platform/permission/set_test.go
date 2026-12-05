package permission

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func mustNormalize(t *testing.T, codes ...string) Set {
	t.Helper()
	set, err := Normalize(codes)
	require.NoError(t, err)
	return set
}

func TestNormalize_AddsImpliedRead(t *testing.T) {
	set := mustNormalize(t, "agents.update")
	require.True(t, set.Has(AgentsUpdate))
	require.True(t, set.Has(AgentsRead))
	require.True(t, set.Has(KnowledgeBasesRead))
	require.True(t, set.Has(ToolsRead))
	require.False(t, set.Has(AgentsCreate))
	require.False(t, set.Has(KnowledgeBasesUpdate))
}

func TestNormalize_FollowsRequiresTransitively(t *testing.T) {
	require.Equal(t, []string{"agents.read", "chat.use"}, mustNormalize(t, "chat.use").Strings())
	require.Equal(t,
		[]string{"agents.create", "agents.read", "knowledge_bases.read", "tools.read"},
		mustNormalize(t, "agents.create").Strings())
}

func TestNormalize_DedupesSortsAndAcceptsEmpty(t *testing.T) {
	require.Equal(t, []string{"usage.read"}, mustNormalize(t, "usage.read", "usage.read").Strings())
	require.Empty(t, mustNormalize(t).Strings())
}

func TestNormalize_RejectsUnknown(t *testing.T) {
	for _, bad := range []string{"agents.fly", "ghost.read", "", "agents", "chat.read", "AGENTS.read"} {
		_, err := Normalize([]string{"agents.read", bad})
		var appErr *errors.AppError
		require.ErrorAs(t, err, &appErr, bad)
		require.Equal(t, errors.CodeValidationFailed, appErr.Code, bad)
		require.Equal(t, []map[string]string{{"field": "permissions", "code": errors.FieldCodeInvalid}},
			appErr.Details["fields"], bad)
	}
}

func TestCovers(t *testing.T) {
	admin := mustNormalize(t, "agents.update", "members.read")
	editor := mustNormalize(t, "agents.read")
	require.True(t, admin.Covers(editor))
	require.False(t, editor.Covers(admin))
	require.True(t, editor.Covers(editor))
	require.True(t, editor.Covers(Set{}))
	require.True(t, Set{}.Covers(Set{}))
}

func TestGroupAndAction(t *testing.T) {
	require.Equal(t, "knowledge_bases", GroupOf(KnowledgeBasesRead))
	require.Equal(t, "read", ActionOf(KnowledgeBasesRead))
	require.Equal(t, "chat", GroupOf(ChatUse))
	require.Equal(t, "use", ActionOf(ChatUse))
}

func TestCatalog_PresetsAreClosedUnderNormalize(t *testing.T) {
	for _, preset := range readCatalog(t).Presets {
		set := mustNormalize(t, preset.Permissions...)
		require.ElementsMatch(t, preset.Permissions, set.Strings(), preset.Key)
	}
}

type catalogFile struct {
	Groups []struct {
		Key     string   `json:"key"`
		Actions []string `json:"actions"`
	} `json:"groups"`
	Requires map[string][]string `json:"requires"`
	Presets  []struct {
		Key         string   `json:"key"`
		Permissions []string `json:"permissions"`
	} `json:"presets"`
	AppProxy []struct {
		Prefix string `json:"prefix"`
		Group  string `json:"group"`
	} `json:"appProxy"`
}

func readCatalog(t *testing.T) catalogFile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "contracts", "permissions.json"))
	require.NoError(t, err)
	var catalog catalogFile
	require.NoError(t, json.Unmarshal(raw, &catalog))
	return catalog
}

func TestDriftWithJSON(t *testing.T) {
	catalog := readCatalog(t)
	var codes []Code
	for _, group := range catalog.Groups {
		for _, action := range group.Actions {
			codes = append(codes, Code(group.Key+"."+action))
		}
	}
	require.Equal(t, codes, All)

	requires := map[Code][]Code{}
	for code, needed := range catalog.Requires {
		for _, dependency := range needed {
			requires[Code(code)] = append(requires[Code(code)], Code(dependency))
		}
	}
	require.Equal(t, requires, Requires)

	proxy := map[string]string{}
	for _, entry := range catalog.AppProxy {
		proxy[entry.Prefix] = entry.Group
	}
	require.Equal(t, proxy, AppProxyGroups)
}
