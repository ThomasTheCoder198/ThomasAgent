package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// fakeRunner is a ChatRunner: Begin records the request (and the context's tenant and caller), Follow plays a script.
type fakeRunner struct {
	mu        sync.Mutex
	begun     []chatmodel.ChatRequest
	ctxTenant string
	ctxCaller mcpcaller.Caller
	beginErr  []error // consumed one per Begin call
	started   chatmodel.StartedRun
	follow    func(emit func(chatmodel.Event) error)
}

func (f *fakeRunner) Begin(ctx context.Context, req chatmodel.ChatRequest) (chatmodel.StartedRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.begun = append(f.begun, req)
	f.ctxTenant, _ = tenant.ID(ctx)
	f.ctxCaller, _ = mcpcaller.From(ctx)
	if len(f.beginErr) > 0 {
		err := f.beginErr[0]
		f.beginErr = f.beginErr[1:]
		if err != nil {
			return chatmodel.StartedRun{}, err
		}
	}
	return f.started, nil
}

func (f *fakeRunner) Follow(_ context.Context, _ chatmodel.StartedRun, emit func(chatmodel.Event) error) {
	f.follow(emit)
}

func (f *fakeRunner) Stop(context.Context, uuid.UUID) (convmodel.RunStatus, error) {
	return convmodel.RunStatusCancelled, nil
}

type fakeLimits struct {
	err   error
	calls int
}

func (f *fakeLimits) Check(context.Context, model.Key) error {
	f.calls++
	return f.err
}

func answerScript(text string) func(emit func(chatmodel.Event) error) {
	return func(emit func(chatmodel.Event) error) {
		_ = emit(chatmodel.TextStart{ID: "t"})
		_ = emit(chatmodel.TextDelta{ID: "t", Delta: text})
		_ = emit(chatmodel.TextEnd{ID: "t"})
		_ = emit(chatmodel.Finish{})
	}
}

type askHarness struct {
	svc    AskService
	runner *fakeRunner
	limits *fakeLimits
	caller Caller
}

const testMessageMaxRunes = 20

func idleTicker(time.Duration) (<-chan time.Time, func()) { return make(chan time.Time), func() {} }

func newAskHarness(t *testing.T) askHarness {
	t.Helper()
	runner := &fakeRunner{started: chatmodel.StartedRun{ConversationID: uuid.New(), RunID: uuid.New()}, follow: answerScript("ok")}
	limits := &fakeLimits{}
	caller := Caller{KeyID: uuid.New(), AgentID: uuid.New(), TenantID: testOrg}
	caller.Key = model.Key{ID: caller.KeyID, AgentID: caller.AgentID, TenantID: testOrg}
	svc := NewAskService(AskServiceParams{
		Runner: runner, Limits: limits, MessageMaxRunes: testMessageMaxRunes,
		Cfg:       config.MCPServerConfig{MaxConcurrentPerKey: 4, ProgressInterval: time.Second},
		NewID:     func() string { return "msg-1" },
		NewTicker: idleTicker,
	})
	return askHarness{svc: svc, runner: runner, limits: limits, caller: caller}
}

func TestAsk_FailedRunIsToolError(t *testing.T) {
	h := newAskHarness(t)
	h.runner.follow = func(emit func(chatmodel.Event) error) {
		_ = emit(chatmodel.Error{Code: string(errors.CodeRunToolAborted), Message: "internal cause"})
	}
	_, err := h.svc.Ask(context.Background(), h.caller, dto.AskInput{Question: "hi"}, func(string) {})
	require.ErrorIs(t, err, errors.ErrRunToolAborted)
}

func TestAsk_SameConversationTwiceAtOnce(t *testing.T) {
	h := newAskHarness(t)
	h.runner.beginErr = []error{nil, errors.ErrRunAlreadyActive}
	release, inFollow := make(chan struct{}), make(chan struct{})
	h.runner.follow = func(emit func(chatmodel.Event) error) {
		close(inFollow)
		<-release
		answerScript("first answer")(emit)
	}
	conv := uuid.NewString()
	first := make(chan dto.AskOutput, 1)
	failed := make(chan error, 1)
	go func() {
		out, err := h.svc.Ask(context.Background(), h.caller, dto.AskInput{Question: "one", ConversationID: conv}, func(string) {})
		failed <- err
		first <- out
	}()
	<-inFollow
	_, err := h.svc.Ask(context.Background(), h.caller, dto.AskInput{Question: "two", ConversationID: conv}, func(string) {})
	require.ErrorIs(t, err, errors.ErrRunAlreadyActive)
	close(release)
	require.NoError(t, <-failed)
	require.Equal(t, "first answer", (<-first).Answer)
}

