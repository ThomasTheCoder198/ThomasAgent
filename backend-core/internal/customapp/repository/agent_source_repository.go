package repository

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// offeredSelect joins an enabled source to the tools an Agent may be offered (R16, R17, index "Soft delete"): the app
// is live and has an active version, the tool's policy is not off, and the tool is still declared by that version.
// jsonb_path_query_first picks the tool's definition out of the stored manifest, so a 256 KB manifest is never
// copied once per tool; a tool the version dropped yields NULL and is filtered out.
const offeredSelect = `SELECT a.id, a.slug, a.name, v.version, v.base_url, d.def, t.id, t.policy, t.public` + offeredAppFrom

const offeredAppFrom = ` FROM tool_sources s
	JOIN apps a ON a.id = s.app_id AND a.tenant_id = s.tenant_id AND a.deleted_at IS NULL AND a.active_version_id IS NOT NULL
	JOIN app_versions v ON v.id = a.active_version_id AND v.app_id = a.id AND v.tenant_id = a.tenant_id
	JOIN tools t ON t.source_id = s.id AND t.tenant_id = s.tenant_id AND t.policy <> 'off'
	CROSS JOIN LATERAL (SELECT jsonb_path_query_first(v.manifest, '$.tools[*] ? (@.name == $n)', jsonb_build_object('n', t.name)) AS def) d
	WHERE s.tenant_id = $1 AND d.def IS NOT NULL`

const (
	offeredForSources = offeredSelect + ` AND s.id = ANY($2) ORDER BY a.slug, t.name`
	offeredForAgent   = offeredSelect + ` AND s.id IN (SELECT source_id FROM agent_tool_sources WHERE tenant_id = $1 AND agent_id = $2) ORDER BY a.slug, t.name`
)

// offeredExternalSelect is the MCP counterpart of offeredSelect: a tool of an enabled MCP source whose server is not
// deleted, whose policy is not off, that is not waiting for review (R6) and was still listed by the last sync. Siblings
// carries every tool name of the server (filtered or not) because the model-visible name depends on the whole set.
const offeredExternalSelect = `SELECT t.id, s.id, m.id, m.slug, m.name, t.name, t.description, COALESCE(t.input_schema, '{}'::jsonb), t.policy,
		(SELECT array_agg(n.name ORDER BY n.name) FROM tools n WHERE n.source_id = t.source_id AND n.tenant_id = t.tenant_id),
		NULL::text[]` + offeredMCPFrom

const offeredMCPFrom = ` FROM tool_sources s
	JOIN mcp_servers m ON m.source_id = s.id AND m.tenant_id = s.tenant_id AND m.deleted_at IS NULL
	JOIN tools t ON t.source_id = s.id AND t.tenant_id = s.tenant_id AND t.policy <> 'off' AND NOT t.needs_review AND NOT t.missing
	WHERE s.tenant_id = $1 AND s.kind = 'mcp'`

const (
	offeredExternalForSources = offeredExternalSelect + ` AND s.id = ANY($2) ORDER BY m.slug, t.name`
	offeredExternalForAgent   = offeredExternalSelect + ` AND s.id IN (SELECT source_id FROM agent_tool_sources WHERE tenant_id = $1 AND agent_id = $2) ORDER BY m.slug, t.name`
)

// offeredComposioSelect is the Composio counterpart: the org's one connection offers its meta tools under their own
// names (R3), with the same review, missing and policy filters. There is no server row, so the source id stands in for
// the server id (a run keys its connection and its dropped state by it) and the toolkits ride along for the audit row.
const offeredComposioSelect = `SELECT t.id, s.id, s.id, 'composio', 'Composio', t.name, t.description, COALESCE(t.input_schema, '{}'::jsonb), t.policy,
		NULL::text[], c.toolkits` + offeredComposioFrom

const offeredComposioFrom = ` FROM tool_sources s
	JOIN composio_connections c ON c.source_id = s.id AND c.tenant_id = s.tenant_id
	JOIN tools t ON t.source_id = s.id AND t.tenant_id = s.tenant_id AND t.policy <> 'off' AND NOT t.needs_review AND NOT t.missing
	WHERE s.tenant_id = $1 AND s.kind = 'composio'`

const (
	offeredComposioForSources = offeredComposioSelect + ` AND s.id = ANY($2) ORDER BY t.name`
	offeredComposioForAgent   = offeredComposioSelect + ` AND s.id IN (SELECT source_id FROM agent_tool_sources WHERE tenant_id = $1 AND agent_id = $2) ORDER BY t.name`
)

