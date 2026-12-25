package controller

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

type stubChat struct {
	err      error
	got      service.PublicChatInput
	gotCalls int
	stopErr  error
	stopped  uuid.UUID
	events   []chatmodel.Event
	vis      model.CitationVisibility
}

func (s *stubChat) Begin(_ context.Context, _ model.VisitorClaims, in service.PublicChatInput) (chatmodel.StartedRun, model.CitationVisibility, error) {
	s.gotCalls++
	s.got = in
	return chatmodel.StartedRun{ConversationID: stubConversation, RunID: uuid.New(), DeadlineAt: time.Now().Add(time.Minute)}, s.vis, s.err
}

func (s *stubChat) Follow(_ context.Context, _ chatmodel.StartedRun, emit func(chatmodel.Event) error) {
	for _, event := range s.events {
		_ = emit(event)
	}
}

func (s *stubChat) Stop(_ context.Context, id uuid.UUID) (convmodel.RunStatus, error) {
	s.stopped = id
	return convmodel.RunStatusCancelled, s.stopErr
}

var stubConversation = uuid.MustParse("5e4baf6d-0000-4000-8000-0000000000aa")

func chatRouter(svc *stubChat) *gin.Engine {
	router := httpx.NewRouter(nil)
	resolver := httpx.NewClientIPResolver("X-Forwarded-For", []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")})
	c := NewPublicChatController(svc, resolver, config.HTTPConfig{RequestTimeout: time.Minute, EventStreamHeartbeat: time.Second, EventStreamWriteTimeout: time.Second}, 1<<12)
	withClaims := func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(middleware.WithClaims(ctx.Request.Context(), visitorClaims))
	}
	router.POST("/public/v1/widgets/:key/chat", withClaims, c.HandleChat)
	router.POST("/public/v1/widgets/:key/runs/:runId/stop", withClaims, c.HandleStop)
	router.POST("/unauthenticated/:key/chat", c.HandleChat)
	return router
}

const chatBody = `{"conversationId":null,"message":{"id":"m1","role":"user","parts":[{"type":"text","text":"Xin chào"}]}}`

