package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

var (
	testKBID           = uuid.MustParse("3c2f8d4b-0000-4000-8000-000000000003")
	testAgentID        = uuid.MustParse("4d3a9e5c-0000-4000-8000-000000000004")
	testUserID         = uuid.MustParse("5e4baf6d-0000-4000-8000-000000000005")
	testConversationID = uuid.MustParse("6f5cb07e-0000-4000-8000-000000000006")
)

const (
	testRequestID      = "req_run-loop-test"
	testOrgID          = "org-a" // the org whose run the harness executes; the ledger takes its tenant from ctx
	testAssistantID    = "a-run-1"
	testApprovalTTL    = 30 * time.Minute
	saveTimeoutForTest = 50 * time.Millisecond // short so the hung-write test finishes quickly
	testFileVersion    = 2                     // the ingested version searchData's results report (Codex round 2 #4)
)

func testChatConfig() config.ChatConfig {
	return config.ChatConfig{
		MaxSteps: 6, RunDeadline: 10 * time.Second, HistoryTurns: 20, CompactionRatio: 0.7, CompactionKeepTurns: 4, CompactionMaxPages: 4,
		RouterThreshold: 0.85, CitationFlagBelow: 0.5, CitationMaxPairs: 16, ToolOutputMaxChars: 32000,
		TitleMaxRunes: 60, MessageMaxRunes: 8000, SteerMaxPending: 5, SteerMaxRunes: 2000, DefaultContextWindow: 128000,
		FinishTimeout: 5 * time.Second, MaxParallelTools: 4, MaxToolCallsPerStep: 8, MaxOutputTokens: 512,
		TitleMaxOutputTokens: 32, SummaryMaxOutputTokens: 256, HousekeepingTimeout: 5 * time.Second, CitationRegenerateMax: 1,
	}
}

// memoryStore is an in-memory RunStore with the semantics of ChatStoreImpl: messages in seq order, fenced writes.
type memoryStore struct {
	mu        sync.Mutex
	messages  []convmodel.Message
	steps     []convmodel.RunStep
	finished  []convmodel.Run
	assistant []convmodel.Message
	finishes  int
	summary   string
	peak      int64
	// conv is the stored conversation a test seeds (seedConversation); summaryThrough and title are what SaveSummary and
	// SetTitle wrote.
	conv           convmodel.Conversation
	summaryThrough int64
	title          string
	// finishErr, when set, fails FinishRun for the messages it returns an error for (save-failure tests). It gets
	// the call's context so a test can block until the write times out.
	finishErr func(ctx context.Context, assistant convmodel.Message) error
	// stepErr, when set, fails RecordStep (a lost lease is errors.ErrRunLeaseLost).
	stepErr func(step convmodel.RunStep) error
	// parks is what ParkRun stored, in order; parkErr fails it; closedApprovals are the approvals FinishRun stored closed.
	parks           []parkWrite
	parkErr         error
	closedApprovals []approvalmodel.Approval
	// resume is what LoadResume answers for a continuation (parkedState seeds it); resumeErr fails it. historyExcluded
	// is the message id the last LoadHistory left out, and continuations counts the ends of runs that continued a parked one.
	resume          convmodel.ResumeState
	resumeErr       error
	historyExcluded string
	continuedEnds   []string
}

// parkWrite is one ParkRun call: the run row as the executor ended it, the stored assistant message, the parked state
// (runs.pending_approval) and the pending approvals.
type parkWrite struct {
	Run       convmodel.Run
	Assistant convmodel.Message
	State     json.RawMessage
	Approvals []approvalmodel.Approval
}

// LoadHistory mirrors M2a (A2-15): the latest turns×2 messages, then only those after the summary.
func (s *memoryStore) LoadHistory(_ context.Context, conversationID uuid.UUID, turns int, excludeMessageID string) (convmodel.History, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.historyExcluded = excludeMessageID
	var candidates []convmodel.Message
	for _, m := range s.messages {
		if excludeMessageID == "" || m.ID != excludeMessageID {
			candidates = append(candidates, m)
		}
	}
	latest := candidates[max(0, len(candidates)-turns*2):] // a turn is a user message and its answer
	var kept []convmodel.Message
	for _, m := range latest {
		if m.Seq > s.summaryThrough {
			kept = append(kept, m)
		}
	}
	conv := s.conv
	conv.ID, conv.AgentID, conv.UserID = conversationID, testAgentID, testUserID
	conv.Summary, conv.SummaryThroughSeq = s.summary, s.summaryThrough
	return convmodel.History{Conversation: conv, Messages: kept, PeakInputTokens: s.peak}, nil
}

