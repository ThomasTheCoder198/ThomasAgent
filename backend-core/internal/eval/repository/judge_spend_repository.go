// Package repository holds the SQL of `core eval`: the read of what one eval run's judge calls cost.
package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// JudgeSpendRepo reads the eval_judge ledger rows one eval run wrote. The tenant is always the one in ctx.
type JudgeSpendRepo interface {
	// JudgeSpend sums cost_usd (NULL as 0) of the rows with no run whose call key names evalRunID.
	JudgeSpend(ctx context.Context, db postgres.DBTX, evalRunID uuid.UUID) (float64, error)
}

type judgeSpendRepo struct{}

func NewJudgeSpendRepo() JudgeSpendRepo { return judgeSpendRepo{} }

func (judgeSpendRepo) JudgeSpend(ctx context.Context, db postgres.DBTX, evalRunID uuid.UUID) (float64, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var spent float64
	err = db.QueryRow(ctx, `SELECT COALESCE(sum(cost_usd), 0)::float8 FROM llm_usage
		WHERE tenant_id = $1 AND role = $2 AND run_id IS NULL AND starts_with(call_key, $3)`,
		tenantID, llmmodel.RoleEvalJudge, model.JudgeKeyPrefix+evalRunID.String()+":").Scan(&spent)
	if err != nil {
		return 0, fmt.Errorf("sum eval judge spend: %w", err)
	}
	return spent, nil
}
