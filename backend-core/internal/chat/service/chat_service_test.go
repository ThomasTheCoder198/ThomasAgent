package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/runstream"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	stepValidate = "validate"
	stepCheck    = "check-model"
	stepImages   = "check-images"
	stepEnsure   = "ensure-conversation"
	stepHistory  = "load-history"
	stepBegin    = "begin-run"
	stepPublish  = "publish"
	stepParked   = "parked-run"
	stepContinue = "begin-continuation"
)

// chatFakes records the order of the calls a ChatService makes, so a test can pin "model check before conversation".
type chatFakes struct {
	mu    sync.Mutex
	order []string

	imagesErr                                                                                         error
	imageChecks                                                                                       [][]model.FilePart
	validateErr, checkErr, ensureErr, historyErr, beginErr, publishErr, followErr, stopErr, budgetErr error
	// budgetCalls counts CheckBudget calls; stepsBeforeBudget is what had run when the first one came.
	budgetCalls       int
	stepsBeforeBudget []string
	checkedAgent      uuid.UUID
	checkedModel      *uuid.UUID
	conversation      convmodel.Conversation
	history           convmodel.History
	begun             convmodel.BeginRunInput
	published         []string
	rows              []convmodel.Run // RunStatus answers in order, then repeats the last
	statusCalls       int
	statusErr         error
	stopped           []time.Time
	// parkedRun is what ParkedRun answers (with conversation); continued is what BeginContinuation received.
	parkedRun   convmodel.Run
	parkedErr   error
	parkedFor   string
	continued   convmodel.BeginContinuationInput
	continueErr error
	// cancelParked records the runs CancelParkedRun was asked to end; cancelErr fails it.
	cancelParked []uuid.UUID
	cancelErr    error

	events    []model.Event
	outcome   runstream.Outcome
	followCtx func(ctx context.Context)
	// visitorSeen, when set, gets the context BeginRun received (a widget run carries its visitor there).
	visitorSeen func(ctx context.Context)
}

func (f *chatFakes) record(step string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.order = append(f.order, step)
}

func (f *chatFakes) steps() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.order...)
}

func (f *chatFakes) Validate(model.ChatRequest) error {
	f.record(stepValidate)
	return f.validateErr
}

// CheckBudget is kept out of the call order the other tests pin; it records what had run before it instead.
func (f *chatFakes) CheckBudget(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.budgetCalls == 0 {
		f.stepsBeforeBudget = append([]string(nil), f.order...)
	}
	f.budgetCalls++
	return f.budgetErr
}

func (f *chatFakes) CheckModel(_ context.Context, agentID uuid.UUID, requested *uuid.UUID) error {
	f.record(stepCheck)
	f.checkedAgent, f.checkedModel = agentID, requested
	return f.checkErr
}

func (f *chatFakes) CheckImages(_ context.Context, _ uuid.UUID, _ *uuid.UUID, files []model.FilePart) error {
	f.record(stepImages)
	f.imageChecks = append(f.imageChecks, files)
	return f.imagesErr
}

func (f *chatFakes) EnsureConversation(_ context.Context, id, agentID, _ uuid.UUID) (convmodel.Conversation, bool, error) {
	f.record(stepEnsure)
	if f.ensureErr != nil {
		return convmodel.Conversation{}, false, f.ensureErr
	}
	conversation := f.conversation
	if conversation.ID == uuid.Nil {
		conversation = convmodel.Conversation{ID: id, AgentID: agentID}
	}
	return conversation, false, nil
}

func (f *chatFakes) LoadHistory(context.Context, uuid.UUID, int, string) (convmodel.History, error) {
	f.record(stepHistory)
	return f.history, f.historyErr
}

func (f *chatFakes) ParkedRun(_ context.Context, _ uuid.UUID, assistantMessageID string) (convmodel.Run, convmodel.Conversation, error) {
	f.record(stepParked)
	f.parkedFor = assistantMessageID
	if f.parkedErr != nil {
		return convmodel.Run{}, convmodel.Conversation{}, f.parkedErr
	}
	return f.parkedRun, f.conversation, nil
}