func (s *memoryStore) LoadResume(context.Context, convmodel.Run) (convmodel.ResumeState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resume, s.resumeErr
}

// ListMessagesRange pages afterSeq < seq <= throughSeq, oldest first, as the repository does.
func (s *memoryStore) ListMessagesRange(_ context.Context, _ uuid.UUID, afterSeq, throughSeq int64, limit int) ([]convmodel.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []convmodel.Message
	for _, m := range s.messages {
		if m.Seq > afterSeq && m.Seq <= throughSeq && len(out) < limit {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *memoryStore) SaveSummary(_ context.Context, _ uuid.UUID, summary string, throughSeq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summary, s.summaryThrough = summary, throughSeq
	return nil
}

func (s *memoryStore) SetTitleIfUntitled(_ context.Context, _ uuid.UUID, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.title, s.conv.Title = title, title
	return nil
}

func (s *memoryStore) RecordStep(_ context.Context, _ convmodel.Lease, step convmodel.RunStep) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stepErr != nil {
		if err := s.stepErr(step); err != nil {
			return err
		}
	}
	s.steps = append(s.steps, step)
	return nil
}

// FinishRun fails on a done context, as a pgx write does, so a recovery that reuses an expired context fails here.
func (s *memoryStore) FinishRun(ctx context.Context, _ convmodel.Lease, run convmodel.Run, assistant convmodel.Message, closed ...approvalmodel.Approval) error {
	s.mu.Lock()
	s.finishes++
	s.mu.Unlock()
	if s.finishErr != nil {
		if err := s.finishErr(ctx, assistant); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finished = append(s.finished, run)
	s.closedApprovals = append(s.closedApprovals, closed...)
	if assistant.ID != "" {
		s.assistant = append(s.assistant, assistant)
		if s.storeAssistant(run, assistant) {
			s.continuedEnds = append(s.continuedEnds, assistant.ID)
		}
	}
	return nil
}

// storeAssistant mirrors ChatStoreImpl: a continuation updates the message it continues, any other run appends one. It
// reports whether the run was a continuation. The caller holds mu.
func (s *memoryStore) storeAssistant(run convmodel.Run, assistant convmodel.Message) bool {
	assistant.Role = "assistant"
	if run.ResumedFromRunID == nil {
		assistant.Seq = int64(len(s.messages) + 1)
		s.messages = append(s.messages, assistant)
		return false
	}
	for i := range s.messages {
		if s.messages[i].ID == assistant.ID {
			assistant.Seq = s.messages[i].Seq
			s.messages[i] = assistant
		}
	}
	return true
}

// ParkRun mirrors ChatStoreImpl.ParkRun: nothing is stored when it fails, the message and the approvals when it does not.
func (s *memoryStore) ParkRun(ctx context.Context, _ convmodel.Lease, run convmodel.Run, assistant convmodel.Message, parked json.RawMessage, approvals []approvalmodel.Approval) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.parkErr != nil {
		return s.parkErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.parks = append(s.parks, parkWrite{Run: run, Assistant: assistant, State: parked, Approvals: approvals})
	if assistant.ID != "" && s.storeAssistant(run, assistant) {
		s.continuedEnds = append(s.continuedEnds, assistant.ID)
	}
	return nil
}

// parked is the one ParkRun call a test expects.
func (s *memoryStore) parked(t *testing.T) parkWrite {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Len(t, s.parks, 1, "the run parked exactly once")
	return s.parks[0]
}

func (s *memoryStore) parkCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.parks)
}

func (s *memoryStore) failPark(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parkErr = err
}

func (s *memoryStore) finishedApprovals() []approvalmodel.Approval {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]approvalmodel.Approval(nil), s.closedApprovals...)
}

func (s *memoryStore) stepKinds() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	kinds := make([]string, 0, len(s.steps))
	for _, step := range s.steps {
		kinds = append(kinds, string(step.Kind))
	}
	return kinds
}

type fakeAgents struct{ agent agentmodel.Agent }

func (f fakeAgents) Get(_ context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	if id != f.agent.ID {
		return agentmodel.Agent{}, errors.ErrAgentNotFound
	}
	return f.agent, nil
}

