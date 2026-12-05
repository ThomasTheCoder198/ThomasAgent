package service

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"github.com/google/uuid"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/model"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/convaccess"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

const (
	// traceRedirectPath is Phoenix's trace redirect, the same form as the Grafana datasource link (R8).
	traceRedirectPath = "/redirects/traces/"
	// costScale rounds a summed cost to the ledger column's six decimals, so float noise never reaches the wire.
	costScale = 1e6
)

// RunSource reads a run and its steps; the conversation repo's RunRepo satisfies it.
type RunSource interface {
	GetRun(ctx context.Context, db postgres.DBTX, id uuid.UUID) (convmodel.Run, error)
	ListSteps(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]convmodel.RunStep, error)
	// ResumedBy is the run that continues this one (R1), nil when none does.
	ResumedBy(ctx context.Context, db postgres.DBTX, runID uuid.UUID) (*uuid.UUID, error)
}

// ConversationSource proves the user may see the run's conversation.
type ConversationSource interface {
	// GetReadable with includeOthers also finds other people's conversations, except the platform admin's.
	GetReadable(ctx context.Context, db postgres.DBTX, id uuid.UUID, includeOthers bool) (convmodel.Conversation, error)
}

// PrincipalReader loads the acting principal (declared by its consumer, rule 2). Without one the inspector shows only
// the caller's own runs.
type PrincipalReader interface {
	Principal(ctx context.Context) (membermodel.Principal, error)
}

// LedgerSource lists the ledger rows of one run.
type LedgerSource interface {
	ListByRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]usagemodel.Entry, error)
}

type InspectorService interface {
	// Inspect answers NOT_FOUND for a run the user cannot see: another org's, another user's, or unknown.
	Inspect(ctx context.Context, runID, userID uuid.UUID) (model.Inspection, error)
}

type InspectorServiceImpl struct {
	db            postgres.DBTX
	runs          RunSource
	conversations ConversationSource
	ledger        LedgerSource
	principals    PrincipalReader
	// phoenixURL is CORE_PHOENIX_URL without trailing slashes; empty means no trace links.
	phoenixURL string
}

func NewInspectorService(db postgres.DBTX, runs RunSource, conversations ConversationSource, ledger LedgerSource, principals PrincipalReader, phoenixURL string) InspectorService {
	return &InspectorServiceImpl{db: db, runs: runs, conversations: conversations, ledger: ledger, principals: principals, phoenixURL: strings.TrimRight(strings.TrimSpace(phoenixURL), "/")}
}

// Inspect reads the run through the tenant in ctx, then proves the session user may see its conversation: their own, or
// anyone's but the platform admin's when they hold conversations.read. Another org's run, an unreadable user's run and
// an unknown run are all NOT_FOUND, whatever org the path names.
func (s *InspectorServiceImpl) Inspect(ctx context.Context, runID, userID uuid.UUID) (model.Inspection, error) {
	run, err := s.runs.GetRun(ctx, s.db, runID)
	if err != nil {
		return model.Inspection{}, hideUnseen(err)
	}
	includeOthers := convaccess.Holds(ctx, s.principals, permission.ConversationsRead)
	conversation, err := s.conversations.GetReadable(ctx, s.db, run.ConversationID, includeOthers)
	if err != nil {
		return model.Inspection{}, hideUnseen(err)
	}
	if !includeOthers && conversation.UserID != userID {
		return model.Inspection{}, errors.ErrNotFound
	}
	resumedBy, err := s.runs.ResumedBy(ctx, s.db, runID)
	if err != nil {
		return model.Inspection{}, errors.Normalize(err)
	}
	steps, err := s.runs.ListSteps(ctx, s.db, runID)
	if err != nil {
		return model.Inspection{}, errors.Normalize(err)
	}
	entries, err := s.ledger.ListByRun(ctx, s.db, runID)
	if err != nil {
		return model.Inspection{}, errors.Normalize(err)
	}
	byStep, unpriced := totalsByStep(entries)
	inspected := make([]model.InspectedStep, 0, len(steps))
	for _, step := range steps {
		item := model.InspectedStep{RunStep: step, CostSource: model.CostSourceNone, TraceURL: s.traceURL(step.Detail)}
		if totals, ok := byStep[step.Step]; ok {
			item.Calls, item.Attempts, item.CostSource, item.CostUSD = totals.calls, totals.attempts, totals.source, totals.costUSD()
		}
		inspected = append(inspected, item)
	}
	return s.maskMoney(ctx, model.Inspection{Run: run, ResumedByRunID: resumedBy, Steps: inspected, UnpricedCalls: unpriced}), nil
}