// AgentSourceRepo stores which tool sources an Agent has enabled (agent_tool_sources) and reads the tools they
// offer; every method scopes by the tenant in ctx.
type AgentSourceRepo interface {
	LockAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) error
	List(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]uuid.UUID, error)
	Replace(ctx context.Context, db postgres.DBTX, agentID uuid.UUID, sourceIDs []uuid.UUID) error
	// DeleteForSource removes the source from every Agent of the tenant (a deleted MCP server leaves them).
	DeleteForSource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) error
	SourceStates(ctx context.Context, db postgres.DBTX, ids []uuid.UUID) ([]appmodel.SourceState, error)
	OfferedForSources(ctx context.Context, db postgres.DBTX, sourceIDs []uuid.UUID) ([]appmodel.OfferedAppTool, error)
	OfferedForAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]appmodel.OfferedAppTool, error)
	// OfferedExternalForSources and OfferedExternalForAgent are the same for MCP sources; ModelName is left for the service.
	OfferedExternalForSources(ctx context.Context, db postgres.DBTX, sourceIDs []uuid.UUID) ([]appmodel.OfferedExternalTool, error)
	OfferedExternalForAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]appmodel.OfferedExternalTool, error)
}

type agentSourceRepo struct{}

func NewAgentSourceRepo() AgentSourceRepo { return agentSourceRepo{} }

// LockAgent serializes whole-set replacements even when the Agent has no enabled sources yet.
func (agentSourceRepo) LockAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var id uuid.UUID
	err = db.QueryRow(ctx, `SELECT id FROM agents WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, tenantID, agentID).Scan(&id)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return errors.ErrAgentNotFound
	}
	if err != nil {
		return fmt.Errorf("lock agent tool sources: %w", err)
	}
	return nil
}

// List returns the Agent's source ids in a stable order.
func (agentSourceRepo) List(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]uuid.UUID, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT source_id FROM agent_tool_sources WHERE tenant_id = $1 AND agent_id = $2 ORDER BY source_id`, tenantID, agentID)
	if err != nil {
		return nil, fmt.Errorf("list agent tool sources: %w", err)
	}
	defer rows.Close()
	ids := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan agent tool source: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list agent tool sources: %w", err)
	}
	return ids, nil
}

// Replace makes sourceIDs the Agent's whole set. The composite foreign keys keep both the Agent and every source in
// the tenant; the caller has already refused anything else with a readable error.
func (agentSourceRepo) Replace(ctx context.Context, db postgres.DBTX, agentID uuid.UUID, sourceIDs []uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM agent_tool_sources WHERE tenant_id = $1 AND agent_id = $2`, tenantID, agentID); err != nil {
		return fmt.Errorf("clear agent tool sources: %w", err)
	}
	if len(sourceIDs) == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, `INSERT INTO agent_tool_sources (tenant_id, agent_id, source_id)
		SELECT $1, $2, unnest($3::uuid[]) ON CONFLICT (agent_id, source_id) DO NOTHING`, tenantID, agentID, sourceIDs); err != nil {
		return fmt.Errorf("set agent tool sources: %w", err)
	}
	return nil
}

func (agentSourceRepo) DeleteForSource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM agent_tool_sources WHERE tenant_id = $1 AND source_id = $2`, tenantID, sourceID); err != nil {
		return fmt.Errorf("remove tool source from agents: %w", err)
	}
	return nil
}

// SourceStates reports the ids that are tool sources of this tenant and whether they are live; another tenant's id is
// simply absent. An app source is live while its app is; an MCP source while its server is not deleted; a source of
// another kind (Composio) counts as live.
func (agentSourceRepo) SourceStates(ctx context.Context, db postgres.DBTX, ids []uuid.UUID) ([]appmodel.SourceState, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	// Lock in app-id order, including deleted apps, so validation observes a deletion that committed while waiting.
	// The locks also keep activation and policy edits from changing the cap calculation before replacement commits.
	// MCP servers are locked the same way (after the apps, by id): a server delete holds its row lock until it has
	// taken the source off every Agent, so a racing PUT cannot enable the source after that cleanup.
	rows, err := db.Query(ctx, `WITH locked_apps AS (
		SELECT id, tenant_id, deleted_at FROM apps
		WHERE tenant_id = $1 AND id IN (SELECT app_id FROM tool_sources WHERE tenant_id = $1 AND id = ANY($2))
		ORDER BY id FOR UPDATE
	), locked_mcp AS (
		SELECT id, source_id, tenant_id, deleted_at FROM mcp_servers
		WHERE tenant_id = $1 AND source_id = ANY($2)
		ORDER BY id FOR UPDATE
	)
		SELECT s.id, (s.app_id IS NULL OR a.deleted_at IS NULL) AND (m.id IS NULL OR m.deleted_at IS NULL)
		FROM tool_sources s
		LEFT JOIN locked_apps a ON a.id = s.app_id AND a.tenant_id = s.tenant_id
		LEFT JOIN locked_mcp m ON m.source_id = s.id AND m.tenant_id = s.tenant_id
		WHERE s.tenant_id = $1 AND s.id = ANY($2)`, tenantID, ids)
	if err != nil {
		return nil, fmt.Errorf("read tool source states: %w", err)
	}
	defer rows.Close()
	var states []appmodel.SourceState
	for rows.Next() {
		var state appmodel.SourceState
		if err := rows.Scan(&state.SourceID, &state.Live); err != nil {
			return nil, fmt.Errorf("scan tool source state: %w", err)
		}
		states = append(states, state)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read tool source states: %w", err)
	}
	return states, nil
}