// fakeModels resolves every role to the fixture; fast and decision are optional.
type fakeModels struct {
	chat     llmmodel.ResolvedModel
	fast     *llmmodel.ResolvedModel
	decision *llmmodel.ResolvedModel
	// byID answers ResolveModel for pinned and requested models; any other id resolves to chat.
	byID map[uuid.UUID]llmmodel.ResolvedModel
}

func (f fakeModels) Resolve(_ context.Context, role llmmodel.Role) (llmmodel.ResolvedModel, error) {
	switch role {
	case llmmodel.RoleChatDefault:
		return f.chat, nil
	case llmmodel.RoleChatFast:
		if f.fast != nil {
			return *f.fast, nil
		}
	case llmmodel.RoleDecision:
		if f.decision != nil {
			return *f.decision, nil
		}
		if f.fast != nil { // spec §3.3 fallback, as ResolveService does it
			fallback := *f.fast
			fallback.Source = llmmodel.ResolvedSourceFallback
			fallback.FallbackFrom = llmmodel.RoleDecision
			return fallback, nil
		}
	}
	return llmmodel.ResolvedModel{}, errors.ErrLLMRoleNotAssigned
}

func (f fakeModels) ResolveModel(_ context.Context, id uuid.UUID) (llmmodel.ResolvedModel, error) {
	if resolved, ok := f.byID[id]; ok {
		return resolved, nil
	}
	return f.chat, nil
}

type toolCall struct {
	tool  ragx.ToolName
	input map[string]any
}

type fakeTools struct {
	mu       sync.Mutex
	calls    []toolCall
	timeouts []time.Duration // what was left of each call's deadline when it arrived
	answer   func(n int, tool ragx.ToolName, input map[string]any) (json.RawMessage, error)
	trace    string
	traceFor func(n int) string
}

func (f *fakeTools) CallTool(ctx context.Context, kbID uuid.UUID, tool ragx.ToolName, input json.RawMessage) (ragx.ToolResult, error) {
	if kbID != testKBID {
		return ragx.ToolResult{}, fmt.Errorf("unexpected kb %s", kbID)
	}
	var decoded map[string]any
	if err := json.Unmarshal(input, &decoded); err != nil {
		return ragx.ToolResult{}, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, toolCall{tool: tool, input: decoded})
	if deadline, ok := ctx.Deadline(); ok {
		f.timeouts = append(f.timeouts, time.Until(deadline))
	}
	n := len(f.calls)
	f.mu.Unlock()
	data, err := f.answer(n, tool, decoded)
	trace := f.trace
	if f.traceFor != nil {
		trace = f.traceFor(n)
	}
	return ragx.ToolResult{Data: data, TraceID: trace}, err
}

func (f *fakeTools) seen() []toolCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]toolCall(nil), f.calls...)
}

type recordedLLM struct {
	mu    sync.Mutex
	calls []calllog.LLMCall
}

func (r *recordedLLM) LLM(_ context.Context, call calllog.LLMCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call)
}

// fakeControl is the run's control subscription: the test fires Stop, scripts what Check answers, and queues steer
// texts the way the bus would (a wake token plus a list that DrainSteer takes).
type fakeControl struct {
	stopped    chan struct{}
	steered    chan struct{}
	once       sync.Once
	mu         sync.Mutex
	checks     int
	stopAfter  int // Check reports a stop from this call on (1-based); 0 = never
	steerTexts []string
	drains     int
	drainErr   error // DrainSteer fails with it while set
}

func newFakeControl() *fakeControl {
	return &fakeControl{stopped: make(chan struct{}), steered: make(chan struct{}, 1)}
}

// queueSteer adds texts; woken says whether a wake token is pending (a push the run was told about) or not (a push
// the run only finds by its last look).
func (c *fakeControl) queueSteer(woken bool, texts ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.steerTexts = append(c.steerTexts, texts...)
	if woken {
		select {
		case c.steered <- struct{}{}:
		default:
		}
	}
}

func (c *fakeControl) Steered() <-chan struct{} { return c.steered }

func (c *fakeControl) DrainSteer(context.Context) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.drains++
	if c.drainErr != nil {
		return nil, c.drainErr
	}
	out := c.steerTexts
	c.steerTexts = nil
	return out, nil
}

func (c *fakeControl) drainCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.drains
}

