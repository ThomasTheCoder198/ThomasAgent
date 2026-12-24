package repository

import (
	"context"
	"fmt"

	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/orgsql"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type RefreshRepo interface {
	RefreshCandidates(context.Context, postgres.DBTX) ([]mcpmodel.RefreshCandidate, error)
}

type refreshRepo struct{}

func NewMCPRefreshRepo() RefreshRepo { return refreshRepo{} }

func (refreshRepo) RefreshCandidates(ctx context.Context, db postgres.DBTX) ([]mcpmodel.RefreshCandidate, error) {
	// This system-level read only locates work; each refresh re-reads the live row in its own tenant context. An OAuth
	// server that needs authorization is skipped (R10): without a working grant every probe would fail again; the
	// operator's reconnect resets its status, which puts it back in the list.
	rows, err := db.Query(ctx, `SELECT tenant_id, id FROM mcp_servers
			WHERE deleted_at IS NULL AND NOT (auth_kind = $1 AND status = $2)
			AND EXISTS (SELECT 1 FROM organizations o WHERE o.id = mcp_servers.tenant_id AND `+orgsql.Live+`)
			ORDER BY tenant_id, id`, mcpmodel.AuthOAuth, mcpmodel.StatusAuthRequired)
	if err != nil {
		return nil, fmt.Errorf("list mcp refresh candidates: %w", err)
	}
	defer rows.Close()
	items := make([]mcpmodel.RefreshCandidate, 0)
	for rows.Next() {
		var item mcpmodel.RefreshCandidate
		if err := rows.Scan(&item.TenantID, &item.ServerID); err != nil {
			return nil, fmt.Errorf("scan mcp refresh candidate: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mcp refresh candidates: %w", err)
	}
	return items, nil
}
