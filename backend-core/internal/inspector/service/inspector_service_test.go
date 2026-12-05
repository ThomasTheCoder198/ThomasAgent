package service_test

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/service"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

const (
	phoenixBase = "http://localhost:6006"
	// A ragx trace id is 32 lowercase hex characters (outbound.IsRagxTraceID).
	traceID = "0af7651916cd43dd8448eb211c80319c"
)

type fakeRuns struct {
	run      convmodel.Run
	runErr   error
	steps    []convmodel.RunStep
	stepsErr error
}

func (f fakeRuns) GetRun(context.Context, postgres.DBTX, uuid.UUID) (convmodel.Run, error) {
	return f.run, f.runErr
}

func (f fakeRuns) ListSteps(context.Context, postgres.DBTX, uuid.UUID) ([]convmodel.RunStep, error) {
	return f.steps, f.stepsErr
}

// fakeConversations answers like the repository: another user's conversation is found only with includeOthers.
type fakeConversations struct {
	conversation convmodel.Conversation
	err          error
	// owner is the user the owner path matches; the zero value matches everyone, as the old fake did.
	owner uuid.UUID
}

func (f fakeConversations) GetReadable(_ context.Context, _ postgres.DBTX, _ uuid.UUID, includeOthers bool) (convmodel.Conversation, error) {
	if f.err == nil && !includeOthers && f.owner != uuid.Nil && f.conversation.UserID != f.owner {
		return convmodel.Conversation{}, errors.ErrConversationNotFound
	}
	return f.conversation, f.err
}

type fakeLedger struct {
	entries []usagemodel.Entry
	err     error
}

func (f fakeLedger) ListByRun(context.Context, postgres.DBTX, uuid.UUID) ([]usagemodel.Entry, error) {
	return f.entries, f.err
}

type scenario struct {
	userID uuid.UUID
	runs   fakeRuns
	conv   fakeConversations
	ledger fakeLedger
	phoenx string
}

func newScenario(steps []convmodel.RunStep, entries []usagemodel.Entry) scenario {
	user, conversation := uuid.New(), uuid.New()
	return scenario{
		userID: user,
		runs:   fakeRuns{run: convmodel.Run{ID: uuid.New(), ConversationID: conversation, RequestID: "req-1"}, steps: steps},
		conv:   fakeConversations{conversation: convmodel.Conversation{ID: conversation, UserID: user}},
		ledger: fakeLedger{entries: entries},
	}
}

func (s scenario) inspect(t *testing.T) (model.Inspection, error) {
	t.Helper()
	svc := service.NewInspectorService(nil, s.runs, s.conv, s.ledger, nil, s.phoenx)
	return svc.Inspect(t.Context(), s.runs.run.ID, s.userID)
}

func step(n int, kind convmodel.StepKind, detail string) convmodel.RunStep {
	return convmodel.RunStep{Step: n, Kind: kind, Name: string(kind), Outcome: convmodel.StepOutcomeSuccess, Detail: json.RawMessage(detail)}
}

func entry(n int, source usagemodel.CostSource, cost *float64, attempts int) usagemodel.Entry {
	return usagemodel.Entry{Step: n, CostSource: source, CostUSD: cost, Attempts: attempts}
}

func usd(v float64) *float64 { return &v }