func (c *fakeControl) Stopped() <-chan struct{} { return c.stopped }

func (c *fakeControl) fire() { c.once.Do(func() { close(c.stopped) }) }

func (c *fakeControl) Check(context.Context) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.checks++
	if c.stopAfter > 0 && c.checks >= c.stopAfter {
		c.fire()
		return true, nil
	}
	return false, nil
}

func (c *fakeControl) Close() error { return nil }

// emitSink records what the executor emits, and can fail the nth call (a Redis outage or a stream cap).
type emitSink struct {
	mu     sync.Mutex
	events []model.Event
	calls  int
	// failIf, when set, makes Emit return its error for the events it returns one for.
	failIf func(call int, event model.Event) error
}

func (e *emitSink) emit(event model.Event) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	if e.failIf != nil {
		if err := e.failIf(e.calls, event); err != nil {
			return err
		}
	}
	e.events = append(e.events, event)
	return nil
}

func (e *emitSink) all() []model.Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]model.Event(nil), e.events...)
}

// fakeAppTools is the run's AppToolSource: the enabled, active, non-off tools of the Agent's Apps.
type fakeAppTools struct {
	mu    sync.Mutex
	tools []appmodel.OfferedAppTool
	err   error
	calls int
}

func (f *fakeAppTools) OfferedTools(context.Context, uuid.UUID) ([]appmodel.OfferedAppTool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return append([]appmodel.OfferedAppTool(nil), f.tools...), nil
}

// offer adds tools; offering a tool the source already has (same app slug and name) replaces it, like a newly active version.
func (f *fakeAppTools) offer(tools ...appmodel.OfferedAppTool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, tool := range tools {
		replaced := false
		for i, have := range f.tools {
			if have.AppSlug == tool.AppSlug && have.Tool.Name == tool.Tool.Name {
				f.tools[i], replaced = tool, true
			}
		}
		if !replaced {
			f.tools = append(f.tools, tool)
		}
	}
}

func (f *fakeAppTools) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// offeredFixture is one App tool whose schema is closed and empty, as the source returns it.
func offeredFixture(slug, tool string, policy appmodel.Policy) appmodel.OfferedAppTool {
	return appmodel.OfferedAppTool{AppID: uuid.New(), AppSlug: slug, AppName: strings.ToUpper(slug[:1]) + slug[1:], AppVersion: "1.0.0",
		BaseURL: "https://app.example",
		Tool: appmodel.ToolDef{Name: tool, Description: tool, Route: "/" + tool, TimeoutMS: 1000, FailureMode: appmodel.FailureModeSkip,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false}},
		ToolID: uuid.New(), Policy: policy}
}

type harness struct {
	server   *genkitxtest.OpenAIServer
	store    *memoryStore
	tools    *fakeTools
	appTools *fakeAppTools
	// apps is the run's AppCaller and audit its ToolAuditor; logs captures what deps.Log writes.
	apps    *fakeApps
	audit   *fakeAudit
	logs    *logSink
	llm     *recordedLLM
	control *fakeControl
	sink    *emitSink
	deps    service.RunDeps
	// run is the row the worker claimed; tests adjust it (locale, requested model) before executing.
	run convmodel.Run
	// ledger and ledgerRepo are set by withLedger; deps.Ledger stays nil (nothing is recorded) otherwise.
	ledger     *captureLedger
	ledgerRepo *memoryUsageRepo
	// parkedFix is the parked run a continuation test resumes (parkedState).
	parkedFix *parkedFixture
}

func fixtureModel(server *genkitxtest.OpenAIServer, capabilities ...llmmodel.Capability) llmmodel.ResolvedModel {
	if len(capabilities) == 0 {
		capabilities = []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools}
	}
	return llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: server.URL + "/api/v1",
		APIKey: "sk-test-key", KeyVersion: "v1", ModelRef: "test/chat", Capabilities: capabilities,
		ProviderTenantID: tenant.PlatformID,
	}
}

