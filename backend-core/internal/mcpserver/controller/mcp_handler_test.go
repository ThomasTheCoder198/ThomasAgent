package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	goodSecret     = "good"
	testRequestID  = "req_00000000-0000-4000-8000-000000000001"
	testOrg        = "org-a"
	testAgentName  = "Policy bot"
	testAgentBlurb = "Answers HR policy questions."
	testMaxRunes   = 8000
)

type fakeVerifier struct{ agentID uuid.UUID }

func (f fakeVerifier) Verify(_ context.Context, secret string, r *http.Request) (*auth.TokenInfo, error) {
	switch secret {
	case goodSecret:
		if r.PathValue(service.PathParamAgentID) != f.agentID.String() {
			return nil, fmt.Errorf("wrong agent: %w", auth.ErrInvalidToken)
		}
		key := model.Key{ID: uuid.MustParse("00000000-0000-4000-8000-0000000000aa"), AgentID: f.agentID, TenantID: testOrg}
		return service.TokenInfoFor(key, time.Now().Add(time.Hour)), nil
	case "limited":
		return nil, errors.ErrRateLimited.WithDetails(map[string]any{ratelimit.DetailRetryAfterSeconds: int64(7)})
	case "outage":
		return nil, fmt.Errorf("redis: connection refused at 10.1.2.3")
	default:
		return nil, fmt.Errorf("unknown key: %w", auth.ErrInvalidToken)
	}
}

type fakeAsk struct {
	mu     sync.Mutex
	caller service.Caller
	in     dto.AskInput
	run    func(progress func(string)) (dto.AskOutput, error)
	reqID  string
}

func (f *fakeAsk) Ask(ctx context.Context, caller service.Caller, in dto.AskInput, progress func(string)) (dto.AskOutput, error) {
	f.mu.Lock()
	f.caller, f.in, f.reqID = caller, in, requestid.FromContext(ctx)
	f.mu.Unlock()
	return f.run(progress)
}

type fakeAgents struct{ agent agentmodel.Agent }

func (f fakeAgents) Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	if got, _ := tenant.ID(ctx); got != testOrg || id != f.agent.ID {
		return agentmodel.Agent{}, errors.ErrAgentNotFound
	}
	return f.agent, nil
}

type fakeMetrics struct {
	mu       sync.Mutex
	outcomes []string
}

func (f *fakeMetrics) ObserveMCPRequest(outcome string, _ time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outcomes = append(f.outcomes, outcome)
}

type harness struct {
	server  *httptest.Server
	ask     *fakeAsk
	metrics *fakeMetrics
	agentID uuid.UUID
	logs    *bytes.Buffer
	logMu   *sync.Mutex
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	agentID := uuid.New()
	h := &harness{agentID: agentID, ask: &fakeAsk{}, metrics: &fakeMetrics{}, logs: &bytes.Buffer{}, logMu: &sync.Mutex{}}
	h.ask.run = func(func(string)) (dto.AskOutput, error) {
		return dto.AskOutput{Answer: "Leave is 20 days [1]", Sources: []dto.AskSource{{N: 1, Title: "hr.pdf", Page: new(int)}}, ConversationID: "c-1", RequestID: testRequestID}, nil
	}
	logger, err := logging.NewLogger(lockedWriter{h.logMu, h.logs}, "debug", "core", "test", nil)
	require.NoError(t, err)
	handler := NewMCPToolHandler(MCPToolHandlerParams{
		Ask: h.ask, Agents: fakeAgents{agent: agentmodel.Agent{ID: agentID, Name: testAgentName, Description: testAgentBlurb}},
		Verifier: fakeVerifier{agentID: agentID}, Metrics: h.metrics, Version: "test", QuestionMaxRunes: testMaxRunes,
		Log: logger,
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp/v1/agents/{agentId}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(requestid.NewContext(r.Context(), testRequestID)))
	}))
	h.server = httptest.NewServer(mux)
	t.Cleanup(h.server.Close)
	return h
}

func (h *harness) url() string { return h.server.URL + "/mcp/v1/agents/" + h.agentID.String() }

// reply is the part of an HTTP response a test reads once its body is closed.
type reply struct {
	status int
	header http.Header
}

type bearer struct{ secret string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.secret)
	return http.DefaultTransport.RoundTrip(r)
}

