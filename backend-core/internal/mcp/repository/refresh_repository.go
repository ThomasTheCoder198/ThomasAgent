package repository

import (
	"context"
	"fmt"

	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type RefreshRepo interface {
	RefreshCandidates(context.Context, postgres.DBTX) ([]mcpmodel.RefreshCandidate, error)
}

type refreshRepo struct{}

func NewMCPRefreshRepo() RefreshRepo { return refreshRepo{} }

func (refreshRepo) RefreshCandidates(ctx context.Context, db postgres.DBTX) ([]mcpmodel.RefreshCandidate, error) {
	// This system-level read only locates work; each refresh re-reads the live row in its own tenant context.
	rows, err := db.Query(ctx, `SELECT tenant_id, id FROM mcp_servers WHERE deleted_at IS NULL ORDER BY tenant_id, id`)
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
