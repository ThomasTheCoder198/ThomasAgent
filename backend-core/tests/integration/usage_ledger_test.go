package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	llmrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

var ledgerDay = time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)

func ledgerEntry(key, tenantID string, at time.Time, cost *float64) usagemodel.Entry {
	source := usagemodel.CostSourceProvider
	if cost == nil {
		source = usagemodel.CostSourceUnknown
	}
	return usagemodel.Entry{
		CallKey: key, TenantID: tenantID, Provider: "openrouter", ModelRef: "vendor/model", Role: "chat",
		Attempts: 1, CostUSD: cost, CostSource: source, Outcome: usagemodel.OutcomeSuccess, CreatedAt: at,
	}
}

func costPtr(v float64) *float64 { return &v }

func TestUsageRepo_InsertIsIdempotent(t *testing.T) {
	pool := pgtest.Start(t)
	repo := usagerepository.NewUsageRepo()
	ctx := context.Background()
	entry := ledgerEntry("run:r1:c1", tenant.PlatformID, ledgerDay, costPtr(0.01))

	inserted, err := repo.InsertEntry(ctx, pool, entry)
	require.NoError(t, err)
	require.True(t, inserted)
	inserted, err = repo.InsertEntry(ctx, pool, entry)
	require.NoError(t, err)
	require.False(t, inserted, "the same call_key is a repeat, not a second charge")

	var rows int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM llm_usage WHERE call_key = $1`, entry.CallKey).Scan(&rows))
	require.Equal(t, 1, rows)
}

func TestUsageRepo_SumAcrossTenantsHalfOpen(t *testing.T) {
	pool := pgtest.Start(t)
	repo := usagerepository.NewUsageRepo()
	ctx := context.Background()
	from, to := ledgerDay, ledgerDay.Add(24*time.Hour)
	for _, entry := range []usagemodel.Entry{
		ledgerEntry("k-before", tenant.PlatformID, from.Add(-time.Second), costPtr(100)),
		ledgerEntry("k-from", tenant.PlatformID, from, costPtr(1.5)),
		ledgerEntry("k-last", "org-a", to.Add(-time.Microsecond), costPtr(0.25)),
		ledgerEntry("k-to", "org-a", to, costPtr(100)),
		ledgerEntry("k-unknown", "org-b", from.Add(time.Hour), nil),
	} {
		_, err := repo.InsertEntry(ctx, pool, entry)
		require.NoError(t, err)
	}

	cost, unpriced, err := repo.SumCostAcrossTenants(ctx, pool, from, to)

	require.NoError(t, err)
	require.InDelta(t, 1.75, cost, 1e-9, "the half-open range keeps `from` and drops `to`; NULL adds 0")
	require.EqualValues(t, 1, unpriced)
}

func TestUsageRepo_ListByRunIsTenantScoped(t *testing.T) {
	pool := pgtest.Start(t)
	repo := usagerepository.NewUsageRepo()
	runID := uuid.New()
	entry := ledgerEntry("run:a:c1", "org-a", ledgerDay, costPtr(0.5))
	entry.RunID = &runID
	unpriced := ledgerEntry("run:a:c2", "org-a", ledgerDay.Add(time.Second), nil)
	unpriced.RunID = &runID
	for _, e := range []usagemodel.Entry{entry, unpriced} {
		_, err := repo.InsertEntry(context.Background(), pool, e)
		require.NoError(t, err)
	}

	own, err := repo.ListByRun(orgContext("org-a"), pool, runID)
	require.NoError(t, err)
	require.Len(t, own, 2)
	require.Equal(t, "run:a:c1", own[0].CallKey)
	require.Nil(t, own[1].CostUSD, "NULL stays nil when read back")
	cost, unknown, err := repo.SumByRun(orgContext("org-a"), pool, runID)
	require.NoError(t, err)
	require.InDelta(t, 0.5, cost, 1e-9)
	require.EqualValues(t, 1, unknown)

	other, err := repo.ListByRun(orgContext("org-b"), pool, runID)
	require.NoError(t, err)
	require.Empty(t, other, "org B must not see org A's calls")
	cost, unknown, err = repo.SumByRun(orgContext("org-b"), pool, runID)
	require.NoError(t, err)
	require.Zero(t, cost)
	require.Zero(t, unknown)

	_, err = repo.ListByRun(context.Background(), pool, runID)
	require.Error(t, err, "no tenant in ctx is refused, never read as 'all'")
}

// Both directions run on the throwaway container of pgtest, never on a dev database. The rollback goes to the migration
// before the usage one by name (like TestChatMigration_DownAndUpAgain), so a migration added later never breaks it.
func TestUsageMigration_DownAndUpAgain(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := context.Background()
	url := pool.Config().ConnString()
	present := func(table string) bool {
		var found bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&found))
		return found
	}
	runCostColumn := func() bool {
		var found bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_name = 'runs' AND column_name = 'cost_usd')`).Scan(&found))
		return found
	}
	ledgerTables := []string{"llm_usage", "budget_limits", "budget_overrides"}

	for _, table := range ledgerTables {
		require.True(t, present(table), table)
	}
	require.True(t, runCostColumn())

	require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, runsModelMigration))
	for _, table := range ledgerTables {
		require.False(t, present(table), table)
	}
	require.False(t, runCostColumn())
	require.True(t, present("runs"), "only the usage migration is rolled back")

	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	for _, table := range ledgerTables {
		require.True(t, present(table), table)
	}
	require.True(t, runCostColumn())
}

