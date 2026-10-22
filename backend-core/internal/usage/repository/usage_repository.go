package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

const entryColumns = `call_key, tenant_id, run_id, conversation_id, step, provider_id, provider, model_ref, role,
	input_tokens, output_tokens, cached_tokens, reasoning_tokens, attempts, cost_usd::float8, cost_source, outcome,
	error_code, duration_ms, ttft_ms, request_id, created_at`

// UsageRepo stores the LLM cost ledger. The …AcrossTenants method is for the platform budget only (R1); every other
// read is scoped by the tenant in ctx.
type UsageRepo interface {
	// InsertEntry is ON CONFLICT (call_key) DO NOTHING; inserted=false for a repeat (R4).
	InsertEntry(ctx context.Context, db postgres.DBTX, e model.Entry) (inserted bool, err error)
	// SumCostAcrossTenants sums cost_usd (NULL as 0) and counts NULL-cost rows in [from, to).
	SumCostAcrossTenants(ctx context.Context, db postgres.DBTX, from, to time.Time) (costUSD float64, unpriced int64, err error)
	ListByRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]model.Entry, error)
	SumByRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (costUSD float64, unpriced int64, err error)
}

type usageRepo struct{}

func NewUsageRepo() UsageRepo { return usageRepo{} }

func (usageRepo) InsertEntry(ctx context.Context, db postgres.DBTX, e model.Entry) (bool, error) {
	tag, err := db.Exec(ctx, `INSERT INTO llm_usage (call_key, tenant_id, run_id, conversation_id, step, provider_id, provider,
		model_ref, role, input_tokens, output_tokens, cached_tokens, reasoning_tokens, attempts, cost_usd, cost_source, outcome,
		error_code, duration_ms, ttft_ms, request_id, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)
		ON CONFLICT (call_key) DO NOTHING`,
		e.CallKey, e.TenantID, e.RunID, e.ConversationID, e.Step, e.ProviderID, e.Provider,
		e.ModelRef, e.Role, e.InputTokens, e.OutputTokens, e.CachedTokens, e.ReasoningTokens, e.Attempts, e.CostUSD, string(e.CostSource), e.Outcome,
		e.ErrorCode, e.DurationMS, e.TTFTMS, e.RequestID, e.CreatedAt)
	if err != nil {
		return false, fmt.Errorf("insert llm usage: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (usageRepo) SumCostAcrossTenants(ctx context.Context, db postgres.DBTX, from, to time.Time) (float64, int64, error) {
	var cost float64
	var unpriced int64
	err := db.QueryRow(ctx, `SELECT COALESCE(sum(cost_usd), 0)::float8, count(*) FILTER (WHERE cost_usd IS NULL)
		FROM llm_usage WHERE created_at >= $1 AND created_at < $2`, from, to).Scan(&cost, &unpriced)
	if err != nil {
		return 0, 0, fmt.Errorf("sum llm usage across tenants: %w", err)
	}
	return cost, unpriced, nil
}

func (usageRepo) ListByRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]model.Entry, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+entryColumns+` FROM llm_usage WHERE run_id = $1 AND tenant_id = $2
		ORDER BY step, created_at, call_key`, runID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list llm usage by run: %w", err)
	}
	defer rows.Close()
	entries := []model.Entry{}
	for rows.Next() {
		var e model.Entry
		var source string
		if err := rows.Scan(&e.CallKey, &e.TenantID, &e.RunID, &e.ConversationID, &e.Step, &e.ProviderID, &e.Provider, &e.ModelRef, &e.Role,
			&e.InputTokens, &e.OutputTokens, &e.CachedTokens, &e.ReasoningTokens, &e.Attempts, &e.CostUSD, &source, &e.Outcome,
			&e.ErrorCode, &e.DurationMS, &e.TTFTMS, &e.RequestID, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan llm usage: %w", err)
		}
		e.CostSource = model.CostSource(source)
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (usageRepo) SumByRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (float64, int64, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, 0, err
	}
	var cost float64
	var unpriced int64
	err = db.QueryRow(ctx, `SELECT COALESCE(sum(cost_usd), 0)::float8, count(*) FILTER (WHERE cost_usd IS NULL)
		FROM llm_usage WHERE run_id = $1 AND tenant_id = $2`, runID, tenantID).Scan(&cost, &unpriced)
	if err != nil {
		return 0, 0, fmt.Errorf("sum llm usage by run: %w", err)
	}
	return cost, unpriced, nil
}
