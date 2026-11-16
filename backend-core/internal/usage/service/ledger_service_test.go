package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

var fixedNow = time.Date(2026, time.October, 21, 10, 30, 0, 0, time.UTC)

type fakeUsageRepo struct {
	inserted   []model.Entry
	insertedOK bool
	insertErr  error
}

func (f *fakeUsageRepo) InsertEntry(_ context.Context, _ postgres.DBTX, e model.Entry) (bool, error) {
	f.inserted = append(f.inserted, e)
	return f.insertedOK, f.insertErr
}

func (*fakeUsageRepo) SumCostForTenant(context.Context, postgres.DBTX, string, time.Time, time.Time) (float64, int64, error) {
	return 0, 0, nil
}

func (*fakeUsageRepo) SumCostAcrossTenants(context.Context, postgres.DBTX, time.Time, time.Time) (float64, int64, error) {
	return 0, 0, nil
}

func (*fakeUsageRepo) ListByRun(context.Context, postgres.DBTX, uuid.UUID) ([]model.Entry, error) {
	return nil, nil
}

func (*fakeUsageRepo) SummaryAcrossTenants(context.Context, postgres.DBTX, time.Time, time.Time, string) (model.Summary, error) {
	return model.Summary{}, nil
}

func (*fakeUsageRepo) SumByRun(context.Context, postgres.DBTX, uuid.UUID) (float64, int64, error) {
	return 0, 0, nil
}

type fakePrices struct {
	in, out float64
	ok      bool
	calls   int
}

func (f *fakePrices) PriceFor(context.Context, uuid.UUID, string) (float64, float64, bool, error) {
	f.calls++
	return f.in, f.out, f.ok, nil
}

type ledgerFixture struct {
	ledger LedgerService
	repo   *fakeUsageRepo
	prices *fakePrices
}

func newLedgerFixture(prices *fakePrices) ledgerFixture {
	repo := &fakeUsageRepo{insertedOK: true}
	return ledgerFixture{
		ledger: NewLedgerService(nil, repo, prices, func() time.Time { return fixedNow }),
		repo:   repo,
		prices: prices,
	}
}

func platformCtx() context.Context { return tenant.WithID(context.Background(), tenant.PlatformID) }

func ptr[T any](v T) *T { return &v }

func baseCall() LedgerCall {
	providerID := uuid.New()
	return LedgerCall{
		CallKey: "run:r1:c1", ProviderID: &providerID, Provider: "openrouter", ModelRef: "vendor/model", Role: "chat",
		KeyOwnerTenantID: tenant.PlatformID,
	}
}

func TestLedger_ProviderCostWins(t *testing.T) {
	f := newLedgerFixture(&fakePrices{in: 2, out: 8, ok: true})
	call := baseCall()
	call.Usage = genkitx.Usage{InputTokens: 1000, OutputTokens: 500, CostUSD: ptr(0.0123)}

	entry, recorded, err := f.ledger.Record(platformCtx(), call)

	require.NoError(t, err)
	require.True(t, recorded)
	require.Equal(t, model.CostSourceProvider, entry.CostSource)
	require.NotNil(t, entry.CostUSD)
	require.InDelta(t, 0.0123, *entry.CostUSD, 1e-12)
	require.Zero(t, f.prices.calls, "a provider cost needs no price lookup")
}

func TestLedger_PriceTableWhenProviderSilent(t *testing.T) {
	f := newLedgerFixture(&fakePrices{in: 2, out: 8, ok: true})
	call := baseCall()
	call.Usage = genkitx.Usage{InputTokens: 1000, OutputTokens: 500}

	entry, _, err := f.ledger.Record(platformCtx(), call)

	require.NoError(t, err)
	require.Equal(t, model.CostSourcePriceTable, entry.CostSource)
	require.NotNil(t, entry.CostUSD)
	require.InDelta(t, 0.006, *entry.CostUSD, 1e-9)
}

