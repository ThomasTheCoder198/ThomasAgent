package main

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
)

// agentLookup is the AgentReader of the services that only need the Agent row (Custom Apps, widgets, the MCP server): a
// tenant-scoped read that is AGENT_NOT_FOUND for another org's id, without the ragx KB lookup the agent service also
// makes.
type agentLookup struct {
	pool *pgxpool.Pool
	repo agentrepository.AgentRepo
}

func (a agentLookup) Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	return a.repo.GetAgent(ctx, a.pool, id)
}