func (f *chatFakes) BeginContinuation(_ context.Context, in convmodel.BeginContinuationInput) (convmodel.Run, string, error) {
	f.record(stepContinue)
	f.continued = in
	if f.continueErr != nil {
		return convmodel.Run{}, "", f.continueErr
	}
	parent := f.parkedRun.ID
	return convmodel.Run{ID: testRunID, AssistantMessageID: in.AssistantMessageID, DeadlineAt: in.Deadline, ResumedFromRunID: &parent}, "outbox-2", nil
}

func (f *chatFakes) CancelParkedRun(_ context.Context, runID uuid.UUID) (convmodel.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelParked = append(f.cancelParked, runID)
	if f.cancelErr != nil {
		return convmodel.Run{}, f.cancelErr
	}
	return convmodel.Run{ID: runID, Status: convmodel.RunStatusCancelled}, nil
}

func (f *chatFakes) BeginRun(ctx context.Context, in convmodel.BeginRunInput) (convmodel.Run, string, error) {
	f.record(stepBegin)
	if f.visitorSeen != nil {
		f.visitorSeen(ctx)
	}
	f.begun = in
	if f.beginErr != nil {
		return convmodel.Run{}, "", f.beginErr
	}
	return convmodel.Run{ID: testRunID, AssistantMessageID: in.AssistantMessageID, DeadlineAt: in.Deadline}, "outbox-1", nil
}

func (f *chatFakes) RunStatus(context.Context, uuid.UUID) (convmodel.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statusErr != nil {
		return convmodel.Run{}, f.statusErr
	}
	row := f.rows[min(f.statusCalls, len(f.rows)-1)]
	f.statusCalls++
	return row, nil
}

func (f *chatFakes) PublishOne(_ context.Context, id string) error {
	f.record(stepPublish)
	f.published = append(f.published, id)
	return f.publishErr
}

func (f *chatFakes) Follow(ctx context.Context, _ uuid.UUID, _ time.Time, onEvent func(model.Event) error) (runstream.Outcome, error) {
	if f.followCtx != nil {
		f.followCtx(ctx)
	}
	for _, event := range f.events {
		if err := onEvent(event); err != nil {
			return runstream.NoTerminal, err
		}
	}
	return f.outcome, f.followErr
}

func (f *chatFakes) Stop(_ context.Context, _ uuid.UUID, until time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, until)
	return f.stopErr
}

var testRunID = uuid.MustParse("7a6dc18f-0000-4000-8000-000000000007")

func newChatService(f *chatFakes) service.ChatService {
	cfg := testChatConfig()
	cfg.RunDeadline = time.Minute
	return service.NewChatService(service.ChatDeps{
		Checks: f, Store: f, Jobs: f, Stream: f, Control: f, Config: cfg,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return testNow },
	})
}

var testNow = time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

func submitRequest(agent *uuid.UUID) model.ChatRequest {
	return model.ChatRequest{
		ConversationID: testConversationID, AgentID: agent, Trigger: model.TriggerSubmit, UserID: testUserID, Lang: errors.LangEN,
		Message: model.UserMessage{ID: "u-1", Text: "Xin chào", Parts: []byte(`[{"type":"text","text":"Xin chào"}]`)},
	}
}

func TestChatBegin_ChecksTheModelBeforeTheConversationExists(t *testing.T) {
	f := &chatFakes{}
	agent := testAgentID
	modelID := uuid.New()
	request := submitRequest(&agent)
	request.ModelID = &modelID

	started, err := newChatService(f).Begin(context.Background(), request)

	require.NoError(t, err)
	require.Equal(t, []string{stepValidate, stepCheck, stepBegin, stepPublish}, f.steps())
	require.True(t, f.begun.CreateConversation, "the store creates a first conversation in the BeginRun transaction")
	require.Equal(t, testAgentID, f.checkedAgent)
	require.Equal(t, &modelID, f.checkedModel)
	require.Equal(t, testRunID, started.RunID)
	require.Equal(t, testNow.Add(time.Minute), started.DeadlineAt, "the run deadline is CORE_CHAT_RUN_DEADLINE from now")
	require.Equal(t, []string{"outbox-1"}, f.published)
}