// seedPricedModel inserts a platform provider with one model; a nil price is stored as NULL.
func seedPricedModel(t *testing.T, pool postgres.DBTX, modelRef string, in, out *float64) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var providerID uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO providers (tenant_id, kind, name) VALUES ($1, 'openrouter', $2) RETURNING id`,
		tenant.PlatformID, "p-"+modelRef).Scan(&providerID))
	_, err := pool.Exec(ctx, `INSERT INTO models (tenant_id, provider_id, model_ref, display_name, input_price_per_mtok, output_price_per_mtok)
		VALUES ($1, $2, $3, $3, $4, $5)`, tenant.PlatformID, providerID, modelRef, in, out)
	require.NoError(t, err)
	return providerID
}

func TestLLMModelRepo_PriceForReadsThePlatformModelPrice(t *testing.T) {
	pool := pgtest.Start(t)
	models := llmrepository.NewLLMModelRepo(llmrepository.NewProviderRepo())
	ctx := context.Background()
	priced := seedPricedModel(t, pool, "vendor/priced", costPtr(2), costPtr(8))
	halfPriced := seedPricedModel(t, pool, "vendor/half", costPtr(2), nil)

	in, out, ok, err := models.PriceFor(ctx, pool, tenant.PlatformID, priced, "vendor/priced")
	require.NoError(t, err)
	require.True(t, ok)
	require.InDelta(t, 2, in, 1e-9)
	require.InDelta(t, 8, out, 1e-9)

	_, _, ok, err = models.PriceFor(ctx, pool, tenant.PlatformID, halfPriced, "vendor/half")
	require.NoError(t, err)
	require.False(t, ok, "one NULL price means the cost is unknown")
	_, _, ok, err = models.PriceFor(ctx, pool, tenant.PlatformID, priced, "vendor/missing")
	require.NoError(t, err)
	require.False(t, ok, "an unknown model ref is not an error")
	_, _, ok, err = models.PriceFor(ctx, pool, "org-a", priced, "vendor/priced")
	require.NoError(t, err)
	require.False(t, ok, "the tenant is part of the lookup")
}

func TestLedger_PricesFromTheModelsTableAndStoresIt(t *testing.T) {
	pool := pgtest.Start(t)
	models := llmrepository.NewLLMModelRepo(llmrepository.NewProviderRepo())
	repo := usagerepository.NewUsageRepo()
	now := func() time.Time { return ledgerDay.Add(time.Hour) }
	ledger := usageservice.NewLedgerService(pool, repo, usageservice.NewModelPriceLookup(pool, models), now)
	providerID := seedPricedModel(t, pool, "vendor/priced", costPtr(2), costPtr(8))
	unpricedID := seedPricedModel(t, pool, "vendor/unpriced", nil, nil)
	runID := uuid.New()
	ctx := orgContext("org-a")
	call := usageservice.LedgerCall{
		CallKey: "run:x:c1", RunID: &runID, ProviderID: &providerID, Provider: "openrouter", ModelRef: "vendor/priced", Role: "chat",
		Usage: genkitx.Usage{InputTokens: 1000, OutputTokens: 500}, KeyOwnerTenantID: tenant.PlatformID,
	}

	entry, recorded, err := ledger.Record(ctx, call)
	require.NoError(t, err)
	require.True(t, recorded)
	require.Equal(t, usagemodel.CostSourcePriceTable, entry.CostSource)
	require.InDelta(t, 0.006, *entry.CostUSD, 1e-9)

	call.CallKey, call.ProviderID, call.ModelRef = "run:x:c2", &unpricedID, "vendor/unpriced"
	entry, _, err = ledger.Record(ctx, call)
	require.NoError(t, err)
	require.Equal(t, usagemodel.CostSourceUnknown, entry.CostSource)
	require.Nil(t, entry.CostUSD)

	call.CallKey, call.KeyOwnerTenantID = "run:x:c3", "org-a"
	_, recorded, err = ledger.Record(ctx, call)
	require.NoError(t, err)
	require.False(t, recorded)

	cost, unpriced, err := repo.SumByRun(ctx, pool, runID)
	require.NoError(t, err)
	require.InDelta(t, 0.006, cost, 1e-9, "the ledger sum equals the returned entry")
	require.EqualValues(t, 1, unpriced)
	var rows int
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM llm_usage WHERE run_id = $1`, runID).Scan(&rows))
	require.Equal(t, 2, rows, "the org-key call (D6) left no row")
}
