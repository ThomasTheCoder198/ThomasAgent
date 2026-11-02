package service_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// fakeServer is the MCP server row behind a source, as far as the offer query reads it.
type fakeServer struct {
	id         uuid.UUID
	slug, name string
	deleted    bool
	// composio marks the org's Composio connection, which is offered through the same query as an MCP server.
	composio bool
}

func (s *fakeServer) kind() appmodel.SourceKind {
	if s.composio {
		return appmodel.SourceKindComposio
	}
	return appmodel.SourceKindMCP
}

type externalSeed struct {
	name                 string
	policy               appmodel.Policy
	needsReview, missing bool
}

// seedServer stores an MCP server with these tools and returns its source id.
func (h *harness) seedServer(slug string, tools ...externalSeed) uuid.UUID {
	return h.seedExternalSource(&fakeServer{id: uuid.New(), slug: slug, name: slug + " server"}, tools...)
}

// seedComposio stores the org's Composio connection with these tools and returns its source id.
func (h *harness) seedComposio(tools ...externalSeed) uuid.UUID {
	return h.seedExternalSource(&fakeServer{id: uuid.New(), slug: "composio", name: "Composio", composio: true}, tools...)
}

func (h *harness) seedExternalSource(server *fakeServer, tools ...externalSeed) uuid.UUID {
	sourceID, slug := uuid.New(), server.slug
	h.repo.servers[sourceID] = server
	for _, seed := range tools {
		tool := appmodel.Tool{ID: uuid.New(), SourceID: sourceID, Name: seed.name, Policy: seed.policy, Kind: server.kind(),
			NeedsReview: seed.needsReview, Missing: seed.missing}
		h.repo.tools[tool.ID] = tool
		h.repo.external[tool.ID] = appmodel.ExternalToolRow{Tool: tool, Description: "does " + seed.name, ServerID: h.repo.servers[sourceID].id,
			ServerSlug: slug, InputSchema: json.RawMessage(`{"type":"object"}`)}
	}
	return sourceID
}

// offerable is the offer join's row filter: not off, not waiting for review, still listed (R6, R18).
func offerable(row appmodel.ExternalToolRow) bool {
	return row.Policy != appmodel.PolicyOff && !row.NeedsReview && !row.Missing
}

func (m memorySources) OfferedExternalForSources(_ context.Context, _ postgres.DBTX, ids []uuid.UUID) ([]appmodel.OfferedExternalTool, error) {
	var out []appmodel.OfferedExternalTool
	for _, id := range ids {
		server, ok := m.servers[id]
		if !ok || server.deleted {
			continue
		}
		var siblings []string
		for _, row := range m.external {
			if row.SourceID == id {
				siblings = append(siblings, row.Name)
			}
		}
		slices.Sort(siblings)
		for _, row := range m.external {
			if row.SourceID == id && offerable(row) {
				out = append(out, appmodel.OfferedExternalTool{ToolID: row.ID, SourceID: id, ServerID: server.id, Kind: server.kind(),
					ServerSlug: server.slug, ServerName: server.name, Name: row.Name, Description: row.Description, InputSchema: row.InputSchema,
					Policy: row.Policy, SiblingNames: siblings})
			}
		}
	}
	slices.SortFunc(out, func(a, b appmodel.OfferedExternalTool) int {
		if c := strings.Compare(a.ServerSlug, b.ServerSlug); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (m memorySources) OfferedExternalForAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]appmodel.OfferedExternalTool, error) {
	return m.OfferedExternalForSources(ctx, db, m.enabled[agentID])
}

func TestOfferedExternalTools_NamesAndFilters(t *testing.T) {
	h := newHarness(t)
	agent := h.agent("org-a")
	source := h.seedServer("notes",
		externalSeed{name: "search", policy: appmodel.PolicyAuto},
		externalSeed{name: "Search", policy: appmodel.PolicyAsk}, // sanitizes to the same name as "search"
		externalSeed{name: "off", policy: appmodel.PolicyOff},
		externalSeed{name: "changed", policy: appmodel.PolicyAuto, needsReview: true},
		externalSeed{name: "gone", policy: appmodel.PolicyAuto, missing: true})
	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{source}))

	got, err := h.svc.OfferedExternalTools(h.ctx(), agent)
	require.NoError(t, err)
	byName := map[string]string{}
	for _, tool := range got {
		byName[tool.Name] = tool.ModelName
		require.Nil(t, tool.SiblingNames, "the helper field is cleared once the model name is set")
	}
	require.Len(t, byName, 2, "off, needs_review and missing tools are never offered (R6, R18)")
	require.Equal(t, "mcp_notes_search", byName["Search"], "names are settled over every tool of the server, so the byte-order first keeps the plain name")
	require.Regexp(t, `^mcp_notes_search_[0-9a-f]{6}$`, byName["search"])
}

