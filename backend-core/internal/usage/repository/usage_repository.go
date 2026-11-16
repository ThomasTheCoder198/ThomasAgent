package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	conversationmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

const entryColumns = `call_key, tenant_id, run_id, conversation_id, step, provider_id, provider, model_ref, role,
	input_tokens, output_tokens, cached_tokens, reasoning_tokens, attempts, cost_usd::float8, cost_source, outcome,
	error_code, duration_ms, ttft_ms, request_id, created_at`

const usageUTCZone = "UTC"

// UsageRepo stores the LLM cost ledger. The …AcrossTenants method is for the platform budget only (R1); every other
// read is scoped by the tenant in ctx.
type UsageRepo interface {
	// InsertEntry is ON CONFLICT (call_key) DO NOTHING; inserted=false for a repeat (R4).
	InsertEntry(ctx context.Context, db postgres.DBTX, e model.Entry) (inserted bool, err error)
	// SumCostAcrossTenants sums cost_usd (NULL as 0) and counts NULL-cost rows in [from, to).
	SumCostAcrossTenants(ctx context.Context, db postgres.DBTX, from, to time.Time) (costUSD float64, unpriced int64, err error)
	// SumCostForTenant is SumCostAcrossTenants for one org: the org budget's spend. The tenant is an argument the
	// budget service takes from ctx, never from a request field.
	SumCostForTenant(ctx context.Context, db postgres.DBTX, tenantID string, from, to time.Time) (costUSD float64, unpriced int64, err error)
	ListByRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]model.Entry, error)
	SumByRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (costUSD float64, unpriced int64, err error)
	SummaryAcrossTenants(ctx context.Context, db postgres.DBTX, from, to time.Time, orgID string) (model.Summary, error)
}

type usageRepo struct{}

func NewUsageRepo() UsageRepo { return usageRepo{} }