func TestPublicChat_OnlyTheMessageComesFromTheBody(t *testing.T) {
	svc := &stubChat{}
	rec := call(chatRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/chat", chatBody, map[string]string{"X-Forwarded-For": "198.51.100.7", "Accept-Language": "en"})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, stubConversation.String(), rec.Header().Get(HeaderConversationID))
	require.Equal(t, "v1", rec.Header().Get("x-vercel-ai-ui-message-stream"))
	require.Contains(t, rec.Body.String(), "[DONE]")
	require.Nil(t, svc.got.ConversationID)
	require.Equal(t, "Xin chào", svc.got.Message.Text)
	require.Equal(t, "198.51.100.7", svc.got.ClientIP, "the IP comes from the trusted-proxy resolver")
	require.Equal(t, errors.LangEN, svc.got.Lang)
}

func TestPublicChat_ASuppliedConversationIdIsForwarded(t *testing.T) {
	svc := &stubChat{}
	id := uuid.New()
	rec := call(chatRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/chat",
		`{"conversationId":"`+id.String()+`","message":{"id":"m1","role":"user","parts":[{"type":"text","text":"hi"}]}}`, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, id, *svc.got.ConversationID)
}

func TestPublicChat_ABodyThatNamesTheWidgetAgentVisitorTenantOrModelIsRefused(t *testing.T) {
	for _, field := range []string{`"agentId":"` + uuid.NewString() + `"`, `"visitorId":"vis_x"`, `"tenantId":"org-b"`, `"modelId":"` + uuid.NewString() + `"`, `"trigger":"regenerate-message"`} {
		svc := &stubChat{}
		rec := call(chatRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/chat",
			`{`+field+`,"message":{"id":"m1","role":"user","parts":[{"type":"text","text":"hi"}]}}`, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, field)
		require.Zero(t, svc.gotCalls, field)
	}
}

func TestPublicChat_BadMessagesAreRefusedBeforeTheService(t *testing.T) {
	for name, body := range map[string]string{
		"no message":     `{}`,
		"assistant role": `{"message":{"id":"m1","role":"assistant","parts":[{"type":"text","text":"hi"}]}}`,
		"file part":      `{"message":{"id":"m1","role":"user","parts":[{"type":"file","text":"hi"}]}}`,
		"not json":       `{`,
	} {
		svc := &stubChat{}
		rec := call(chatRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/chat", body, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, name)
		require.Zero(t, svc.gotCalls, name)
	}
}

func TestPublicChat_NoVerifiedClaimsIs401(t *testing.T) {
	rec := call(chatRouter(&stubChat{}), http.MethodPost, "/unauthenticated/wk_x/chat", chatBody, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Contains(t, rec.Body.String(), "VISITOR_TOKEN_INVALID")
}

func TestPublicChat_RefusalsBeforeTheRunArePlainJSONWithTheirStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"identity":    {errors.ErrVisitorIdentityRequired, http.StatusConflict, "VISITOR_IDENTITY_REQUIRED"},
		"running":     {errors.ErrVisitorRunInProgress, http.StatusConflict, "VISITOR_RUN_IN_PROGRESS"},
		"not found":   {errors.ErrConversationNotFound, http.StatusNotFound, "CONVERSATION_NOT_FOUND"},
		"token":       {errors.ErrVisitorTokenInvalid, http.StatusUnauthorized, "VISITOR_TOKEN_INVALID"},
		"budget":      {errors.ErrBudgetDailyExceeded, http.StatusPaymentRequired, "BUDGET_DAILY_EXCEEDED"},
		"unavailable": {errors.ErrInternalError, http.StatusInternalServerError, "INTERNAL_ERROR"},
	} {
		rec := call(chatRouter(&stubChat{err: tc.err}), http.MethodPost, "/public/v1/widgets/wk_x/chat", chatBody, nil)
		require.Equal(t, tc.status, rec.Code, name)
		require.Contains(t, rec.Header().Get("Content-Type"), "application/json", name)
		require.Contains(t, rec.Body.String(), tc.code, name)
		require.Empty(t, rec.Header().Get(HeaderConversationID), name+": no stream headers on a refusal")
	}
}

func TestPublicChat_ARateLimitAnswers429WithRetryAfter(t *testing.T) {
	limited := errors.ErrRateLimited.WithDetails(map[string]any{ratelimit.DetailRetryAfterSeconds: int64(42)})
	rec := call(chatRouter(&stubChat{err: limited}), http.MethodPost, "/public/v1/widgets/wk_x/chat", chatBody, nil)
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	require.Equal(t, "42", rec.Header().Get("Retry-After"))
	require.Contains(t, rec.Body.String(), "RATE_LIMITED")
}

func TestPublicStop_IsA204AndAnotherVisitorsRunIsA404(t *testing.T) {
	svc := &stubChat{}
	run := uuid.New()
	rec := call(chatRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/runs/"+run.String()+"/stop", "", nil)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, run, svc.stopped)

	rec = call(chatRouter(&stubChat{stopErr: errors.ErrNotFound}), http.MethodPost, "/public/v1/widgets/wk_x/runs/"+run.String()+"/stop", "", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)

	rec = call(chatRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/runs/not-a-uuid/stop", "", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestPublicChat_TheLiveStreamIsFilteredLikeStoredHistory(t *testing.T) {
	cost := 0.01
	events := []chatmodel.Event{
		chatmodel.Start{MessageID: "m"}, chatmodel.ReasoningStart{ID: "r"}, chatmodel.ReasoningDelta{ID: "r", Delta: "secret thought"},
		chatmodel.ToolInputAvailable{CallID: "c1", Tool: "kb_search", Input: []byte(`{"query":"secret input"}`)},
		chatmodel.ToolOutputAvailable{CallID: "c1", Output: []byte(`{"results":"secret output"}`)},
		chatmodel.SourceDocument{SourceID: "S1", Title: "T", FileName: "f.pdf", Locator: chatmodel.CitationLocator{
			N: 1, Snippet: "đoạn trích", FileID: uuid.MustParse("5e4baf6d-0000-4000-8000-0000000000bb"), BlockIDs: []string{"b1"}}},
		chatmodel.TextStart{ID: "t"}, chatmodel.TextDelta{ID: "t", Delta: "xin chào"}, chatmodel.TextEnd{ID: "t"},
		chatmodel.Usage{RunUsage: chatmodel.RunUsage{InputTokens: 7, CostUSD: &cost}}, chatmodel.Finish{},
	}
	for visibility, wantFile := range map[model.CitationVisibility]bool{model.CitationSnippet: false, model.CitationViewer: true} {
		svc := &stubChat{events: events, vis: visibility}
		body := call(chatRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/chat", chatBody, nil).Body.String()
		for _, leak := range []string{"reasoning", "secret", "data-usage", "costUsd", "kbId"} {
			require.NotContains(t, body, leak, visibility)
		}
		require.Contains(t, body, "đoạn trích")
		require.Contains(t, body, "xin chào")
		require.Contains(t, body, `"type":"finish"`)
		require.Contains(t, body, "[DONE]")
		require.Equal(t, wantFile, strings.Contains(body, "fileId"), visibility)
	}
}

type previewVisitors struct {
	service.VisitorService
	err     error
	gotN    int
	gotConv uuid.UUID
}

func (p *previewVisitors) PublicSourcePreview(_ context.Context, _ model.VisitorClaims, id uuid.UUID, n int) (model.SourcePreview, error) {
	p.gotN, p.gotConv = n, id
	return model.SourcePreview{BlockIDs: []string{"b2"}}, p.err
}

func previewRouter(v *previewVisitors) *gin.Engine {
	router := httpx.NewRouter(nil)
	c := NewVisitorController(v, pagination.Limits{Default: 2, Max: 2}, pagination.Limits{Default: 2, Max: 2}, pagination.Limits{Default: 2, Max: 2})
	router.GET("/c/:conversationId/sources/:n/preview", func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(middleware.WithClaims(ctx.Request.Context(), visitorClaims))
	}, c.HandlePublicSourcePreview)
	return router
}

func TestPublicSourcePreview_PassesTheNumberAndShapesTheResponse(t *testing.T) {
	v := &previewVisitors{}
	rec := call(previewRouter(v), http.MethodGet, "/c/"+stubConversation.String()+"/sources/2/preview", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 2, v.gotN)
	require.Equal(t, stubConversation, v.gotConv)
	require.Contains(t, rec.Body.String(), `"highlightedBlockIds":["b2"]`)
}

func TestPublicSourcePreview_BadNumbersAndNotFoundAre404(t *testing.T) {
	for _, n := range []string{"0", "-1", "x", "1.5"} {
		v := &previewVisitors{}
		rec := call(previewRouter(v), http.MethodGet, "/c/"+stubConversation.String()+"/sources/"+n+"/preview", "", nil)
		require.Equal(t, http.StatusNotFound, rec.Code, n)
		require.Zero(t, v.gotN, n)
	}
	rec := call(previewRouter(&previewVisitors{err: errors.ErrNotFound}), http.MethodGet, "/c/"+stubConversation.String()+"/sources/1/preview", "", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
}