func TestChatBegin_AnExistingConversationDecidesTheAgentForTheModelCheck(t *testing.T) {
	f := &chatFakes{conversation: convmodel.Conversation{ID: testConversationID, AgentID: testAgentID}}

	_, err := newChatService(f).Begin(context.Background(), submitRequest(nil))

	require.NoError(t, err)
	require.Equal(t, []string{stepValidate, stepEnsure, stepCheck, stepBegin, stepPublish}, f.steps())
	require.Equal(t, testAgentID, f.checkedAgent)
	require.Equal(t, testAgentID, f.begun.AgentID)
	require.False(t, f.begun.CreateConversation)
}

func TestChatBegin_ARejectedModelStartsNothing(t *testing.T) {
	f := &chatFakes{checkErr: errors.ErrLLMModelCapabilityMismatch}
	agent := testAgentID

	_, err := newChatService(f).Begin(context.Background(), submitRequest(&agent))

	require.ErrorIs(t, err, errors.ErrLLMModelCapabilityMismatch)
	require.Equal(t, []string{stepValidate, stepCheck}, f.steps(), "no conversation row, no run, no job")
}

// 4.1-4 / D1: over the daily cap the request is refused before anything is stored or queued, so the controller can
// still answer plain JSON. The check runs after Validate, so a malformed request keeps VALIDATION_FAILED.
func TestBegin_RefusesOverDailyBudgetBeforeBeginRun(t *testing.T) {
	f := &chatFakes{budgetErr: errors.ErrBudgetDailyExceeded}
	agent := testAgentID

	_, err := newChatService(f).Begin(context.Background(), submitRequest(&agent))

	require.ErrorIs(t, err, errors.ErrBudgetDailyExceeded)
	require.Equal(t, 1, f.budgetCalls)
	require.Equal(t, []string{stepValidate}, f.stepsBeforeBudget, "the budget is checked right after Validate")
	require.Equal(t, []string{stepValidate}, f.steps(), "no model check, conversation, BeginRun or publish after a refusal")
	require.Empty(t, f.published, "no outbox row, so no job")
}

func TestBegin_AMalformedRequestKeepsValidationFailedOverTheBudget(t *testing.T) {
	f := &chatFakes{
		validateErr: errors.FieldError("message", errors.FieldCodeRequired), budgetErr: errors.ErrBudgetDailyExceeded,
	}

	_, err := newChatService(f).Begin(context.Background(), submitRequest(nil))

	require.ErrorIs(t, err, errors.ErrValidationFailed)
	require.Zero(t, f.budgetCalls, "Validate refuses first")
}

func TestBegin_UnderTheDailyBudgetStartsTheRun(t *testing.T) {
	f := &chatFakes{}
	agent := testAgentID

	_, err := newChatService(f).Begin(context.Background(), submitRequest(&agent))

	require.NoError(t, err)
	require.Equal(t, 1, f.budgetCalls)
	require.Equal(t, []string{stepValidate, stepCheck, stepBegin, stepPublish}, f.steps())
}

func TestChatBegin_AnInvalidRequestStartsNothing(t *testing.T) {
	f := &chatFakes{validateErr: errors.FieldError("message", errors.FieldCodeRequired)}

	_, err := newChatService(f).Begin(context.Background(), submitRequest(nil))

	require.ErrorIs(t, err, errors.ErrValidationFailed)
	require.Equal(t, []string{stepValidate}, f.steps())
}