func newHarness(t *testing.T, configure ...func(*harness)) *harness {
	t.Helper()
	server := genkitxtest.NewOpenAIServer(t)
	h := &harness{server: server, store: &memoryStore{}, tools: &fakeTools{}, appTools: &fakeAppTools{}, apps: &fakeApps{}, audit: &fakeAudit{}, logs: &logSink{}, llm: &recordedLLM{}, control: newFakeControl(), sink: &emitSink{}}
	h.deps = service.RunDeps{
		Store: h.store,
		Agents: fakeAgents{agent: agentmodel.Agent{ID: testAgentID, Name: "Hỗ trợ", KBID: testKBID, KBName: "Chính sách",
			Instructions: "Trả lời ngắn gọn."}},
		Models:      fakeModels{chat: fixtureModel(server)},
		Registry:    genkitx.NewModelRegistry(genkitx.Config{CacheSize: 4}),
		Tools:       h.tools,
		AppTools:    h.appTools,
		Apps:        h.apps,
		Audit:       h.audit,
		Calls:       h.llm,
		Config:      testChatConfig(),
		ToolTimeout: 5 * time.Second,
		ApprovalTTL: testApprovalTTL,
		Log:         slog.New(slog.NewJSONHandler(h.logs, nil)),
	}
	h.run = convmodel.Run{
		ID: uuid.New(), ConversationID: testConversationID, AssistantMessageID: testAssistantID,
		Status: convmodel.RunStatusRunning, DeadlineAt: time.Now().Add(h.deps.Config.RunDeadline),
		RequestID: testRequestID, Locale: convmodel.LocaleVI,
	}
	for _, c := range configure {
		c(h)
	}
	return h
}

// offeredToolNames is the tool names the provider received for its nth request, in the order the model reads them.
func (h *harness) offeredToolNames(request int) []string {
	var names []string
	for _, entry := range h.server.Requests()[request].Body["tools"].([]any) {
		function := entry.(map[string]any)["function"].(map[string]any)
		names = append(names, function["name"].(string))
	}
	return names
}

func (h *harness) service(t *testing.T) service.RunService {
	t.Helper()
	svc, err := service.NewRunService(h.deps)
	require.NoError(t, err)
	return svc
}

// seed stores the user message BeginRun would have appended.
func (h *harness) seed(text string) {
	parts := fmt.Sprintf(`[{"type":"text","text":%q}]`, text)
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.messages = append(h.store.messages, convmodel.Message{
		ID: "u-" + uuid.NewString(), Role: "user", Seq: int64(len(h.store.messages) + 1), Parts: json.RawMessage(parts),
	})
}

func (h *harness) input() worker.ExecuteInput {
	return worker.ExecuteInput{
		Run: h.run, Lease: convmodel.Lease{RunID: h.run.ID, Token: uuid.New(), Owner: "test"},
		Emit: h.sink.emit, Control: h.control,
	}
}

// execute runs the executor the way the worker handler does and returns what it returned.
func (h *harness) execute(t *testing.T, ctx context.Context, text string) (model.Event, error) {
	t.Helper()
	h.seed(text)
	return h.service(t).Execute(ctx, h.input())
}

// runObserved executes like runAll, but through the run the test can read from inside a provider call: observed holds
// the run before its first call starts. An atomic pointer, since the provider hooks read it from server goroutines.
func (h *harness) runObserved(t *testing.T, text string, observed *atomic.Pointer[service.ObservedRun]) []model.Event {
	t.Helper()
	h.seed(text)
	run := service.NewObservedRun(h.service(t), tenant.WithID(context.Background(), testOrgID), h.input())
	observed.Store(run)
	terminal, err := run.Execute()
	require.NoError(t, err)
	require.NotNil(t, terminal)
	return append(h.sink.all(), terminal)
}

// run executes under a plain context and returns the emitted events with the terminal event appended, which is the
// order the browser sees them in.
func (h *harness) runAll(t *testing.T, text string) []model.Event {
	t.Helper()
	terminal, err := h.execute(t, tenant.WithID(context.Background(), testOrgID), text)
	require.NoError(t, err)
	require.NotNil(t, terminal, "an executor that ends the run returns the terminal event")
	return append(h.sink.all(), terminal)
}

func eventsOf[T model.Event](events []model.Event) []T {
	var out []T
	for _, event := range events {
		if typed, ok := event.(T); ok {
			out = append(out, typed)
		}
	}
	return out
}

func answerText(events []model.Event) string {
	var b strings.Builder
	for _, delta := range eventsOf[model.TextDelta](events) {
		b.WriteString(delta.Delta)
	}
	return b.String()
}

type chunkSpec struct {
	chunkID string
	source  int
	text    string
}