func TestAsk_RequestBuiltFromCallerOnly(t *testing.T) {
	h := newAskHarness(t)
	conv := uuid.New()
	out, err := h.svc.Ask(context.Background(), h.caller, dto.AskInput{Question: "  hello  ", ConversationID: conv.String(), Lang: "en"}, func(string) {})
	require.NoError(t, err)
	require.Equal(t, "ok", out.Answer)
	require.Equal(t, h.runner.started.ConversationID.String(), out.ConversationID)
	require.Equal(t, 1, h.limits.calls)

	req := h.runner.begun[0]
	require.Equal(t, chatmodel.ChannelMCP, req.Channel)
	require.Equal(t, chatmodel.TriggerSubmit, req.Trigger)
	require.Equal(t, h.caller.KeyID, req.MCPKeyID)
	require.Equal(t, &h.caller.AgentID, req.AgentID)
	require.Equal(t, conv, req.ConversationID)
	require.Equal(t, errors.LangEN, req.Lang)
	require.Equal(t, 4, req.MaxKeyRuns)
	require.Equal(t, "msg-1", req.Message.ID)
	require.Equal(t, "hello", req.Message.Text)
	require.JSONEq(t, `[{"type":"text","text":"hello"}]`, string(req.Message.Parts))
	require.Nil(t, req.ModelID)
	require.Equal(t, uuid.Nil, req.UserID)
	require.Nil(t, req.WidgetID)
	require.Equal(t, testOrg, h.runner.ctxTenant)
	require.Equal(t, mcpcaller.Caller{KeyID: h.caller.KeyID, AgentID: h.caller.AgentID}, h.runner.ctxCaller)
}

func TestAsk_RefusedInputOrLimitNeverStartsARun(t *testing.T) {
	for name, in := range map[string]dto.AskInput{
		"empty":        {Question: "   "},
		"too long":     {Question: strings.Repeat("a", testMessageMaxRunes+1)},
		"bad id":       {Question: "q", ConversationID: "nope"},
		"nil id":       {Question: "q", ConversationID: uuid.Nil.String()},
		"unknown lang": {Question: "q", Lang: "fr"},
	} {
		h := newAskHarness(t)
		_, err := h.svc.Ask(context.Background(), h.caller, in, func(string) {})
		require.ErrorIs(t, err, errors.ErrValidationFailed, name)
		require.Empty(t, h.runner.begun, name)
		require.Zero(t, h.limits.calls, name)
	}
	h := newAskHarness(t)
	h.limits.err = errors.ErrMCPBudgetExceeded
	_, err := h.svc.Ask(context.Background(), h.caller, dto.AskInput{Question: "q"}, func(string) {})
	require.ErrorIs(t, err, errors.ErrMCPBudgetExceeded)
	require.Empty(t, h.runner.begun)
}

func TestAsk_ProgressTicksAndStatusLabels(t *testing.T) {
	h := newAskHarness(t)
	ticks := make(chan time.Time)
	svc := NewAskService(AskServiceParams{
		Runner: h.runner, Limits: h.limits, MessageMaxRunes: 100, NewID: func() string { return "m" },
		Cfg: config.MCPServerConfig{MaxConcurrentPerKey: 4, ProgressInterval: time.Second},
		NewTicker: func(d time.Duration) (<-chan time.Time, func()) {
			require.Equal(t, time.Second, d)
			return ticks, func() {}
		},
	})
	messages := make(chan string, 8)
	h.runner.follow = func(emit func(chatmodel.Event) error) {
		_ = emit(chatmodel.Status{Label: "Searching the KB…", Key: chatmodel.StatusSearchingKB})
		require.Equal(t, "Searching the KB…", <-messages)
		ticks <- time.Time{}
		require.Equal(t, "Searching the KB…", <-messages) // a tick repeats the last label so the client sees life
		_ = emit(chatmodel.Status{Label: "Checking citations…"})
		require.Equal(t, "Checking citations…", <-messages)
		answerScript("done")(emit)
	}
	out, err := svc.Ask(context.Background(), h.caller, dto.AskInput{Question: "q"}, func(m string) { messages <- m })
	require.NoError(t, err)
	require.Equal(t, "done", out.Answer)
}