func TestChatBegin_TheRunCarriesTheMessageModelLocaleAndAFreshAssistantID(t *testing.T) {
	f := &chatFakes{}
	agent := testAgentID
	modelID := uuid.New()
	request := submitRequest(&agent)
	request.ModelID = &modelID

	_, err := newChatService(f).Begin(context.Background(), request)

	require.NoError(t, err)
	require.Equal(t, convmodel.TriggerSubmitMessage, f.begun.Trigger)
	require.Equal(t, "en", f.begun.Locale)
	require.Equal(t, &modelID, f.begun.RequestedModelID)
	require.Equal(t, testNow.Add(time.Minute), f.begun.Deadline)
	require.NotNil(t, f.begun.UserMessage)
	require.Equal(t, "u-1", f.begun.UserMessage.ID)
	require.JSONEq(t, `[{"type":"text","text":"Xin chào"}]`, string(f.begun.UserMessage.Parts))
	require.NotEmpty(t, f.begun.AssistantMessageID)
	require.NotEqual(t, "u-1", f.begun.AssistantMessageID)
}

func TestChatBegin_AFailedPublishIsNotFatal(t *testing.T) {
	f := &chatFakes{publishErr: stderrors.New("redis down")}
	agent := testAgentID

	started, err := newChatService(f).Begin(context.Background(), submitRequest(&agent))

	require.NoError(t, err, "the outbox relay publishes the job within its poll interval")
	require.Equal(t, testRunID, started.RunID)
}

func TestChatBegin_ABeginFailureIsReturnedAndPublishesNothing(t *testing.T) {
	f := &chatFakes{beginErr: errors.ErrRunAlreadyActive}
	agent := testAgentID

	_, err := newChatService(f).Begin(context.Background(), submitRequest(&agent))

	require.ErrorIs(t, err, errors.ErrRunAlreadyActive)
	require.Equal(t, []string{stepValidate, stepCheck, stepBegin}, f.steps(), "a first send must not create a conversation before BeginRun")
	require.True(t, f.begun.CreateConversation)
	require.Empty(t, f.published)
}

func regenerateRequest(messageID string) model.ChatRequest {
	return model.ChatRequest{ConversationID: testConversationID, Trigger: model.TriggerRegenerate, MessageID: messageID, UserID: testUserID}
}

func historyEndingWith(role, id string) convmodel.History {
	return convmodel.History{
		Conversation: convmodel.Conversation{ID: testConversationID, AgentID: testAgentID},
		Messages:     []convmodel.Message{{ID: "u-1", Role: convmodel.RoleUser}, {ID: id, Role: role}},
	}
}

func TestChatBegin_RegenerateReplacesTheAnswerUnderTheSameID(t *testing.T) {
	f := &chatFakes{history: historyEndingWith(convmodel.RoleAssistant, "a-7")}

	_, err := newChatService(f).Begin(context.Background(), regenerateRequest("a-7"))

	require.NoError(t, err)
	require.Equal(t, []string{stepValidate, stepHistory, stepCheck, stepBegin, stepPublish}, f.steps())
	require.Equal(t, convmodel.TriggerRegenerateMessage, f.begun.Trigger)
	require.Equal(t, "a-7", f.begun.RegenerateMessageID)
	require.Equal(t, "a-7", f.begun.AssistantMessageID, "R6: the new answer takes the dropped answer's id")
	require.Equal(t, testAgentID, f.begun.AgentID)
	require.Nil(t, f.begun.UserMessage)
}

func TestChatBegin_RegenerateOnAUserMessageMintsANewAssistantID(t *testing.T) {
	f := &chatFakes{history: historyEndingWith(convmodel.RoleUser, "u-9")}

	_, err := newChatService(f).Begin(context.Background(), regenerateRequest("u-9"))

	require.NoError(t, err)
	require.Equal(t, "u-9", f.begun.RegenerateMessageID)
	require.NotEmpty(t, f.begun.AssistantMessageID)
	require.NotEqual(t, "u-9", f.begun.AssistantMessageID, "a user id would collide with the stored user message")
}

func TestChatBegin_RegenerateOfAnUnknownConversationIsNotFound(t *testing.T) {
	f := &chatFakes{historyErr: errors.ErrConversationNotFound}

	_, err := newChatService(f).Begin(context.Background(), regenerateRequest("a-7"))

	require.ErrorIs(t, err, errors.ErrConversationNotFound)
	require.Equal(t, []string{stepValidate, stepHistory}, f.steps())
}