func (usageRepo) InsertEntry(ctx context.Context, db postgres.DBTX, e model.Entry) (bool, error) {
	// Erase holds the visitor FOR UPDATE before clearing usage. A key-share lock keeps the insert before that clear,
	// or rechecks the visitor after a concurrent deletion and stores NULL; costs remain independent of visitor lifetime.
	tag, err := db.Exec(ctx, `INSERT INTO llm_usage (call_key, tenant_id, run_id, conversation_id, step, provider_id, provider,
		model_ref, role, input_tokens, output_tokens, cached_tokens, reasoning_tokens, attempts, cost_usd, cost_source, outcome,
		error_code, duration_ms, ttft_ms, request_id, created_at, widget_id, visitor_id, mcp_key_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,
			(SELECT id FROM widget_visitors WHERE id = $24::text AND tenant_id = $2 FOR KEY SHARE), $25)
		ON CONFLICT (call_key) DO NOTHING`,
		e.CallKey, e.TenantID, e.RunID, e.ConversationID, e.Step, e.ProviderID, e.Provider,
		e.ModelRef, e.Role, e.InputTokens, e.OutputTokens, e.CachedTokens, e.ReasoningTokens, e.Attempts, e.CostUSD, string(e.CostSource), e.Outcome,
		e.ErrorCode, e.DurationMS, e.TTFTMS, e.RequestID, e.CreatedAt, e.WidgetID, nullIfEmpty(e.VisitorID), e.MCPKeyID)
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

func (usageRepo) SumCostForTenant(ctx context.Context, db postgres.DBTX, tenantID string, from, to time.Time) (float64, int64, error) {
	var cost float64
	var unpriced int64
	err := db.QueryRow(ctx, `SELECT COALESCE(sum(cost_usd), 0)::float8, count(*) FILTER (WHERE cost_usd IS NULL)
		FROM llm_usage WHERE tenant_id = $1 AND created_at >= $2 AND created_at < $3`, tenantID, from, to).Scan(&cost, &unpriced)
	if err != nil {
		return 0, 0, fmt.Errorf("sum llm usage for tenant: %w", err)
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

// SummaryAcrossTenants is the UsageService-only cross-tenant aggregate (R1); orgID, when present, is an explicit filter.
func (usageRepo) SummaryAcrossTenants(ctx context.Context, db postgres.DBTX, from, to time.Time, orgID string) (model.Summary, error) {
	summary := model.Summary{From: from, To: to}
	summary.ByDay = []model.DayRow{}
	summary.ByModel = []model.ModelRow{}
	summary.ByRole = []model.RoleRow{}
	summary.Tools = []model.ToolRow{}
	var err error
	summary.TotalCostUSD, summary.UnpricedCalls, err = summaryTotals(ctx, db, from, to, orgID)
	if err != nil {
		return model.Summary{}, err
	}
	summary.ByDay, err = summaryByDay(ctx, db, from, to, orgID)
	if err != nil {
		return model.Summary{}, err
	}
	summary.ByModel, err = summaryByModel(ctx, db, from, to, orgID)
	if err != nil {
		return model.Summary{}, err
	}
	summary.ByRole, err = summaryByRole(ctx, db, from, to, orgID)
	if err != nil {
		return model.Summary{}, err
	}
	summary.Tools, err = summaryTools(ctx, db, from, to, orgID)
	if err != nil {
		return model.Summary{}, err
	}
	return summary, nil
}

const usageFilter = "created_at >= $1 AND created_at < $2 AND ($3 = '' OR tenant_id = $3)"
const usageP95Quantile = 0.95

func summaryTotals(ctx context.Context, db postgres.DBTX, from, to time.Time, orgID string) (float64, int64, error) {
	var cost float64
	var unpriced int64
	err := db.QueryRow(ctx, `SELECT COALESCE(sum(cost_usd), 0)::float8, count(*) FILTER (WHERE cost_usd IS NULL) FROM llm_usage WHERE `+usageFilter, from, to, orgID).Scan(&cost, &unpriced)
	if err != nil {
		return 0, 0, fmt.Errorf("sum usage summary: %w", err)
	}
	return cost, unpriced, nil
}

func summaryByDay(ctx context.Context, db postgres.DBTX, from, to time.Time, orgID string) ([]model.DayRow, error) {
	rows, err := db.Query(ctx, `SELECT date_trunc('day', created_at AT TIME ZONE $4) AT TIME ZONE $4, COALESCE(sum(cost_usd), 0)::float8,
  sum(input_tokens), sum(output_tokens), count(*) FROM llm_usage WHERE `+usageFilter+` GROUP BY 1 ORDER BY 1`, from, to, orgID, usageUTCZone)
	if err != nil {
		return nil, fmt.Errorf("query usage by day: %w", err)
	}
	defer rows.Close()
	result := []model.DayRow{}
	for rows.Next() {
		var row model.DayRow
		if err := rows.Scan(&row.Day, &row.CostUSD, &row.InputTokens, &row.OutputTokens, &row.Calls); err != nil {
			return nil, fmt.Errorf("scan usage by day: %w", err)
		}
		row.Day = row.Day.UTC()
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usage by day: %w", err)
	}
	return result, nil
}

func summaryByModel(ctx context.Context, db postgres.DBTX, from, to time.Time, orgID string) ([]model.ModelRow, error) {
	rows, err := db.Query(ctx, `SELECT provider, model_ref, COALESCE(sum(cost_usd), 0)::float8, count(*), count(*) FILTER (WHERE outcome = $5),
  COALESCE(floor(percentile_cont($4) WITHIN GROUP (ORDER BY duration_ms)), 0)::bigint FROM llm_usage WHERE `+usageFilter+` GROUP BY provider, model_ref ORDER BY provider, model_ref`, from, to, orgID, usageP95Quantile, model.OutcomeError)
	if err != nil {
		return nil, fmt.Errorf("query usage by model: %w", err)
	}
	defer rows.Close()
	result := []model.ModelRow{}
	for rows.Next() {
		var row model.ModelRow
		if err := rows.Scan(&row.Provider, &row.ModelRef, &row.CostUSD, &row.Calls, &row.ErrorCalls, &row.P95DurationMS); err != nil {
			return nil, fmt.Errorf("scan usage by model: %w", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usage by model: %w", err)
	}
	return result, nil
}

func summaryByRole(ctx context.Context, db postgres.DBTX, from, to time.Time, orgID string) ([]model.RoleRow, error) {
	rows, err := db.Query(ctx, `SELECT role, COALESCE(sum(cost_usd), 0)::float8, count(*) FROM llm_usage WHERE `+usageFilter+` GROUP BY role ORDER BY role`, from, to, orgID)
	if err != nil {
		return nil, fmt.Errorf("query usage by role: %w", err)
	}
	defer rows.Close()
	result := []model.RoleRow{}
	for rows.Next() {
		var row model.RoleRow
		if err := rows.Scan(&row.Role, &row.CostUSD, &row.Calls); err != nil {
			return nil, fmt.Errorf("scan usage by role: %w", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usage by role: %w", err)
	}
	return result, nil
}

func summaryTools(ctx context.Context, db postgres.DBTX, from, to time.Time, orgID string) ([]model.ToolRow, error) {
	rows, err := db.Query(ctx, `SELECT s.name, count(*), count(*) FILTER (WHERE s.outcome = $4) FROM run_steps s
  WHERE s.kind = $5 AND s.started_at >= $1 AND s.started_at < $2
  AND ($3 = '' OR s.tenant_id = $3) GROUP BY s.name ORDER BY s.name`, from, to, orgID, model.OutcomeError, conversationmodel.StepKindTool)
	if err != nil {
		return nil, fmt.Errorf("query usage by tool: %w", err)
	}
	defer rows.Close()
	result := []model.ToolRow{}
	for rows.Next() {
		var row model.ToolRow
		if err := rows.Scan(&row.Tool, &row.Calls, &row.Errors); err != nil {
			return nil, fmt.Errorf("scan usage by tool: %w", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usage by tool: %w", err)
	}
	return result, nil
}

// nullIfEmpty stores "no visitor" as NULL, so the insert's visitor lookup finds nothing for an app run.
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