func TestLedger_CostIsRoundedToTheColumnScale(t *testing.T) {
	cases := map[string]struct {
		usage genkitx.Usage
		want  float64
	}{
		"provider cost rounds up at half a micro-dollar": {usage: genkitx.Usage{CostUSD: ptr(0.0000005)}, want: 0.000001},
		"provider cost below half rounds to zero":        {usage: genkitx.Usage{CostUSD: ptr(0.00000049)}, want: 0},
		"price table cost is rounded too":                {usage: genkitx.Usage{InputTokens: 1, OutputTokens: 1}, want: 0.00001},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newLedgerFixture(&fakePrices{in: 3.3, out: 6.6, ok: true})
			call := baseCall()
			call.Usage = tc.usage

			entry, _, err := f.ledger.Record(platformCtx(), call)

			require.NoError(t, err)
			require.NotNil(t, entry.CostUSD)
			require.Equal(t, tc.want, *entry.CostUSD, "the returned cost must equal what numeric(14,6) stores")
			require.Equal(t, *entry.CostUSD, *f.repo.inserted[0].CostUSD)
		})
	}
}

func TestLedger_DoesNotAliasTheCallersCostPointer(t *testing.T) {
	f := newLedgerFixture(&fakePrices{})
	call := baseCall()
	call.Usage = genkitx.Usage{CostUSD: ptr(0.5)}

	entry, _, err := f.ledger.Record(platformCtx(), call)

	require.NoError(t, err)
	require.NotSame(t, call.Usage.CostUSD, entry.CostUSD)
}

func TestLedger_UnknownCostIsNullNotZero(t *testing.T) {
	f := newLedgerFixture(&fakePrices{ok: false})
	call := baseCall()
	call.Usage = genkitx.Usage{InputTokens: 1000, OutputTokens: 500}

	entry, recorded, err := f.ledger.Record(platformCtx(), call)

	require.NoError(t, err)
	require.True(t, recorded)
	require.Equal(t, model.CostSourceUnknown, entry.CostSource)
	require.Nil(t, entry.CostUSD, "an unpriced call must stay NULL, never 0")
	require.Len(t, f.repo.inserted, 1)
	require.Nil(t, f.repo.inserted[0].CostUSD)
}

func TestLedger_UnknownCostWithoutAProviderIDSkipsTheLookup(t *testing.T) {
	f := newLedgerFixture(&fakePrices{in: 2, out: 8, ok: true})
	call := baseCall()
	call.ProviderID = nil

	entry, _, err := f.ledger.Record(platformCtx(), call)

	require.NoError(t, err)
	require.Equal(t, model.CostSourceUnknown, entry.CostSource)
	require.Nil(t, entry.CostUSD)
	require.Zero(t, f.prices.calls)
}

func TestLedger_OutcomeAndAttempts(t *testing.T) {
	cases := map[string]struct {
		errorCode string
		attempts  int
		outcome   string
		stored    int
	}{
		"success keeps the attempts": {errorCode: "", attempts: 3, outcome: model.OutcomeSuccess, stored: 3},
		"error code means error":     {errorCode: "PROVIDER_UNAVAILABLE", attempts: 2, outcome: model.OutcomeError, stored: 2},
		"zero attempts stored as 1":  {errorCode: "", attempts: 0, outcome: model.OutcomeSuccess, stored: 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newLedgerFixture(&fakePrices{})
			call := baseCall()
			call.ErrorCode, call.Attempts = tc.errorCode, tc.attempts

			entry, _, err := f.ledger.Record(platformCtx(), call)

			require.NoError(t, err)
			require.Equal(t, tc.outcome, entry.Outcome)
			require.Equal(t, tc.errorCode, entry.ErrorCode)
			require.Equal(t, tc.stored, entry.Attempts)
		})
	}
}

func TestLedger_RepeatKeyIsNotAnError(t *testing.T) {
	f := newLedgerFixture(&fakePrices{})
	f.repo.insertedOK = false
	call := baseCall()

	entry, recorded, err := f.ledger.Record(platformCtx(), call)

	require.NoError(t, err)
	require.True(t, recorded, "the call is on the ledger; the repeat just added nothing")
	require.Equal(t, call.CallKey, entry.CallKey)
}

func TestLedger_OrgKeyCallIsNotRecorded(t *testing.T) {
	f := newLedgerFixture(&fakePrices{in: 2, out: 8, ok: true})
	call := baseCall()
	call.KeyOwnerTenantID = "org-a"

	entry, recorded, err := f.ledger.Record(platformCtx(), call)

	require.NoError(t, err)
	require.False(t, recorded)
	require.Equal(t, model.Entry{}, entry)
	require.Empty(t, f.repo.inserted, "D6: a BYOK call never reaches the ledger")
	require.Zero(t, f.prices.calls, "D6: and is not priced either")

	call.KeyOwnerTenantID = tenant.PlatformID
	_, recorded, err = f.ledger.Record(platformCtx(), call)
	require.NoError(t, err)
	require.True(t, recorded)
	require.Len(t, f.repo.inserted, 1)
}