func (h *harness) connect(t *testing.T, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, opts)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: h.url(), HTTPClient: &http.Client{Transport: bearer{goodSecret}}, DisableStandaloneSSE: true,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestMCPHandler_ToolsListHasOnlyAskAgent(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, nil)
	listed, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, listed.Tools, 1)
	tool := listed.Tools[0]
	require.Equal(t, "ask_agent", tool.Name)
	require.Contains(t, tool.Description, testAgentName)
	require.Contains(t, tool.Description, testAgentBlurb)

	input, err := json.Marshal(tool.InputSchema)
	require.NoError(t, err)
	var schema struct {
		Type                 string                    `json:"type"`
		Required             []string                  `json:"required"`
		AdditionalProperties *bool                     `json:"additionalProperties"`
		Properties           map[string]map[string]any `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(input, &schema))
	require.Equal(t, "object", schema.Type)
	require.Equal(t, []string{"question"}, schema.Required)
	require.NotNil(t, schema.AdditionalProperties)
	require.False(t, *schema.AdditionalProperties, "the input schema is closed")
	require.ElementsMatch(t, []string{"question", "conversationId", "lang"}, keys(schema.Properties))
	require.EqualValues(t, 1, schema.Properties["question"]["minLength"])
	require.EqualValues(t, testMaxRunes, schema.Properties["question"]["maxLength"])

	output, err := json.Marshal(tool.OutputSchema)
	require.NoError(t, err)
	var outSchema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(output, &outSchema))
	require.ElementsMatch(t, []string{"answer", "sources", "conversationId", "flaggedClaims", "requestId"}, keys(outSchema.Properties))
	t.Logf("ask_agent tools/list entry:\n%s", mustIndent(t, tool))
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func mustIndent(t *testing.T, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	require.NoError(t, err)
	return string(b)
}

func TestMCPHandler_ServerIdentityIsTheAgent(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, nil)
	init := session.InitializeResult()
	require.Equal(t, testAgentName, init.ServerInfo.Name)
	require.Equal(t, testAgentBlurb, init.Instructions)
}

func TestMCPHandler_AskReturnsTextAndStructuredContent(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, nil)
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ask_agent", Arguments: map[string]any{"question": "How much leave?", "lang": "en"}})
	require.NoError(t, err)
	require.False(t, res.IsError)
	require.Len(t, res.Content, 1)
	text := res.Content[0].(*mcp.TextContent).Text
	require.Equal(t, "Leave is 20 days [1]\n\n[1] hr.pdf — page 0", text)
	structured, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, `{"answer":"Leave is 20 days [1]","sources":[{"n":1,"title":"hr.pdf","page":0}],"conversationId":"c-1","flaggedClaims":0,"requestId":"`+testRequestID+`"}`, string(structured))
	t.Logf("CallToolResult:\n%s", mustIndent(t, res))

	require.Equal(t, "How much leave?", h.ask.in.Question)
	require.Equal(t, testOrg, h.ask.caller.TenantID)
	require.Equal(t, h.agentID, h.ask.caller.AgentID)
	require.Equal(t, testRequestID, h.ask.reqID)
	require.Equal(t, []string{outcomeOK}, h.metrics.outcomes)
	h.logMu.Lock()
	defer h.logMu.Unlock()
	logged := h.logs.String()
	require.Contains(t, logged, `"mcp_key_id":"00000000-0000-4000-8000-0000000000aa"`)
	require.Contains(t, logged, `"agent_id":"`+h.agentID.String()+`"`)
	require.Contains(t, logged, `"outcome":"ok"`)
	require.Contains(t, logged, `"duration_ms"`)
	require.Contains(t, logged, `"request_id":"`+testRequestID+`"`)
	require.NotContains(t, logged, "How much leave", "the question is never logged")
	require.NotContains(t, logged, "Leave is 20 days", "the answer is never logged")
}

func TestMCPHandler_NoBearerIs401WithWWWAuthenticate(t *testing.T) {
	h := newHarness(t)
	post := func(authorization string) (reply, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.url(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return reply{resp.StatusCode, resp.Header}, string(body)
	}
	missing, missingBody := post("")
	unknown, unknownBody := post("Bearer nope")
	wrongScheme, _ := post("Basic abc")
	for _, resp := range []reply{missing, unknown, wrongScheme} {
		require.Equal(t, http.StatusUnauthorized, resp.status)
		require.Equal(t, "Bearer", resp.header.Get("WWW-Authenticate"))
	}
	require.Equal(t, missingBody, unknownBody, "every refusal is the same body")
	var body struct {
		Error struct{ Code, RequestID string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(unknownBody), &body))
	require.Equal(t, string(errors.CodeMCPKeyInvalid), body.Error.Code)
	require.Equal(t, []string{outcomeUnauthorized, outcomeUnauthorized, outcomeUnauthorized}, h.metrics.outcomes)
}

func TestMCPHandler_AuthRateLimitIs429WithRetryAfterAndOutageIsMasked500(t *testing.T) {
	h := newHarness(t)
	do := func(secret string) (reply, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.url(), strings.NewReader(`{}`))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+secret)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return reply{resp.StatusCode, resp.Header}, string(body)
	}
	limited, limitedBody := do("limited")
	require.Equal(t, http.StatusTooManyRequests, limited.status)
	require.Equal(t, "7", limited.header.Get("Retry-After"))
	require.Empty(t, limited.header.Get("WWW-Authenticate"))
	require.Contains(t, limitedBody, string(errors.CodeRateLimited))

	outage, outageBody := do("outage")
	require.Equal(t, http.StatusInternalServerError, outage.status)
	require.Contains(t, outageBody, string(errors.CodeInternalError))
	require.Contains(t, outageBody, testRequestID)
	require.NotContains(t, outageBody, "redis")
	require.NotContains(t, outageBody, "10.1.2.3")
	require.Equal(t, []string{outcomeRateLimited, outcomeFailed}, h.metrics.outcomes)
}

func TestMCPHandler_DomainErrorIsToolError(t *testing.T) {
	h := newHarness(t)
	h.ask.run = func(func(string)) (dto.AskOutput, error) {
		return dto.AskOutput{}, errors.ErrMCPBudgetExceeded.WithDetails(map[string]any{"scope": "key"}).WithCause(fmt.Errorf("sql: secret cause"))
	}
	session := h.connect(t, nil)
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ask_agent", Arguments: map[string]any{"question": "q"}})
	require.NoError(t, err, "a domain error is a tool result, never a JSON-RPC error")
	require.True(t, res.IsError)
	require.Nil(t, res.StructuredContent)
	require.Len(t, res.Content, 1)
	text := res.Content[0].(*mcp.TextContent).Text
	require.True(t, strings.HasPrefix(text, "MCP_BUDGET_EXCEEDED: "), text)
	require.True(t, strings.HasSuffix(text, " ("+testRequestID+")"), text)
	require.NotContains(t, text, "secret cause")
	require.Equal(t, []string{outcomeRefused}, h.metrics.outcomes)
}

func TestMCPHandler_InternalErrorIsMaskedToolError(t *testing.T) {
	h := newHarness(t)
	h.ask.run = func(func(string)) (dto.AskOutput, error) {
		return dto.AskOutput{}, fmt.Errorf("pgx: password authentication failed")
	}
	session := h.connect(t, nil)
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ask_agent", Arguments: map[string]any{"question": "q"}})
	require.NoError(t, err)
	require.True(t, res.IsError)
	text := res.Content[0].(*mcp.TextContent).Text
	require.True(t, strings.HasPrefix(text, "INTERNAL_ERROR: "), text)
	require.NotContains(t, text, "pgx")
	require.Equal(t, []string{outcomeFailed}, h.metrics.outcomes)
}

func TestMCPHandler_ProgressReachesAClientThatAskedForIt(t *testing.T) {
	h := newHarness(t)
	h.ask.run = func(progress func(string)) (dto.AskOutput, error) {
		progress("Searching the KB…")
		progress("Checking citations…")
		return dto.AskOutput{Answer: "done", Sources: []dto.AskSource{}, ConversationID: "c", RequestID: testRequestID}, nil
	}
	var mu sync.Mutex
	var got []*mcp.ProgressNotificationParams
	session := h.connect(t, &mcp.ClientOptions{ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, req.Params)
	}})
	params := &mcp.CallToolParams{Name: "ask_agent", Arguments: map[string]any{"question": "q"}}
	params.SetProgressToken("tok-1")
	res, err := session.CallTool(t.Context(), params)
	require.NoError(t, err)
	require.False(t, res.IsError)
	require.Eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 2 }, 2*time.Second, 10*time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, "Searching the KB…", got[0].Message)
	require.Equal(t, "tok-1", got[0].ProgressToken)
	require.Greater(t, got[1].Progress, got[0].Progress, "progress must increase")
}

func TestMCPHandler_NoProgressTokenSendsNoProgress(t *testing.T) {
	h := newHarness(t)
	h.ask.run = func(progress func(string)) (dto.AskOutput, error) {
		progress("Searching the KB…")
		return dto.AskOutput{Answer: "done", Sources: []dto.AskSource{}, ConversationID: "c", RequestID: testRequestID}, nil
	}
	var calls int
	var mu sync.Mutex
	session := h.connect(t, &mcp.ClientOptions{ProgressNotificationHandler: func(context.Context, *mcp.ProgressNotificationClientRequest) {
		mu.Lock()
		defer mu.Unlock()
		calls++
	}})
	_, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ask_agent", Arguments: map[string]any{"question": "q"}})
	require.NoError(t, err)
	mu.Lock()
	defer mu.Unlock()
	require.Zero(t, calls)
}