func TestInspector_JoinsLedgerByStep(t *testing.T) {
	s := newScenario(
		[]convmodel.RunStep{
			step(1, convmodel.StepKindRouter, `{}`), step(2, convmodel.StepKindModel, `{}`), step(3, convmodel.StepKindTool, `{}`),
			step(4, convmodel.StepKindModel, `{}`), step(5, convmodel.StepKindTitle, `{}`),
		},
		[]usagemodel.Entry{
			entry(2, usagemodel.CostSourceProvider, usd(0.25), 2),
			entry(3, usagemodel.CostSourceUnknown, nil, 1),
			entry(3, usagemodel.CostSourceUnknown, nil, 1),
			entry(4, usagemodel.CostSourceProvider, usd(0.1), 1),
			entry(4, usagemodel.CostSourcePriceTable, usd(0.2), 3),
			entry(5, usagemodel.CostSourceProvider, usd(0.5), 1),
			entry(5, usagemodel.CostSourceUnknown, nil, 1),
			// A call whose step row was never recorded (lost lease): it still counts as unpriced spend.
			entry(9, usagemodel.CostSourceUnknown, nil, 1),
		})

	got, err := s.inspect(t)

	require.NoError(t, err)
	require.Equal(t, s.runs.run, got.Run)
	require.Len(t, got.Steps, 5)
	noLedger := got.Steps[0]
	require.Nil(t, noLedger.CostUSD)
	require.Equal(t, model.CostSourceNone, noLedger.CostSource)
	require.Zero(t, noLedger.Calls)
	require.Zero(t, noLedger.Attempts)

	retried := got.Steps[1]
	require.Equal(t, 1, retried.Calls)
	require.Equal(t, 2, retried.Attempts)
	require.NotNil(t, retried.CostUSD)
	require.InDelta(t, 0.25, *retried.CostUSD, 1e-9)
	require.Equal(t, model.CostSourceProvider, retried.CostSource)

	unknown := got.Steps[2]
	require.Nil(t, unknown.CostUSD, "unknown is never 0")
	require.Equal(t, model.CostSourceUnknown, unknown.CostSource)
	require.Equal(t, 2, unknown.Calls)

	mixed := got.Steps[3]
	require.Equal(t, model.CostSourceMixed, mixed.CostSource)
	require.Equal(t, 2, mixed.Calls)
	require.Equal(t, 4, mixed.Attempts)
	require.NotNil(t, mixed.CostUSD)
	require.InDelta(t, 0.3, *mixed.CostUSD, 1e-9)

	partlyPriced := got.Steps[4]
	require.Equal(t, model.CostSourceMixed, partlyPriced.CostSource, "a priced and an unpriced call disagree")
	require.NotNil(t, partlyPriced.CostUSD)
	require.InDelta(t, 0.5, *partlyPriced.CostUSD, 1e-9)

	require.EqualValues(t, 4, got.UnpricedCalls, "step 3 twice, step 5 once, and the row with no step")
}