// searchData answers like ragx kb_search: numbered results, labelled blocks, one pdf locator each.
func searchData(insufficient bool, chunks ...chunkSpec) json.RawMessage {
	results := make([]map[string]any, 0, len(chunks))
	for _, c := range chunks {
		results = append(results, map[string]any{
			"source": c.source, "chunkId": c.chunkID, "fileId": "2b1e7c3a-0000-4000-8000-000000000002",
			"fileName": "policy.pdf", "fileVersion": testFileVersion, "nodeId": "9b2f0c1e-0000-4000-8000-000000000001",
			"section": []string{"Chính sách", "Hoàn tiền"}, "pageStart": 3, "pageEnd": 3, "score": 0.9,
			"blocks": []map[string]any{{
				"label": fmt.Sprintf("[%d.1]", c.source), "blockId": "b-" + c.chunkID, "text": c.text,
				"locator": map[string]any{"kind": "pdf_bbox", "page": 3},
			}},
		})
	}
	raw, _ := json.Marshal(map[string]any{"results": results, "insufficientEvidence": insufficient})
	return raw
}

// toolMessageText is the text of a tool message as the model reads it. Genkit's OpenAI adapter sends a tool response
// as its JSON encoding, so a string output arrives as a quoted JSON string.
func toolMessageText(t *testing.T, content any) string {
	t.Helper()
	raw, _ := content.(string)
	var text string
	require.NoError(t, json.Unmarshal([]byte(raw), &text), "a tool message carries a JSON string")
	return text
}

// toolOutputs decodes the kb_search outputs the model received in a request, in order.
func toolOutputs(t *testing.T, request genkitxtest.Request) []ragx.KbSearchOutput {
	t.Helper()
	var outputs []ragx.KbSearchOutput
	for _, m := range request.Body["messages"].([]any) {
		message := m.(map[string]any)
		if message["role"] != "tool" {
			continue
		}
		content := toolMessageText(t, message["content"])
		start, end := strings.Index(content, "{"), strings.LastIndex(content, "}")
		if start < 0 || end < start {
			continue
		}
		var out ragx.KbSearchOutput
		if json.Unmarshal([]byte(content[start:end+1]), &out) == nil && out.Results != nil {
			outputs = append(outputs, out)
		}
	}
	return outputs
}

// uuidOf makes a stable id from a seed, for models and agents a test names.
func uuidOf(seed string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(seed)) }

func userRequest(text string) model.ChatRequest {
	agentID := testAgentID
	return model.ChatRequest{
		ConversationID: testConversationID, AgentID: &agentID, Trigger: model.TriggerSubmit, UserID: testUserID, Lang: errors.LangVI,
		Message: model.UserMessage{ID: "u-" + uuid.NewString(), Text: text,
			Parts: []byte(fmt.Sprintf(`[{"type":"text","text":%q}]`, text))},
	}
}

// decisionModel resolves role decision to a System One fixture (R16: an OpenRouter model with capability decision).
func decisionModel(server *genkitxtest.DecisionsServer) *llmmodel.ResolvedModel {
	return &llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: server.URL + "/api/v1",
		APIKey: "sk-decision", KeyVersion: "v1", ModelRef: "typesafe/jev-1.14",
		Capabilities: []llmmodel.Capability{llmmodel.CapabilityDecision}, ProviderTenantID: tenant.PlatformID,
	}
}

// withRouter turns the pre-router on with chat.fast assigned; decisions nil leaves role decision to the chat.fast fallback.
func withRouter(decisions *genkitxtest.DecisionsServer) func(*harness) {
	return func(h *harness) {
		h.deps.Config.RouterEnabled = true
		h.deps.DecisionTimeout = 5 * time.Second
		fast := fixtureModel(h.server, llmmodel.CapabilityChat)
		models := h.deps.Models.(fakeModels)
		models.fast = &fast
		if decisions != nil {
			models.decision = decisionModel(decisions)
		}
		h.deps.Models = models
	}
}

// withFast assigns chat.fast to the fixture; role decision then falls back to it (spec §3.3).
func withFast(h *harness) {
	fast := fixtureModel(h.server, llmmodel.CapabilityChat)
	models := h.deps.Models.(fakeModels)
	models.fast = &fast
	h.deps.Models = models
}