// A caller that forgets the owner would bypass the budget unnoticed, so the ledger refuses the call loudly (4.1-2 ruling).
func TestLedger_EmptyKeyOwnerIsAnErrorNotASkip(t *testing.T) {
	f := newLedgerFixture(&fakePrices{in: 2, out: 8, ok: true})
	call := baseCall()
	call.KeyOwnerTenantID = ""

	entry, recorded, err := f.ledger.Record(platformCtx(), call)

	require.ErrorIs(t, err, errors.ErrLedgerKeyOwnerMissing)
	require.False(t, recorded)
	require.Equal(t, model.Entry{}, entry)
	require.Empty(t, f.repo.inserted)
	require.Zero(t, f.prices.calls)
}

func TestLedger_TenantAndRequestIDFromContext(t *testing.T) {
	f := newLedgerFixture(&fakePrices{})
	ctx := requestid.NewContext(tenant.WithID(context.Background(), "org-a"), "req_0123456789abcdef")
	runID, conversationID := uuid.New(), uuid.New()
	call := baseCall()
	call.RunID, call.ConversationID, call.Step = &runID, &conversationID, 4
	call.Duration, call.TTFT = 1500*time.Millisecond, 250*time.Millisecond

	entry, _, err := f.ledger.Record(ctx, call)

	require.NoError(t, err)
	require.Equal(t, "org-a", entry.TenantID)
	require.Equal(t, "req_0123456789abcdef", entry.RequestID)
	require.Equal(t, fixedNow, entry.CreatedAt)
	require.Equal(t, &runID, entry.RunID)
	require.Equal(t, &conversationID, entry.ConversationID)
	require.Equal(t, 4, entry.Step)
	require.EqualValues(t, 1500, entry.DurationMS)
	require.EqualValues(t, 250, entry.TTFTMS)
	require.Equal(t, entry, f.repo.inserted[0], "what is returned is what was stored")
}

func TestLedger_MissingTenantIsAnError(t *testing.T) {
	f := newLedgerFixture(&fakePrices{})

	_, recorded, err := f.ledger.Record(context.Background(), baseCall())

	require.Error(t, err)
	require.False(t, recorded)
	require.Empty(t, f.repo.inserted)
}

type fakeModelPrices struct {
	gotTenant, gotRef string
	gotProvider       uuid.UUID
}

func (f *fakeModelPrices) PriceFor(_ context.Context, _ postgres.DBTX, tenantID string, providerID uuid.UUID, modelRef string) (float64, float64, bool, error) {
	f.gotTenant, f.gotProvider, f.gotRef = tenantID, providerID, modelRef
	return 1.5, 6, true, nil
}

func TestModelPriceLookup_AsksForThePlatformModel(t *testing.T) {
	models := &fakeModelPrices{}
	lookup := NewModelPriceLookup(nil, models)
	providerID := uuid.New()

	in, out, ok, err := lookup.PriceFor(tenant.WithID(context.Background(), "org-a"), providerID, "vendor/model")

	require.NoError(t, err)
	require.True(t, ok)
	require.InDelta(t, 1.5, in, 1e-12)
	require.InDelta(t, 6, out, 1e-12)
	require.Equal(t, tenant.PlatformID, models.gotTenant, "prices belong to the platform model, whatever tenant ran the call")
	require.Equal(t, providerID, models.gotProvider)
	require.Equal(t, "vendor/model", models.gotRef)
}

func TestLedger_RecordsMCPKeyID(t *testing.T) {
	f := newLedgerFixture(&fakePrices{in: 2, out: 8, ok: true})
	call := baseCall()
	keyID := uuid.New()
	call.MCPKeyID = &keyID

	entry, recorded, err := f.ledger.Record(platformCtx(), call)

	require.NoError(t, err)
	require.True(t, recorded)
	require.NotNil(t, entry.MCPKeyID)
	require.Equal(t, keyID, *entry.MCPKeyID)
	require.Len(t, f.repo.inserted, 1)
	require.Equal(t, &keyID, f.repo.inserted[0].MCPKeyID)
}