func (agentSourceRepo) OfferedForSources(ctx context.Context, db postgres.DBTX, sourceIDs []uuid.UUID) ([]appmodel.OfferedAppTool, error) {
	return queryOffered(ctx, db, offeredForSources, sourceIDs)
}

func (agentSourceRepo) OfferedForAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]appmodel.OfferedAppTool, error) {
	return queryOffered(ctx, db, offeredForAgent, agentID)
}

// queryOffered runs one of the offered queries; its second argument is the sources or the Agent.
func queryOffered(ctx context.Context, db postgres.DBTX, query string, scope any) ([]appmodel.OfferedAppTool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, query, tenantID, scope)
	if err != nil {
		return nil, fmt.Errorf("list offered tools: %w", err)
	}
	defer rows.Close()
	offered := []appmodel.OfferedAppTool{}
	for rows.Next() {
		var tool appmodel.OfferedAppTool
		var def []byte
		var policy string
		if err := rows.Scan(&tool.AppID, &tool.AppSlug, &tool.AppName, &tool.AppVersion, &tool.BaseURL, &def, &tool.ToolID, &policy, &tool.OperatorPublic); err != nil {
			return nil, fmt.Errorf("scan offered tool: %w", err)
		}
		if err := json.Unmarshal(def, &tool.Tool); err != nil {
			return nil, fmt.Errorf("decode offered tool definition: %w", err)
		}
		tool.Policy = appmodel.Policy(policy)
		offered = append(offered, tool)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list offered tools: %w", err)
	}
	return offered, nil
}

func (agentSourceRepo) OfferedExternalForSources(ctx context.Context, db postgres.DBTX, sourceIDs []uuid.UUID) ([]appmodel.OfferedExternalTool, error) {
	return queryOfferedExternalAll(ctx, db, offeredExternalForSources, offeredComposioForSources, sourceIDs)
}

func (agentSourceRepo) OfferedExternalForAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]appmodel.OfferedExternalTool, error) {
	return queryOfferedExternalAll(ctx, db, offeredExternalForAgent, offeredComposioForAgent, agentID)
}

// queryOfferedExternalAll lists the MCP tools, then the Composio ones: the toolset sorts again, but the cap and the audit
// see one stable order.
func queryOfferedExternalAll(ctx context.Context, db postgres.DBTX, mcpQuery, composioQuery string, scope any) ([]appmodel.OfferedExternalTool, error) {
	offered, err := queryOfferedExternal(ctx, db, mcpQuery, scope, appmodel.SourceKindMCP)
	if err != nil {
		return nil, err
	}
	composio, err := queryOfferedExternal(ctx, db, composioQuery, scope, appmodel.SourceKindComposio)
	if err != nil {
		return nil, err
	}
	return append(offered, composio...), nil
}

func queryOfferedExternal(ctx context.Context, db postgres.DBTX, query string, scope any, kind appmodel.SourceKind) ([]appmodel.OfferedExternalTool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, query, tenantID, scope)
	if err != nil {
		return nil, fmt.Errorf("list offered external tools: %w", err)
	}
	defer rows.Close()
	offered := []appmodel.OfferedExternalTool{}
	for rows.Next() {
		tool := appmodel.OfferedExternalTool{Kind: kind}
		var policy string
		var toolkits []string
		if err := rows.Scan(&tool.ToolID, &tool.SourceID, &tool.ServerID, &tool.ServerSlug, &tool.ServerName, &tool.Name,
			&tool.Description, &tool.InputSchema, &policy, &tool.SiblingNames, &toolkits); err != nil {
			return nil, fmt.Errorf("scan offered external tool: %w", err)
		}
		tool.Policy, tool.Toolkits = appmodel.Policy(policy), toolkits
		offered = append(offered, tool)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list offered external tools: %w", err)
	}
	return offered, nil
}