// seedConversation stores an existing conversation with n finished turns ("câu i" / "đáp i") and the largest
// step input of its latest run (B2-5).
func seedConversation(h *harness, title string, turns int, peak int64) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.conv = convmodel.Conversation{Title: title}
	h.store.peak = peak
	for i := 1; i <= turns; i++ {
		for _, m := range []struct{ role, text string }{{"user", fmt.Sprintf("câu %d", i)}, {"assistant", fmt.Sprintf("đáp %d", i)}} {
			parts, _ := json.Marshal([]map[string]string{{"type": "text", "text": m.text}})
			h.store.messages = append(h.store.messages, convmodel.Message{
				ID: uuid.NewString(), Seq: int64(len(h.store.messages) + 1), Role: m.role, Parts: parts,
			})
		}
	}
}

// stepOutcome is the outcome of the first run_steps row of kind, "" when there is none.
func stepOutcome(h *harness, kind string) string {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	for _, step := range h.store.steps {
		if string(step.Kind) == kind {
			return string(step.Outcome)
		}
	}
	return ""
}

// stepDetails is the stored detail of every step of one kind, in step order.
func stepDetails(h *harness, kind string) []json.RawMessage {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	var out []json.RawMessage
	for _, step := range h.store.steps {
		if string(step.Kind) == kind {
			out = append(out, step.Detail)
		}
	}
	return out
}

// forget drops what earlier runs of the same test emitted, so a second run's events can be asserted alone.
func (e *emitSink) forget() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = nil
}

// offeredFixtureSchema is offeredFixture with the input schema a test names.
func offeredFixtureSchema(slug, tool string, policy appmodel.Policy, schema map[string]any) appmodel.OfferedAppTool {
	offered := offeredFixture(slug, tool, policy)
	offered.Tool.InputSchema = schema
	return offered
}

// fakeApps is the run's AppCaller. Like AppClient it bounds a call by the tool's own timeout and nothing else.
type fakeApps struct {
	mu        sync.Mutex
	calls     []appclient.AppCall
	deadlines []bool // whether the context of call n already carried a deadline when it arrived
	result    appclient.AppResult
	replied   bool
	err       error
	block     bool
	blocked   time.Duration
	// onCall, when set, runs inside the call with the context the run handed over; its error is the call's.
	onCall func(ctx context.Context) error
}

func (f *fakeApps) Call(ctx context.Context, call appclient.AppCall) (appclient.AppResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	_, hasDeadline := ctx.Deadline()
	f.deadlines = append(f.deadlines, hasDeadline)
	block, err, result, replied, onCall := f.block, f.err, f.result, f.replied, f.onCall
	f.mu.Unlock()
	if onCall != nil {
		return appclient.AppResult{}, onCall(ctx)
	}
	if block {
		started := time.Now()
		toolCtx, cancel := context.WithTimeout(ctx, time.Duration(call.App.Tool.TimeoutMS)*time.Millisecond)
		defer cancel()
		<-toolCtx.Done()
		f.mu.Lock()
		f.blocked = time.Since(started)
		f.mu.Unlock()
		return appclient.AppResult{}, errors.ErrDependencyTimeout
	}
	if err != nil {
		return appclient.AppResult{}, err
	}
	if !replied {
		return appclient.AppResult{ModelOutput: json.RawMessage(`{}`), UIOutput: json.RawMessage(`{}`), Attempts: 1}, nil
	}
	return result, nil
}

func (f *fakeApps) reply(result appclient.AppResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.result, f.replied = result, true
}

func (f *fakeApps) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeApps) blockUntilCtxDone() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.block = true
}

func (f *fakeApps) blockedFor() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.blocked
}

// fakeAudit is the run's ToolAuditor.
type fakeAudit struct {
	mu     sync.Mutex
	events []audit.Event
	err    error
	dbs    []postgres.DBTX
}

func (f *fakeAudit) Record(_ context.Context, db postgres.DBTX, e audit.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dbs = append(f.dbs, db)
	if f.err != nil {
		return f.err
	}
	f.events = append(f.events, e)
	return nil
}

func (f *fakeAudit) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// countStatus is how many audit rows carry the metadata status.
func (f *fakeAudit) countStatus(status string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, e := range f.events {
		if e.Metadata["status"] == status {
			n++
		}
	}
	return n
}

// only is the one audit row the run wrote; two rows for one call are a bug the assertion catches.
func (f *fakeAudit) only(t *testing.T) audit.Event {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	require.Len(t, f.events, 1)
	return f.events[0]
}