func TestChatBegin_RegenerateRejectsAnotherAgent(t *testing.T) {
	f := &chatFakes{history: historyEndingWith(convmodel.RoleAssistant, "a-7")}
	other := uuid.New()
	request := regenerateRequest("a-7")
	request.AgentID = &other

	_, err := newChatService(f).Begin(context.Background(), request)

	require.ErrorIs(t, err, errors.ErrValidationFailed)
	require.NotContains(t, f.steps(), stepBegin)
}

// --- Follow ---

func startedRun() model.StartedRun {
	return model.StartedRun{RunID: testRunID, AssistantMessageID: "a-1", DeadlineAt: testNow.Add(time.Minute)}
}

type sink struct{ events []model.Event }

func (s *sink) emit(event model.Event) error {
	s.events = append(s.events, event)
	return nil
}

func TestChatFollow_ARelayedTerminalEndsTheStreamWithoutAnotherEvent(t *testing.T) {
	f := &chatFakes{events: []model.Event{model.TextDelta{ID: "t", Delta: "x"}, model.Finish{}}, outcome: runstream.TerminalRelayed}
	out := &sink{}

	newChatService(f).Follow(context.Background(), startedRun(), out.emit)

	require.Equal(t, []model.Event{model.TextDelta{ID: "t", Delta: "x"}, model.Finish{}}, out.events)
	require.Empty(t, f.stopped)
}

func TestChatFollow_AWorkerErrorTerminalIsNotOverwrittenByTheRelayPolicy(t *testing.T) {
	failure := model.Error{Code: string(errors.CodeRunDeadlineExceeded), Message: "m"}
	f := &chatFakes{events: []model.Event{failure}, outcome: runstream.TerminalRelayed,
		rows: []convmodel.Run{{Status: convmodel.RunStatusFailed, ErrorCode: string(errors.CodeRunDeadlineExceeded)}}}
	out := &sink{}

	newChatService(f).Follow(context.Background(), startedRun(), out.emit)

	require.Equal(t, []model.Event{failure}, out.events)
}

func TestChatFollow_WithoutATerminalTheRowDecidesTheEnding(t *testing.T) {
	tests := []struct {
		name string
		row  convmodel.Run
		want errors.Code
	}{
		{"completed row", convmodel.Run{Status: convmodel.RunStatusCompleted}, errors.CodeRunStreamIncomplete},
		{"cancelled row", convmodel.Run{Status: convmodel.RunStatusCancelled}, errors.CodeRunStreamIncomplete},
		{"failed row", convmodel.Run{Status: convmodel.RunStatusFailed, ErrorCode: string(errors.CodeRunInterrupted)}, errors.CodeRunInterrupted},
		{"running past the finish window", convmodel.Run{Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(-time.Hour)}, errors.CodeRunInterrupted},
		{"running inside the window", convmodel.Run{Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(time.Minute)}, errors.CodeRunStreamIncomplete},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &chatFakes{outcome: runstream.RowEnded, rows: []convmodel.Run{tc.row}}
			out := &sink{}

			newChatService(f).Follow(context.Background(), startedRun(), out.emit)

			require.Len(t, out.events, 1)
			failure, ok := out.events[0].(model.Error)
			require.True(t, ok, "%T", out.events[0])
			require.Equal(t, string(tc.want), failure.Code)
			require.Empty(t, f.stopped, "a run that is not cancelled by a disconnect is never stopped by the relay")
		})
	}
}

func TestChatFollow_ARedisFailureFallsBackToTheRowAndIsNotStopped(t *testing.T) {
	f := &chatFakes{outcome: runstream.NoTerminal, followErr: errors.ErrRagxUnavailable, rows: []convmodel.Run{{Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(time.Minute)}}}
	out := &sink{}

	newChatService(f).Follow(context.Background(), startedRun(), out.emit)

	require.Len(t, out.events, 1)
	require.Equal(t, string(errors.CodeRunStreamIncomplete), out.events[0].(model.Error).Code)
	require.Empty(t, f.stopped)
}