func TestOfferedExternalTools_NameStaysWhenASiblingIsFilteredOut(t *testing.T) {
	h := newHarness(t)
	agent := h.agent("org-a")
	source := h.seedServer("notes",
		externalSeed{name: "Search", policy: appmodel.PolicyAuto, needsReview: true},
		externalSeed{name: "search", policy: appmodel.PolicyAuto})
	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{source}))

	got, err := h.svc.OfferedExternalTools(h.ctx(), agent)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Regexp(t, `^mcp_notes_search_[0-9a-f]{6}$`, got[0].ModelName, "the tool list and the toolset agree on the name")
}

func TestSetAgentSources_MCPToolsCountTowardTheCap(t *testing.T) {
	h := newHarness(t, withMaxTools(3), withKBToolCount(func() int { return 1 }))
	agent := h.agent("org-a")
	two := h.seedServer("notes", externalSeed{name: "a", policy: appmodel.PolicyAuto}, externalSeed{name: "b", policy: appmodel.PolicyAsk},
		externalSeed{name: "hidden", policy: appmodel.PolicyOff}, externalSeed{name: "review", policy: appmodel.PolicyAuto, needsReview: true},
		externalSeed{name: "gone", policy: appmodel.PolicyAuto, missing: true})
	three := h.seedServer("calc", externalSeed{name: "x", policy: appmodel.PolicyAuto}, externalSeed{name: "y", policy: appmodel.PolicyAuto},
		externalSeed{name: "z", policy: appmodel.PolicyAuto})

	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{two}), "1 KB + 2 offered tools fit a cap of 3")
	sources, err := h.svc.AgentSources(h.ctx(), agent)
	require.NoError(t, err)
	require.Equal(t, 3, sources.ToolCount)

	err = h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{two, three})
	require.Equal(t, errors.FieldCodeTooManyTools, fieldCode(t, err, "sourceIds"))
}

func TestSetAgentSources_ADeletedServersSourceCannotBeEnabled(t *testing.T) {
	h := newHarness(t)
	agent := h.agent("org-a")
	source := h.seedServer("notes", externalSeed{name: "a", policy: appmodel.PolicyAuto})
	h.repo.servers[source].deleted = true

	err := h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{source})
	require.ErrorIs(t, err, errors.ErrAppNotFound)
}

func TestOfferedExternalTools_ComposioNamesAreVerbatimAndBadOnesAreDropped(t *testing.T) {
	h := newHarness(t)
	agent := h.agent("org-a")
	source := h.seedComposio(
		externalSeed{name: "COMPOSIO_SEARCH_TOOLS", policy: appmodel.PolicyAuto},
		externalSeed{name: "COMPOSIO_MULTI_EXECUTE_TOOL", policy: appmodel.PolicyAsk},
		externalSeed{name: "has space", policy: appmodel.PolicyAuto},
		externalSeed{name: strings.Repeat("a", 65), policy: appmodel.PolicyAuto},
		externalSeed{name: "COMPOSIO_REMOTE_BASH_TOOL", policy: appmodel.PolicyOff})
	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{source}))

	got, err := h.svc.OfferedExternalTools(h.ctx(), agent)
	require.NoError(t, err)

	var names []string
	for _, tool := range got {
		require.Equal(t, appmodel.SourceKindComposio, tool.Kind)
		require.Equal(t, tool.Name, tool.ModelName, "Composio meta tools keep Composio's names (R3)")
		names = append(names, tool.ModelName)
	}
	require.ElementsMatch(t, []string{"COMPOSIO_SEARCH_TOOLS", "COMPOSIO_MULTI_EXECUTE_TOOL"}, names)
}

func TestSetAgentSources_ComposioToolsCountTowardTheCap(t *testing.T) {
	h := newHarness(t, withMaxTools(3), withKBToolCount(func() int { return 1 }))
	agent := h.agent("org-a")
	composio := h.seedComposio(externalSeed{name: "COMPOSIO_SEARCH_TOOLS", policy: appmodel.PolicyAuto},
		externalSeed{name: "COMPOSIO_MULTI_EXECUTE_TOOL", policy: appmodel.PolicyAsk}, externalSeed{name: "COMPOSIO_REMOTE_BASH_TOOL", policy: appmodel.PolicyOff})
	notes := h.seedServer("notes", externalSeed{name: "a", policy: appmodel.PolicyAuto})

	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{composio}), "1 KB + 2 offered Composio tools fit a cap of 3")
	err := h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{composio, notes})
	require.Equal(t, errors.FieldCodeTooManyTools, fieldCode(t, err, "sourceIds"))
}
