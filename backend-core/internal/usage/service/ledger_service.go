package service

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
)

// tokensPerMTok converts a price per million tokens into a price per token.
const tokensPerMTok = 1_000_000

// microsPerUSD is the scale of llm_usage.cost_usd (numeric(14,6)). Costs are rounded to it before the insert, so the
// entry Record returns equals the stored row and run totals built from it agree with the ledger (R3).
const microsPerUSD = 1_000_000

// LedgerService is what the run loop and the model probe depend on to put one LLM call on the cost ledger.
type LedgerService interface {
	// Record prices the call (R3), stores it idempotently (R4) and returns the priced entry. A call on an org's own
	// key (D6) is neither priced nor stored: recorded=false, nil error. A call with no KeyOwnerTenantID is a caller
	// bug and returns errors.ErrLedgerKeyOwnerMissing.
	Record(ctx context.Context, call LedgerCall) (entry model.Entry, recorded bool, err error)
}

// LedgerCall is what the caller knows about one finished LLM call.
type LedgerCall struct {
	CallKey                           string
	RunID, ConversationID, ProviderID *uuid.UUID
	Step                              int
	Provider, ModelRef, Role          string
	Usage                             genkitx.Usage
	Attempts                          int
	// KeyOwnerTenantID is the tenant of the provider whose key made the call; only tenant.PlatformID is ledgered (D6).
	// It is required: Record refuses an empty one.
	KeyOwnerTenantID   string
	Outcome, ErrorCode string
	Duration, TTFT     time.Duration
	// WidgetID and VisitorID are set on the calls of a widget run (R14); MCPKeyID on those of an MCP run.
	WidgetID  *uuid.UUID
	VisitorID string
	MCPKeyID  *uuid.UUID
}

// PriceLookup is declared here, where it is consumed.
type PriceLookup interface {
	// PriceFor returns USD per million input/output tokens of the platform model (provider_id, model_ref); ok=false when unknown.
	PriceFor(ctx context.Context, providerID uuid.UUID, modelRef string) (inPerMTok, outPerMTok float64, ok bool, err error)
}

type LedgerServiceImpl struct {
	db     postgres.DBTX
	repo   repository.UsageRepo
	prices PriceLookup
	now    func() time.Time
}

func NewLedgerService(db postgres.DBTX, repo repository.UsageRepo, prices PriceLookup, now func() time.Time) LedgerService {
	return &LedgerServiceImpl{db: db, repo: repo, prices: prices, now: now}
}

func (s *LedgerServiceImpl) Record(ctx context.Context, call LedgerCall) (model.Entry, bool, error) {
	if call.KeyOwnerTenantID == "" { // checked before D6, or a forgotten owner would pass as an org key and skip the budget
		return model.Entry{}, false, errors.ErrLedgerKeyOwnerMissing
	}
	if call.KeyOwnerTenantID != tenant.PlatformID {
		return model.Entry{}, false, nil
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Entry{}, false, err
	}
	cost, source, err := s.cost(ctx, call)
	if err != nil {
		return model.Entry{}, false, err
	}
	entry := model.Entry{
		CallKey: call.CallKey, TenantID: tenantID, RunID: call.RunID, ConversationID: call.ConversationID, Step: call.Step,
		Provider: call.Provider, ModelRef: call.ModelRef, Role: call.Role, ProviderID: call.ProviderID,
		InputTokens: call.Usage.InputTokens, OutputTokens: call.Usage.OutputTokens,
		CachedTokens: call.Usage.CachedTokens, ReasoningTokens: call.Usage.ReasoningTokens,
		Attempts: max(call.Attempts, 1), CostUSD: cost, CostSource: source, Outcome: outcomeOf(call.ErrorCode), ErrorCode: call.ErrorCode,
		DurationMS: call.Duration.Milliseconds(), TTFTMS: call.TTFT.Milliseconds(),
		RequestID: requestid.FromContext(ctx), CreatedAt: s.now(), WidgetID: call.WidgetID, VisitorID: call.VisitorID, MCPKeyID: call.MCPKeyID,
	}
	// A repeat of the same call_key adds no row but the call is on the ledger, so it is not an error (R4).
	if _, err := s.repo.InsertEntry(ctx, s.db, entry); err != nil {
		return model.Entry{}, false, err
	}
	return entry, true, nil
}

// cost follows R3: the provider's own figure, else the platform model's price table, else unknown (nil, never 0).
func (s *LedgerServiceImpl) cost(ctx context.Context, call LedgerCall) (*float64, model.CostSource, error) {
	if call.Usage.CostUSD != nil {
		return roundedCost(*call.Usage.CostUSD), model.CostSourceProvider, nil
	}
	if call.ProviderID == nil {
		return nil, model.CostSourceUnknown, nil
	}
	inPerMTok, outPerMTok, ok, err := s.prices.PriceFor(ctx, *call.ProviderID, call.ModelRef)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, model.CostSourceUnknown, nil
	}
	priced := (float64(call.Usage.InputTokens)*inPerMTok + float64(call.Usage.OutputTokens)*outPerMTok) / tokensPerMTok
	return roundedCost(priced), model.CostSourcePriceTable, nil
}

// roundedCost returns a fresh pointer, so the entry never aliases the caller's Usage.
func roundedCost(usd float64) *float64 {
	rounded := math.Round(usd*microsPerUSD) / microsPerUSD
	return &rounded
}

func outcomeOf(errorCode string) string {
	if errorCode == "" {
		return model.OutcomeSuccess
	}
	return model.OutcomeError
}

// ModelPrices is the slice of the model repository the price lookup needs; llmprovider's LLMModelRepo satisfies it.
type ModelPrices interface {
	PriceFor(ctx context.Context, db postgres.DBTX, tenantID string, providerID uuid.UUID, modelRef string) (inPerMTok, outPerMTok float64, ok bool, err error)
}

type modelPriceLookup struct {
	db     postgres.DBTX
	models ModelPrices
}

// NewModelPriceLookup prices from the platform's models: its prices belong to tenant default, whichever tenant ran the call.
func NewModelPriceLookup(db postgres.DBTX, models ModelPrices) PriceLookup {
	return modelPriceLookup{db: db, models: models}
}

func (l modelPriceLookup) PriceFor(ctx context.Context, providerID uuid.UUID, modelRef string) (float64, float64, bool, error) {
	return l.models.PriceFor(ctx, l.db, tenant.PlatformID, providerID, modelRef)
}