// frozenNow is the clock withFrozenClock gives the run, so an expiry time can be compared exactly.
var frozenNow = time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)

func withFrozenClock(h *harness) { h.deps.Now = func() time.Time { return frozenNow } }

// eventLookup reads what the run emitted, by tool call id.
type eventLookup struct {
	t    *testing.T
	sink *emitSink
}

func (h *harness) eventsFor(t *testing.T) eventLookup { return eventLookup{t: t, sink: h.sink} }

func (e eventLookup) toolInput(callID string) model.ToolInputAvailable {
	e.t.Helper()
	for _, event := range eventsOf[model.ToolInputAvailable](e.sink.all()) {
		if event.CallID == callID {
			return event
		}
	}
	e.t.Fatalf("no tool input for %s", callID)
	return model.ToolInputAvailable{}
}

func (e eventLookup) approvalRequest(callID string) model.ToolApprovalRequest {
	e.t.Helper()
	for _, event := range eventsOf[model.ToolApprovalRequest](e.sink.all()) {
		if event.CallID == callID {
			return event
		}
	}
	e.t.Fatalf("no approval request for %s", callID)
	return model.ToolApprovalRequest{}
}

// typesFor is the kinds of the tool-call events one call produced, in order.
func (e eventLookup) typesFor(callID string) []string {
	var out []string
	for _, event := range e.sink.all() {
		switch ev := event.(type) {
		case model.ToolInputAvailable:
			if ev.CallID == callID {
				out = append(out, "tool-input-available")
			}
		case model.ToolApprovalRequest:
			if ev.CallID == callID {
				out = append(out, "tool-approval-request")
			}
		case model.ToolOutputAvailable:
			if ev.CallID == callID {
				out = append(out, "tool-output-available")
			}
		case model.ToolOutputError:
			if ev.CallID == callID {
				out = append(out, "tool-output-error")
			}
		}
	}
	return out
}

func (e eventLookup) toolOutput(callID string) model.ToolOutputAvailable {
	e.t.Helper()
	for _, event := range eventsOf[model.ToolOutputAvailable](e.sink.all()) {
		if event.CallID == callID {
			return event
		}
	}
	e.t.Fatalf("no tool output for %s", callID)
	return model.ToolOutputAvailable{}
}

func (e eventLookup) toolError(callID string) model.ToolOutputError {
	e.t.Helper()
	for _, event := range eventsOf[model.ToolOutputError](e.sink.all()) {
		if event.CallID == callID {
			return event
		}
	}
	e.t.Fatalf("no tool error for %s", callID)
	return model.ToolOutputError{}
}

// scriptCall scripts one model step that calls a tool, then one that answers with text.
func (h *harness) scriptCall(callID, tool, arguments, answer string) {
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: callID, Name: tool, Arguments: arguments}}},
		genkitxtest.Turn{Text: answer},
	)
}

// toolResponseText is what the model read as the response to one tool call in its nth provider request.
func (h *harness) toolResponseText(t *testing.T, request int, callID string) string {
	t.Helper()
	for _, m := range h.server.Requests()[request].Body["messages"].([]any) {
		message := m.(map[string]any)
		if message["role"] != "tool" || message["tool_call_id"] != callID {
			continue
		}
		raw, _ := message["content"].(string)
		var text string
		if json.Unmarshal([]byte(raw), &text) == nil {
			return text
		}
		return raw
	}
	t.Fatalf("request %d has no tool response for %s", request, callID)
	return ""
}

// message is the Vietnamese catalog message of a code, as the terminal Error event carries it.
func (h *harness) message(code string) string {
	return errors.New(errors.Code(code)).LocalizedMessage(errors.LangVI)
}

// stored is the assistant message FinishRun wrote last.
func (h *harness) stored(t *testing.T) convmodel.Message {
	t.Helper()
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	require.NotEmpty(t, h.store.assistant)
	return h.store.assistant[len(h.store.assistant)-1]
}

// kbReturnsOneSource is a kb_search answer with one source, so the run neither rewrites the query nor flags the answer.
func (h *harness) kbReturnsOneSource() {
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return searchData(false, chunkSpec{"c-1", 1, "Hoàn tiền trong 7 ngày."}), nil
	}
}

// snapshot is every audit row the run wrote, in order.
func (f *fakeAudit) snapshot() []audit.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]audit.Event(nil), f.events...)
}