func TestInspector_TraceURLFromConfig(t *testing.T) {
	withTrace := `{"toolCallId":"call-1","ragxTraceId":"` + traceID + `"}`
	for name, tc := range map[string]struct{ base, detail, want string }{
		"configured":                    {phoenixBase, withTrace, phoenixBase + "/redirects/traces/" + traceID},
		"trailing slash is not doubled": {phoenixBase + "/", withTrace, phoenixBase + "/redirects/traces/" + traceID},
		"several trailing slashes":      {phoenixBase + "//", withTrace, phoenixBase + "/redirects/traces/" + traceID},
		"empty config gives no link":    {"", withTrace, ""},
		"no trace id":                   {phoenixBase, `{"toolCallId":"call-1"}`, ""},
		"empty detail":                  {phoenixBase, `{}`, ""},
		"nil detail":                    {phoenixBase, "", ""},
		"not json":                      {phoenixBase, `not json`, ""},
		"upper case id":                 {phoenixBase, `{"ragxTraceId":"0AF7651916CD43DD8448EB211C80319C"}`, ""},
		"short id":                      {phoenixBase, `{"ragxTraceId":"abc"}`, ""},
		"path in id":                    {phoenixBase, `{"ragxTraceId":"../../admin/0af7651916cd43dd8448eb211c80"}`, ""},
		"non string id":                 {phoenixBase, `{"ragxTraceId":42}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := newScenario([]convmodel.RunStep{step(1, convmodel.StepKindTool, tc.detail)}, nil)
			s.phoenx = tc.base

			got, err := s.inspect(t)

			require.NoError(t, err)
			require.Len(t, got.Steps, 1)
			require.Equal(t, tc.want, got.Steps[0].TraceURL)
		})
	}
}

func TestInspector_PreM4RunRendersWithoutDetail(t *testing.T) {
	s := newScenario([]convmodel.RunStep{step(1, convmodel.StepKindModel, `{}`), step(2, convmodel.StepKindTool, `{}`)}, nil)
	s.phoenx = phoenixBase

	got, err := s.inspect(t)

	require.NoError(t, err)
	require.Len(t, got.Steps, 2)
	for _, st := range got.Steps {
		require.Nil(t, st.CostUSD)
		require.Equal(t, model.CostSourceNone, st.CostSource)
		require.Zero(t, st.Calls)
		require.Empty(t, st.TraceURL)
		require.JSONEq(t, `{}`, string(st.Detail))
	}
	require.Zero(t, got.UnpricedCalls)
}

func TestInspector_RunWithoutStepsHasAnEmptyList(t *testing.T) {
	got, err := newScenario(nil, nil).inspect(t)

	require.NoError(t, err)
	require.NotNil(t, got.Steps)
	require.Empty(t, got.Steps)
}

func TestInspector_RunTheUserCannotSeeIsNotFound(t *testing.T) {
	for name, mutate := range map[string]func(*scenario){
		"unknown or other org's run": func(s *scenario) { s.runs.runErr = errors.ErrRunNotActive },
		"conversation of another user": func(s *scenario) {
			s.conv.err = errors.ErrConversationNotFound
		},
		"conversation row owned by someone else": func(s *scenario) { s.conv.conversation.UserID = uuid.New() },
	} {
		t.Run(name, func(t *testing.T) {
			s := newScenario([]convmodel.RunStep{step(1, convmodel.StepKindModel, `{}`)}, []usagemodel.Entry{entry(1, usagemodel.CostSourceProvider, usd(1), 1)})
			mutate(&s)

			got, err := s.inspect(t)

			require.Equal(t, errors.CodeNotFound, errors.CodeOf(err))
			require.Equal(t, model.Inspection{}, got, "nothing of the run leaks")
		})
	}
}

func TestInspector_AnOutageIsNotHiddenAsNotFound(t *testing.T) {
	outage := stderrors.New("connection reset")
	for name, mutate := range map[string]func(*scenario){
		"run":          func(s *scenario) { s.runs.runErr = outage },
		"conversation": func(s *scenario) { s.conv.err = outage },
		"steps":        func(s *scenario) { s.runs.stepsErr = outage },
		"ledger":       func(s *scenario) { s.ledger.err = outage },
	} {
		t.Run(name, func(t *testing.T) {
			s := newScenario(nil, nil)
			mutate(&s)

			_, err := s.inspect(t)

			require.Error(t, err)
			require.NotEqual(t, errors.CodeNotFound, errors.CodeOf(err))
		})
	}
}

func (f fakeRuns) ResumedBy(context.Context, postgres.DBTX, uuid.UUID) (*uuid.UUID, error) {
	return nil, nil
}

type principalFunc func(context.Context) (membermodel.Principal, error)

func (f principalFunc) Principal(ctx context.Context) (membermodel.Principal, error) { return f(ctx) }

// TestInspector_OtherUsersRunNeedsConversationsRead: a run of someone else's conversation opens only for a holder of
// conversations.read; the repository (not this fake) keeps the platform admin's conversations out of that wider read.
func TestInspector_OtherUsersRunNeedsConversationsRead(t *testing.T) {
	reader := uuid.New()
	member := func(codes ...permission.Code) service.PrincipalReader {
		set := permission.Set{}
		for _, code := range codes {
			set[code] = struct{}{}
		}
		return principalFunc(func(context.Context) (membermodel.Principal, error) {
			return membermodel.Principal{UserID: reader, Kind: authmodel.KindMember, Permissions: set}, nil
		})
	}
	for _, tc := range []struct {
		name       string
		principals service.PrincipalReader
		wantErr    error
	}{
		{"holder of conversations.read", member(permission.ChatUse, permission.ConversationsRead), nil},
		{"without conversations.read", member(permission.ChatUse), errors.ErrNotFound},
		{"no principal", nil, errors.ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScenario([]convmodel.RunStep{step(1, convmodel.StepKindModel, `{}`)}, nil)
			s.conv.owner = reader // the owner path matches only the reader; the conversation belongs to s.userID
			svc := service.NewInspectorService(nil, s.runs, s.conv, s.ledger, tc.principals, "")

			got, err := svc.Inspect(t.Context(), s.runs.run.ID, reader)

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Len(t, got.Steps, 1)
		})
	}
}

// TestInspector_CostOmittedWithoutUsageRead is D12: a caller with a principal that lacks usage.read gets no amount
// anywhere in the response (the key is absent, not null), while tokens, durations and steps stay. The admin and a holder
// of usage.read keep the amounts, and an unpriced run is still null for them.
func TestInspector_CostOmittedWithoutUsageRead(t *testing.T) {
	owner := uuid.New()
	principal := func(kind authmodel.Kind, codes ...permission.Code) service.PrincipalReader {
		set := permission.Set{}
		for _, code := range codes {
			set[code] = struct{}{}
		}
		return principalFunc(func(context.Context) (membermodel.Principal, error) {
			return membermodel.Principal{UserID: owner, Kind: kind, Permissions: set}, nil
		})
	}
	inspect := func(t *testing.T, principals service.PrincipalReader) map[string]any {
		t.Helper()
		s := newScenario([]convmodel.RunStep{step(1, convmodel.StepKindModel, `{}`)}, []usagemodel.Entry{entry(1, usagemodel.CostSourceProvider, usd(0.25), 1)})
		s.runs.run.CostUSD, s.runs.run.InputTokens, s.runs.run.OutputTokens = usd(0.25), 30, 7
		got, err := service.NewInspectorService(nil, s.runs, s.conv, s.ledger, principals, "").Inspect(t.Context(), s.runs.run.ID, s.userID)
		require.NoError(t, err)
		raw, err := json.Marshal(dto.NewRunInspection(got))
		require.NoError(t, err)
		var out map[string]any
		require.NoError(t, json.Unmarshal(raw, &out))
		return out
	}
	run := func(out map[string]any) map[string]any { return out["run"].(map[string]any) }
	first := func(out map[string]any) map[string]any { return out["steps"].([]any)[0].(map[string]any) }

	for name, principals := range map[string]service.PrincipalReader{
		"member with chat.use only":      principal(authmodel.KindMember, permission.ChatUse),
		"member with conversations.read": principal(authmodel.KindMember, permission.ChatUse, permission.ConversationsRead),
	} {
		t.Run(name, func(t *testing.T) {
			out := inspect(t, principals)
			require.NotContains(t, run(out), "costUsd")
			require.NotContains(t, first(out), "costUsd")
			require.Equal(t, "", first(out)["costSource"], "the pricing source goes with the amount")
			require.EqualValues(t, 0, out["unpricedCalls"])
			require.EqualValues(t, 30, run(out)["inputTokens"], "tokens stay")
			require.EqualValues(t, 7, run(out)["outputTokens"])
			require.Equal(t, "req-1", run(out)["requestId"])
		})
	}

	for name, principals := range map[string]service.PrincipalReader{
		"member with usage.read": principal(authmodel.KindMember, permission.ChatUse, permission.UsageRead),
		"platform admin":         principal(authmodel.KindPlatformAdmin),
		"no principal (worker)":  nil,
	} {
		t.Run(name, func(t *testing.T) {
			out := inspect(t, principals)
			require.InDelta(t, 0.25, run(out)["costUsd"], 1e-9)
			require.InDelta(t, 0.25, first(out)["costUsd"], 1e-9)
			require.Equal(t, "provider", first(out)["costSource"])
		})
	}
}
