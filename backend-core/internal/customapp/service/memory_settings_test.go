package service_test

import (
	"context"
	"slices"

	"github.com/google/uuid"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// memoryAgents is the fake AgentReader: an agent exists for the org that created it only.
type memoryAgents struct{ orgs map[uuid.UUID]string }

func newMemoryAgents() *memoryAgents { return &memoryAgents{orgs: map[uuid.UUID]string{}} }

func (m *memoryAgents) Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return agentmodel.Agent{}, err
	}
	if owner, ok := m.orgs[id]; !ok || owner != org {
		return agentmodel.Agent{}, errors.ErrAgentNotFound
	}
	return agentmodel.Agent{ID: id}, nil
}

// agent creates an agent of org; only that org's context can read it.
func (h *harness) agent(org string) uuid.UUID {
	id := uuid.New()
	h.agents.orgs[id] = org
	return id
}

// foreignSource is a source id this org's store has never seen, which is all another org's source looks like to a
// tenant-scoped query.
func (h *harness) foreignSource(string) uuid.UUID { return uuid.New() }

func (m *memoryStore) appOfSource(sourceID uuid.UUID) (*appmodel.App, bool) {
	for _, app := range m.apps {
		if app.SourceID == sourceID {
			return app, true
		}
	}
	return nil, false
}

// GetBySource completes the AppRepository fake.
func (m *memoryStore) GetBySource(_ context.Context, _ postgres.DBTX, sourceID uuid.UUID) (appmodel.App, error) {
	app, ok := m.appOfSource(sourceID)
	if !ok || m.deleted[app.ID] {
		return appmodel.App{}, errors.ErrAppNotFound
	}
	return *app, nil
}

// memoryTools adds the ToolRepository's Get and Update; Get would clash with the app store's own.
type memoryTools struct{ *memoryStore }

func (m memoryTools) live(id uuid.UUID) (appmodel.Tool, bool) {
	tool, ok := m.tools[id]
	if !ok {
		return appmodel.Tool{}, false
	}
	if _, isExternal := m.external[id]; isExternal {
		return tool, true
	}
	app, found := m.appOfSource(tool.SourceID)
	return tool, found && !m.deleted[app.ID]
}

func (m memoryTools) Get(_ context.Context, _ postgres.DBTX, id uuid.UUID) (appmodel.Tool, error) {
	tool, live := m.live(id)
	if !live {
		return appmodel.Tool{}, errors.ErrToolNotFound
	}
	return tool, nil
}

func (m memoryTools) ListBySourceWithDetails(_ context.Context, _ postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error) {
	var out []appmodel.ExternalToolRow
	for id, ext := range m.external {
		if ext.SourceID == sourceID {
			ext.Tool = m.tools[id]
			out = append(out, ext)
		}
	}
	return out, nil
}

func (m memoryTools) GetExternalForUpdate(_ context.Context, _ postgres.DBTX, id uuid.UUID) (appmodel.ExternalToolRow, error) {
	ext, ok := m.external[id]
	if !ok {
		return appmodel.ExternalToolRow{}, errors.ErrToolNotFound
	}
	ext.Tool = m.tools[id]
	return ext, nil
}

func (m memoryTools) UpsertExternal(context.Context, postgres.DBTX, appmodel.ExternalToolRow) (appmodel.ExternalToolRow, error) {
	return appmodel.ExternalToolRow{}, errors.ErrToolNotFound // the sync is the mcp service's, not exercised here
}

func (m memoryTools) MarkReviewed(_ context.Context, _ postgres.DBTX, id uuid.UUID) (bool, error) {
	tool, ok := m.tools[id]
	if !ok || !tool.NeedsReview {
		return false, nil
	}
	tool.NeedsReview = false
	m.tools[id] = tool
	return true, nil
}

func (m memoryTools) Update(_ context.Context, _ postgres.DBTX, tool appmodel.Tool) error {
	if _, live := m.live(tool.ID); !live {
		return errors.ErrToolNotFound
	}
	m.tools[tool.ID] = tool
	return nil
}

// memorySources is the AgentSourceRepository fake.
type memorySources struct{ *memoryStore }

func (m memorySources) LockAgent(context.Context, postgres.DBTX, uuid.UUID) error {
	return nil
}

func (m memorySources) List(_ context.Context, _ postgres.DBTX, agentID uuid.UUID) ([]uuid.UUID, error) {
	return slices.Clone(m.enabled[agentID]), nil
}

func (m memorySources) Replace(_ context.Context, _ postgres.DBTX, agentID uuid.UUID, sourceIDs []uuid.UUID) error {
	m.enabled[agentID] = slices.Clone(sourceIDs)
	return nil
}

func (m memorySources) SourceStates(_ context.Context, _ postgres.DBTX, ids []uuid.UUID) ([]appmodel.SourceState, error) {
	var out []appmodel.SourceState
	for _, id := range ids {
		if app, ok := m.appOfSource(id); ok {
			out = append(out, appmodel.SourceState{SourceID: id, Live: !m.deleted[app.ID]})
		}
		if server, ok := m.servers[id]; ok {
			out = append(out, appmodel.SourceState{SourceID: id, Live: !server.deleted})
		}
	}
	return out, nil
}

func (m memorySources) OfferedForSources(_ context.Context, _ postgres.DBTX, ids []uuid.UUID) ([]appmodel.OfferedAppTool, error) {
	var out []appmodel.OfferedAppTool
	for _, id := range ids {
		app, ok := m.appOfSource(id)
		if !ok || m.deleted[app.ID] || app.ActiveVersionID == nil {
			continue
		}
		for _, v := range m.versions {
			if v.ID == *app.ActiveVersionID {
				out = append(out, m.offeredOf(app, v)...)
			}
		}
	}
	return out, nil
}

// offeredOf joins the version's definitions with the tool rows that are not off.
func (m *memoryStore) offeredOf(app *appmodel.App, v appmodel.AppVersion) []appmodel.OfferedAppTool {
	var out []appmodel.OfferedAppTool
	for _, def := range v.Manifest.Tools {
		for _, row := range m.tools {
			if row.SourceID == app.SourceID && row.Name == def.Name && row.Policy != appmodel.PolicyOff {
				out = append(out, appmodel.OfferedAppTool{
					AppID: app.ID, AppSlug: app.Slug, AppName: app.Name, AppVersion: v.Version, BaseURL: v.BaseURL,
					Tool: def, ToolID: row.ID, Policy: row.Policy, OperatorPublic: row.Public,
				})
			}
		}
	}
	return out
}

func (m memorySources) OfferedForAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]appmodel.OfferedAppTool, error) {
	return m.OfferedForSources(ctx, db, m.enabled[agentID])
}

// memoryCalls is the ToolCallRepository fake: it pages the newest-first slice the way the SQL does.
type memoryCalls struct{ *memoryStore }

func (m memoryCalls) List(_ context.Context, _ postgres.DBTX, _ *uuid.UUID, after *appmodel.ToolCallPosition, limit int) ([]appmodel.ToolCallRow, error) {
	var out []appmodel.ToolCallRow
	for _, row := range m.calls {
		if after != nil && !olderThan(row, *after) {
			continue
		}
		out = append(out, row)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// olderThan is the (created_at, id) < (at, id) comparison of the keyset.
func olderThan(row appmodel.ToolCallRow, pos appmodel.ToolCallPosition) bool {
	return row.At.Before(pos.At) || (row.At.Equal(pos.At) && row.ID.String() < pos.ID.String())
}
