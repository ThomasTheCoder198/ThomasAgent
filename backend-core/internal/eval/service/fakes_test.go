package service

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const evalOrg = "eval-org"

// fakeResolver answers by model id and by role; an unknown id is LLM_MODEL_NOT_FOUND and an unassigned role is
// LLM_ROLE_NOT_ASSIGNED, like the real ResolveService.
type fakeResolver struct {
	byID  map[uuid.UUID]llmmodel.ResolvedModel
	roles map[llmmodel.Role]llmmodel.ResolvedModel
}

func (r *fakeResolver) Resolve(_ context.Context, role llmmodel.Role) (llmmodel.ResolvedModel, error) {
	if m, ok := r.roles[role]; ok {
		return m, nil
	}
	return llmmodel.ResolvedModel{}, errors.ErrLLMRoleNotAssigned
}

func (r *fakeResolver) ResolveModel(_ context.Context, id uuid.UUID) (llmmodel.ResolvedModel, error) {
	if m, ok := r.byID[id]; ok {
		return m, nil
	}
	return llmmodel.ResolvedModel{}, errors.ErrLLMModelNotFound
}

func resolvedModel(ref string, capabilities ...llmmodel.Capability) llmmodel.ResolvedModel {
	return llmmodel.ResolvedModel{ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, ModelRef: ref,
		Capabilities: capabilities, ProviderTenantID: tenant.PlatformID}
}

// ledgerEntry is what the fake ledger stored for one Record.
type ledgerEntry struct {
	usagemodel.Entry
	Tenant string
}

// fakeLedger sums priced cost per (runID, role) and across everything, like llm_usage.
type fakeLedger struct {
	mu       sync.Mutex
	all      []ledgerEntry
	notStore bool // an org's own key: Record answers recorded=false
	records  []usageservice.LedgerCall
}

func newFakeLedger() *fakeLedger { return &fakeLedger{} }

func (l *fakeLedger) Record(ctx context.Context, call usageservice.LedgerCall) (usagemodel.Entry, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, call)
	if l.notStore {
		return usagemodel.Entry{}, false, nil
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return usagemodel.Entry{}, false, err
	}
	entry := usagemodel.Entry{CallKey: call.CallKey, TenantID: tenantID, RunID: call.RunID, Role: call.Role, Step: call.Step,
		InputTokens: call.Usage.InputTokens, OutputTokens: call.Usage.OutputTokens, CachedTokens: call.Usage.CachedTokens,
		CostUSD: call.Usage.CostUSD, CostSource: usagemodel.CostSourceProvider}
	if call.Usage.CostUSD == nil {
		entry.CostSource = usagemodel.CostSourceUnknown
	}
	l.all = append(l.all, ledgerEntry{Entry: entry, Tenant: tenantID})
	return entry, true, nil
}

// add puts one priced chat row on a run, the way the worker's ledger would.
func (l *fakeLedger) add(role string, runID *uuid.UUID, cost float64) {
	l.addUsage(role, runID, genkitx.Usage{InputTokens: 100, OutputTokens: 10, CostUSD: &cost})
}

func (l *fakeLedger) addUsage(role string, runID *uuid.UUID, usage genkitx.Usage) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cost := usage.CostUSD
	source := usagemodel.CostSourceProvider
	if cost == nil {
		source = usagemodel.CostSourceUnknown
	}
	l.all = append(l.all, ledgerEntry{Entry: usagemodel.Entry{CallKey: uuid.NewString(), TenantID: evalOrg, RunID: runID, Role: role,
		InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, CachedTokens: usage.CachedTokens, CostUSD: cost, CostSource: source}, Tenant: evalOrg})
}

func (l *fakeLedger) total() float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var sum float64
	for _, e := range l.all {
		if e.CostUSD != nil {
			sum += *e.CostUSD
		}
	}
	return sum
}

func (l *fakeLedger) entries(role string) []ledgerEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []ledgerEntry
	for _, e := range l.all {
		if e.Role == role {
			out = append(out, e)
		}
	}
	return out
}

func (l *fakeLedger) rows(role string) int { return len(l.entries(role)) }

// ListByRun is UsageReader: the scored run's rows only, so judge rows (no run) never appear.
func (l *fakeLedger) ListByRun(_ context.Context, _ postgres.DBTX, runID uuid.UUID) ([]usagemodel.Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []usagemodel.Entry
	for _, e := range l.all {
		if e.RunID != nil && *e.RunID == runID {
			out = append(out, e.Entry)
		}
	}
	return out, nil
}

// JudgeSpend is the eval repository's read-back of the judge rows one eval run wrote (call_key prefix).
func (l *fakeLedger) JudgeSpend(_ context.Context, _ postgres.DBTX, evalRunID uuid.UUID) (float64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var sum float64
	prefix := model.JudgeKeyPrefix + evalRunID.String() + ":"
	for _, e := range l.all {
		if e.Role == string(llmmodel.RoleEvalJudge) && len(e.CallKey) > len(prefix) && e.CallKey[:len(prefix)] == prefix && e.CostUSD != nil {
			sum += *e.CostUSD
		}
	}
	return sum, nil
}

// fakeGate refuses CheckDaily once the ledger total has reached the cap; it never writes a limit.
type fakeGate struct {
	ledger      *fakeLedger
	capUSD      float64
	limitWrites int
	mu          sync.Mutex
	checks      int
}

func newFakeGate(l *fakeLedger, capUSD float64) *fakeGate {
	return &fakeGate{ledger: l, capUSD: capUSD}
}

func (g *fakeGate) CheckDaily(context.Context) error {
	g.mu.Lock()
	g.checks++
	g.mu.Unlock()
	if g.ledger.total() >= g.capUSD {
		return errors.ErrBudgetDailyExceeded
	}
	return nil
}

func (g *fakeGate) Status(context.Context) (model.BudgetHeadroom, error) {
	return model.BudgetHeadroom{EffectiveDailyUSD: g.capUSD, SpentTodayUSD: g.ledger.total()}, nil
}

// capturingGenerate replies with a fixed text and records what it was asked.
type capturingGenerate struct {
	mu       sync.Mutex
	reply    string
	usage    genkitx.Usage
	err      error
	requests []GenerateRequest
}

func (g *capturingGenerate) Generate(_ context.Context, _ llmmodel.ResolvedModel, req GenerateRequest) (GenerateResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, req)
	return GenerateResult{Text: g.reply, Usage: g.usage}, g.err
}

func (g *capturingGenerate) lastPrompt() string { return g.requests[len(g.requests)-1].Prompt }
func (g *capturingGenerate) lastSystem() string { return g.requests[len(g.requests)-1].System }