func TestChatFollow_ADisconnectStopsARunThatIsStillRunning(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &chatFakes{outcome: runstream.NoTerminal, followErr: context.Canceled,
		rows:      []convmodel.Run{{Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(time.Minute)}},
		followCtx: func(context.Context) { cancel() }}
	out := &sink{}

	newChatService(f).Follow(ctx, startedRun(), out.emit)

	require.Empty(t, out.events, "nobody is listening")
	require.Equal(t, []time.Time{testNow.Add(time.Minute).Add(testChatConfig().FinishTimeout)}, f.stopped,
		"the stop key lives until deadline_at + finish timeout")
}

func TestChatFollow_ADisconnectLeavesAFinishedRunAlone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &chatFakes{outcome: runstream.NoTerminal, followErr: context.Canceled,
		rows:      []convmodel.Run{{Status: convmodel.RunStatusCompleted}},
		followCtx: func(context.Context) { cancel() }}

	newChatService(f).Follow(ctx, startedRun(), (&sink{}).emit)

	require.Empty(t, f.stopped)
}

func TestChatFollow_AFailedWriteCountsAsADisconnect(t *testing.T) {
	f := &chatFakes{events: []model.Event{model.TextDelta{ID: "t", Delta: "x"}},
		rows: []convmodel.Run{{Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(time.Minute)}}}

	newChatService(f).Follow(context.Background(), startedRun(), func(model.Event) error { return stderrors.New("write: broken pipe") })

	require.Len(t, f.stopped, 1)
}

// --- Stop ---

func TestChatStop_AskForAStopOnARunningRun(t *testing.T) {
	f := &chatFakes{rows: []convmodel.Run{
		{ID: testRunID, Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(time.Minute)},
		{ID: testRunID, Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(time.Minute)},
	}}

	status, err := newChatService(f).Stop(context.Background(), testRunID)

	require.NoError(t, err)
	require.Equal(t, convmodel.RunStatusRunning, status, "the row's status once the call returns; the worker ends it a moment later")
	require.Len(t, f.stopped, 1)
}

// R5: nobody listens to a parked run, so a Stop writes to the database through the store and publishes nothing. The
// close itself (approvals, parts, audit) is pinned on real SQL in tests/integration TestChatApproval_StopClosesAParkedRun.
func TestStop_ParkedRunIsCancelledInDB(t *testing.T) {
	f := &chatFakes{rows: []convmodel.Run{{ID: testRunID, Status: convmodel.RunStatusAwaitingApproval}}}

	status, err := newChatService(f).Stop(context.Background(), testRunID)

	require.NoError(t, err)
	require.Equal(t, convmodel.RunStatusCancelled, status)
	require.Equal(t, []uuid.UUID{testRunID}, f.cancelParked)
	require.Empty(t, f.stopped, "no worker listens to a parked run; nothing is published")
}

// A consume, a new message or the sweep may close the run between the read and the cancel: the answer is then the row's
// own status, like Stop on any finished run, not a 409.
func TestStop_ParkedRunClosedMeanwhileAnswersTheRowStatus(t *testing.T) {
	f := &chatFakes{rows: []convmodel.Run{
		{ID: testRunID, Status: convmodel.RunStatusAwaitingApproval},
		{ID: testRunID, Status: convmodel.RunStatusResumed},
	}, cancelErr: errors.ErrRunNotActive}

	status, err := newChatService(f).Stop(context.Background(), testRunID)

	require.NoError(t, err)
	require.Equal(t, convmodel.RunStatusResumed, status)
	require.Empty(t, f.stopped)
}

func TestStop_ParkedRunCancelFailureIsReturned(t *testing.T) {
	f := &chatFakes{rows: []convmodel.Run{{ID: testRunID, Status: convmodel.RunStatusAwaitingApproval}}, cancelErr: errors.ErrInternalError}

	_, err := newChatService(f).Stop(context.Background(), testRunID)

	require.ErrorIs(t, err, errors.ErrInternalError)
}