// maskMoney is D12: a caller with a principal that lacks usage.read gets the inspection without any amount.
func (s *InspectorServiceImpl) maskMoney(ctx context.Context, in model.Inspection) model.Inspection {
	if convaccess.Lacks(ctx, s.principals, permission.UsageRead) {
		return withoutMoney(in)
	}
	return in
}

// withoutMoney clears every amount of an inspection (D12). The count of unpriced calls goes too: with the amounts gone
// it only says "something was not priced", which is a billing detail.
func withoutMoney(in model.Inspection) model.Inspection {
	in.CostHidden, in.UnpricedCalls = true, 0
	in.Run.CostUSD = nil
	steps := make([]model.InspectedStep, len(in.Steps))
	for i, step := range in.Steps {
		step.CostUSD, step.CostSource = nil, model.CostSourceNone
		steps[i] = step
	}
	in.Steps = steps
	return in
}

// hideUnseen turns what the user cannot see into NOT_FOUND; an outage stays an outage, never a 404.
func hideUnseen(err error) error {
	switch errors.CodeOf(err) {
	case errors.CodeRunNotActive, errors.CodeConversationNotFound:
		return errors.ErrNotFound
	default:
		return errors.Normalize(err)
	}
}

// stepTotals folds the ledger rows of one step.
type stepTotals struct {
	calls, attempts int
	sum             float64
	priced          bool
	source          string
}

func (t *stepTotals) add(entry usagemodel.Entry) {
	source := string(entry.CostSource)
	switch {
	case t.calls == 0:
		t.source = source
	case t.source != source:
		t.source = model.CostSourceMixed
	}
	t.calls++
	t.attempts += entry.Attempts
	if entry.CostUSD != nil {
		t.sum += *entry.CostUSD
		t.priced = true
	}
}

// costUSD is nil when no row was priced: an unknown cost is never shown as 0 (R3).
func (t *stepTotals) costUSD() *float64 {
	if !t.priced {
		return nil
	}
	rounded := math.Round(t.sum*costScale) / costScale
	return &rounded
}

// totalsByStep groups the run's ledger rows by step (R13) and counts every unpriced row, also one with no step row.
func totalsByStep(entries []usagemodel.Entry) (map[int]*stepTotals, int64) {
	byStep := make(map[int]*stepTotals)
	var unpriced int64
	for _, entry := range entries {
		totals := byStep[entry.Step]
		if totals == nil {
			totals = &stepTotals{}
			byStep[entry.Step] = totals
		}
		totals.add(entry)
		if entry.CostUSD == nil {
			unpriced++
		}
	}
	return byStep, unpriced
}

// traceURL links a step's ragx trace in Phoenix (R8). detail is metadata written by core, but a malformed value or
// an id that is not a trace id (32 hex) must never become a link.
func (s *InspectorServiceImpl) traceURL(detail json.RawMessage) string {
	if s.phoenixURL == "" || len(detail) == 0 {
		return ""
	}
	var stored struct {
		RagxTraceID string `json:"ragxTraceId"`
	}
	if err := json.Unmarshal(detail, &stored); err != nil || !outbound.IsRagxTraceID(stored.RagxTraceID) {
		return ""
	}
	return s.phoenixURL + traceRedirectPath + stored.RagxTraceID
}
