package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

// memoryUsageRepo is the ledger's table: idempotent on call_key like ON CONFLICT DO NOTHING.
type memoryUsageRepo struct {
	repository.UsageRepo
	mu      sync.Mutex
	entries []usagemodel.Entry
}

func (r *memoryUsageRepo) InsertEntry(_ context.Context, _ postgres.DBTX, e usagemodel.Entry) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.ContainsFunc(r.entries, func(have usagemodel.Entry) bool { return have.CallKey == e.CallKey }) {
		return false, nil
	}
	r.entries = append(r.entries, e)
	return true, nil
}

func (r *memoryUsageRepo) all() []usagemodel.Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.entries)
}

// tablePrices is the models table's price row for every model.
type tablePrices struct{ inPerMTok, outPerMTok float64 }

func (p tablePrices) PriceFor(context.Context, uuid.UUID, string) (float64, float64, bool, error) {
	return p.inPerMTok, p.outPerMTok, true, nil
}

type noPrices struct{}

func (noPrices) PriceFor(context.Context, uuid.UUID, string) (float64, float64, bool, error) {
	return 0, 0, false, nil
}

// captureLedger keeps every LedgerCall the run loop makes, and fails the test for a call with no key owner: a call
// path that forgets it would bypass the budget unnoticed (4.1-2 ruling). inner is the real LedgerService (nil
// answers a fixed "recorded" entry); err, when set, is what every Record returns.
type captureLedger struct {
	t     *testing.T
	inner usageservice.LedgerService
	err   error
	mu    sync.Mutex
	calls []usageservice.LedgerCall
	// ctxErrs is ctx.Err() at each Record: the write must not run on an ended run context (R5).
	ctxErrs []error
	// onRecord, when set, runs after each call is kept, so a test can order concurrent calls by what the ledger saw.
	onRecord func(call usageservice.LedgerCall)
}

func (l *captureLedger) Record(ctx context.Context, call usageservice.LedgerCall) (usagemodel.Entry, bool, error) {
	l.mu.Lock()
	l.calls = append(l.calls, call)
	l.ctxErrs = append(l.ctxErrs, ctx.Err())
	l.mu.Unlock()
	if l.onRecord != nil {
		l.onRecord(call)
	}
	if call.KeyOwnerTenantID == "" {
		l.t.Errorf("ledger call %q (role %q) has no key owner tenant", call.CallKey, call.Role)
	}
	if l.err != nil {
		return usagemodel.Entry{}, false, l.err
	}
	if l.inner == nil {
		return usagemodel.Entry{CallKey: call.CallKey, Step: call.Step, Role: call.Role, CostUSD: call.Usage.CostUSD}, true, nil
	}
	return l.inner.Record(ctx, call)
}

func (l *captureLedger) seen() []usageservice.LedgerCall {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.calls)
}

func (l *captureLedger) callsOfRole(role llmmodel.Role) []usageservice.LedgerCall {
	return slices.DeleteFunc(l.seen(), func(c usageservice.LedgerCall) bool { return c.Role != string(role) })
}

// withLedger puts the real LedgerService, over an in-memory table and the given price row, behind a capturing wrapper.
func withLedger(t *testing.T, prices usageservice.PriceLookup) func(*harness) {
	return func(h *harness) {
		h.ledgerRepo = &memoryUsageRepo{}
		h.ledger = &captureLedger{t: t, inner: usageservice.NewLedgerService(nil, h.ledgerRepo, prices, time.Now)}
		h.deps.Ledger = h.ledger
	}
}

// withFakeLedger is for tests about what the loop passes, not about pricing.
func withFakeLedger(t *testing.T, err error) func(*harness) {
	return func(h *harness) {
		h.ledger = &captureLedger{t: t, err: err}
		h.deps.Ledger = h.ledger
	}
}

// withKeyOwner makes every resolved model belong to one provider tenant, so a call site that hard-codes or drops the
// owner instead of reading it from the model it called is caught.
func withKeyOwner(owner string) func(*harness) {
	return func(h *harness) {
		models := h.deps.Models.(fakeModels)
		models.chat.ProviderTenantID = owner
		if models.fast != nil {
			fast := *models.fast
			fast.ProviderTenantID = owner
			models.fast = &fast
		}
		if models.decision != nil {
			decision := *models.decision
			decision.ProviderTenantID = owner
			models.decision = &decision
		}
		h.deps.Models = models
	}
}

// logSink is a slog handler target a test can search.
type logSink struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *logSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *logSink) lines() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(s.buf.String()), "\n") {
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) == nil {
			out = append(out, entry)
		}
	}
	return out
}

func (s *logSink) count(message string) int {
	n := 0
	for _, entry := range s.lines() {
		if entry["msg"] == message {
			n++
		}
	}
	return n
}

func withLogSink(sink *logSink) func(*harness) {
	return func(h *harness) { h.deps.Log = slog.New(slog.NewJSONHandler(sink, nil)) }
}

// stepKindsByNumber maps each stored run_steps number to its kind.
func (h *harness) stepKindsByNumber() map[int]string {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	out := map[int]string{}
	for _, step := range h.store.steps {
		out[step.Step] = string(step.Kind)
	}
	return out
}

// stepsOfKind is the stored step numbers of one kind, ascending.
func (h *harness) stepsOfKind(kind string) []int {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	var out []int
	for _, step := range h.store.steps {
		if string(step.Kind) == kind {
			out = append(out, step.Step)
		}
	}
	slices.Sort(out)
	return out
}