func TestChatStop_IsIdempotentOnAFinishedRun(t *testing.T) {
	f := &chatFakes{rows: []convmodel.Run{{ID: testRunID, Status: convmodel.RunStatusCancelled}}}

	status, err := newChatService(f).Stop(context.Background(), testRunID)

	require.NoError(t, err)
	require.Equal(t, convmodel.RunStatusCancelled, status)
	require.Empty(t, f.stopped)
}

// W9: a stop keeps its own request id and joins the run's trail through run_id, also when the run is not found.
func TestChatStop_LogsTheRunIDAndTheOutcome(t *testing.T) {
	for name, tc := range map[string]struct {
		fakes      *chatFakes
		wantStatus string
		wantCode   string
	}{
		"a running run":  {&chatFakes{rows: []convmodel.Run{{Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(time.Minute)}}}, "running", ""},
		"a finished run": {&chatFakes{rows: []convmodel.Run{{Status: convmodel.RunStatusCancelled}}}, "cancelled", ""},
		"an unknown run": {&chatFakes{statusErr: errors.ErrNotFound}, "", string(errors.CodeNotFound)},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			cfg := testChatConfig()
			svc := service.NewChatService(service.ChatDeps{Checks: tc.fakes, Store: tc.fakes, Jobs: tc.fakes, Stream: tc.fakes, Control: tc.fakes,
				Config: cfg, Log: slog.New(slog.NewJSONHandler(&logs, nil)), Now: func() time.Time { return testNow }})

			_, _ = svc.Stop(context.Background(), testRunID)

			var record map[string]any
			require.NoError(t, json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &record))
			require.Equal(t, "chat stop requested", record["msg"])
			require.Equal(t, testRunID.String(), record["run_id"])
			require.Equal(t, tc.wantStatus, record["status"])
			if tc.wantCode != "" {
				require.Equal(t, tc.wantCode, record["error_code"])
			}
		})
	}
}

func TestChatStop_ARunTheUserCannotSeeIsNotFound(t *testing.T) {
	f := &chatFakes{statusErr: errors.ErrNotFound}

	_, err := newChatService(f).Stop(context.Background(), testRunID)

	require.ErrorIs(t, err, errors.ErrNotFound)
	require.Empty(t, f.stopped)
}

func TestChatStop_AFailedStopIsReturned(t *testing.T) {
	f := &chatFakes{stopErr: errors.ErrInternalError, rows: []convmodel.Run{{Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(time.Minute)}}}

	_, err := newChatService(f).Stop(context.Background(), testRunID)

	require.ErrorIs(t, err, errors.ErrInternalError)
}

func continuationReq(conversationID uuid.UUID, assistantID string, decisions ...approvalmodel.Decision) model.ChatRequest {
	return model.ChatRequest{
		ConversationID: conversationID, Trigger: model.TriggerSubmit, UserID: testUserID, Lang: errors.LangVI,
		Continuation: &model.Continuation{AssistantMessageID: assistantID, Decisions: decisions},
	}
}

// parkedFakes is a store whose conversation has a run waiting on asst_1 with a model the composer picked.
func parkedFakes() (*chatFakes, uuid.UUID) {
	requested := uuid.New()
	f := &chatFakes{
		conversation: convmodel.Conversation{ID: testConversationID, AgentID: testAgentID},
		parkedRun: convmodel.Run{ID: uuid.New(), ConversationID: testConversationID, AssistantMessageID: "asst_1",
			Status: convmodel.RunStatusAwaitingApproval, RequestedModelID: &requested},
	}
	return f, requested
}

func TestBegin_ContinuationChecksBeforeItConsumesAnything(t *testing.T) {
	f, requested := parkedFakes()

	started, err := newChatService(f).Begin(context.Background(),
		continuationReq(testConversationID, "asst_1", dec("appr_1", "call_1", true, false), dec("appr_2", "call_2", false, false)))

	require.NoError(t, err)
	require.Equal(t, []string{stepValidate, stepParked, stepCheck, stepContinue, stepPublish}, f.steps(),
		"parked run, then the model check, then the one transaction, then the job")
	require.Equal(t, 1, f.budgetCalls, "the daily check runs at every Begin, continuations included (R6)")
	require.Equal(t, []string{stepValidate}, f.stepsBeforeBudget)
	require.Equal(t, testAgentID, f.checkedAgent, "CheckModel uses the Agent of the conversation ParkedRun returns")
	require.Equal(t, &requested, f.checkedModel, "CheckModel uses the parked run's requested model")
	require.Equal(t, "asst_1", f.parkedFor)
	require.Equal(t, []approvalmodel.Decision{dec("appr_1", "call_1", true, false), dec("appr_2", "call_2", false, false)}, f.continued.Decisions)
	require.Equal(t, testUserID, f.continued.UserID)
	require.Equal(t, testNow.Add(time.Minute), f.continued.Deadline, "a continuation gets a fresh deadline")
	require.Equal(t, testRunID, started.RunID)
	require.Equal(t, "asst_1", started.AssistantMessageID, "the continuation writes into the same assistant message")
	require.Equal(t, []string{"outbox-2"}, f.published)
}

func TestBegin_ContinuationDailyCapRefusedLeavesApprovalsPending(t *testing.T) {
	f, _ := parkedFakes()
	f.budgetErr = errors.ErrBudgetDailyExceeded

	_, err := newChatService(f).Begin(context.Background(), continuationReq(testConversationID, "asst_1", dec("appr_1", "call_1", true, false)))

	require.ErrorIs(t, err, errors.ErrBudgetDailyExceeded)
	require.Equal(t, []string{stepValidate}, f.steps(), "refused before the store was even read")
	require.Empty(t, f.published)
}

func TestBegin_ContinuationModelUnavailableLeavesApprovalsPending(t *testing.T) {
	f, requested := parkedFakes()
	f.checkErr = errors.ErrLLMModelCapabilityMismatch // the parked run's model was deactivated while it waited

	_, err := newChatService(f).Begin(context.Background(), continuationReq(testConversationID, "asst_1", dec("appr_1", "call_1", true, false)))

	require.ErrorIs(t, err, errors.ErrLLMModelCapabilityMismatch)
	require.Equal(t, []string{stepValidate, stepParked, stepCheck}, f.steps(), "R3: checked before consuming")
	require.Equal(t, &requested, f.checkedModel)
	require.Equal(t, testAgentID, f.checkedAgent)
	require.Empty(t, f.published)
}

func TestBegin_ContinuationOnRunThatIsNotParked(t *testing.T) {
	f, _ := parkedFakes()
	f.parkedErr = errors.ErrToolApprovalClosed

	_, err := newChatService(f).Begin(context.Background(), continuationReq(testConversationID, "asst_1", dec("appr_1", "call_1", true, false)))

	require.ErrorIs(t, err, errors.ErrToolApprovalClosed)
	require.Equal(t, []string{stepValidate, stepParked}, f.steps())
}

func TestBegin_ContinuationOnAnotherUsersConversation(t *testing.T) {
	f, _ := parkedFakes()
	f.parkedErr = errors.ErrConversationNotFound

	_, err := newChatService(f).Begin(context.Background(), continuationReq(testConversationID, "asst_1", dec("appr_1", "call_1", true, false)))

	require.ErrorIs(t, err, errors.ErrConversationNotFound)
	require.Empty(t, f.published)
}

func TestBegin_ContinuationTheStoreClosesIsNeverPublished(t *testing.T) {
	f, _ := parkedFakes()
	f.continueErr = errors.ErrToolApprovalClosed // a second tab got there first

	_, err := newChatService(f).Begin(context.Background(), continuationReq(testConversationID, "asst_1", dec("appr_1", "call_1", true, false)))

	require.ErrorIs(t, err, errors.ErrToolApprovalClosed)
	require.Equal(t, []string{stepValidate, stepParked, stepCheck, stepContinue}, f.steps(), "no job for a continuation that was not begun")
	require.Empty(t, f.published)
}
