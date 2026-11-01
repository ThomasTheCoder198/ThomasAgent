package client_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

func newCall(t *testing.T, baseURL string, def appmodel.ToolDef) appclient.AppCall {
	t.Helper()
	return appclient.AppCall{
		App: appmodel.OfferedAppTool{AppID: uuid.MustParse("6f1c2a9e-3b7d-4c1a-9e2f-5d8b7a6c4e3f"), AppSlug: "sample",
			AppVersion: "1.0.0", BaseURL: baseURL, Tool: def},
		Input: json.RawMessage(`{"note":"hi"}`), OrgID: "org-a",
		AgentID: uuid.MustParse("0b8e4d2c-1a3f-4e5d-8c7b-9a6f5e4d3c2b"), Channel: chatmodel.ChannelApp,
		IdempotencyKey: appclient.IdempotencyKey(uuid.MustParse("11111111-1111-1111-1111-111111111111"), "call_1"),
	}
}

func echoDef() appmodel.ToolDef {
	return appmodel.ToolDef{Name: "echo_time", Route: "/tools/echo_time", TimeoutMS: 2000, ReadOnly: true, Idempotent: true}
}

func TestAppClient_SendsSignedRequestAndSplitsResult(t *testing.T) {
	var got *http.Request
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, body = r, mustRead(r)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"time":"2026-10-31T00:00:00Z","ui":{"type":"cards"},"_thomas":{"modelOutput":"It is midnight UTC."}}`))
	}))
	defer srv.Close()
	h := newHarness(t, srv) // allowlists the httptest host:port, real signer with the vector key, fake tool logger
	res, err := h.client.Call(h.ctx(), newCall(t, srv.URL, echoDef()))
	require.NoError(t, err)

	require.Equal(t, http.MethodPost, got.Method)
	require.Equal(t, "/tools/echo_time", got.URL.Path)
	require.JSONEq(t, `{"note":"hi"}`, string(body))
	require.Equal(t, "application/json", got.Header.Get("Content-Type"))
	require.Equal(t, h.requestID, got.Header.Get("X-Request-Id"))
	require.Len(t, got.Header.Get("Idempotency-Key"), 64)
	require.Empty(t, got.Header.Get("Cookie"))
	claims := h.verify(t, strings.TrimPrefix(got.Header.Get("Authorization"), "Bearer "))
	require.Equal(t, "6f1c2a9e-3b7d-4c1a-9e2f-5d8b7a6c4e3f", claims["aud"])
	require.Equal(t, "tool:echo_time", claims["scp"])
	require.Equal(t, "app", claims["ch"])
	require.Equal(t, "0b8e4d2c-1a3f-4e5d-8c7b-9a6f5e4d3c2b", claims["aid"])
	require.Equal(t, "org-a", claims["oid"])
	require.NotContains(t, claims, "kb")
	require.NotContains(t, claims, "vid")

	require.JSONEq(t, `"It is midnight UTC."`, string(res.ModelOutput))
	require.JSONEq(t, `{"time":"2026-10-31T00:00:00Z","ui":{"type":"cards"}}`, string(res.UIOutput))
	require.Equal(t, 1, res.Attempts)
	require.Equal(t, []calllog.ToolCall{{App: "sample", Tool: "echo_time", Duration: h.elapsed}}, h.toolLog.calls)
}

func TestAppClient_ModelOutputDefaultsToBodyWithoutThomas(t *testing.T) {
	srv := jsonServer(t, http.StatusOK, `{"a":1,"_thomas":{"other":true}}`)
	h := newHarness(t, srv)
	res, err := h.client.Call(h.ctx(), newCall(t, srv.URL, echoDef()))
	require.NoError(t, err)
	require.JSONEq(t, `{"a":1}`, string(res.ModelOutput))
}

func TestAppClient_ResponseViolations(t *testing.T) {
	cases := map[string]struct {
		status      int
		contentType string
		body        string
		reason      string
	}{
		"html":      {200, "text/html", "<html></html>", "content_type"},
		"not json":  {200, "application/json", "{nope", "not_json"},
		"array":     {200, "application/json", "[1,2]", "not_object"},
		"too large": {200, "application/json", `{"x":"` + strings.Repeat("a", 2048) + `"}`, "too_large"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			srv := rawServer(t, c.status, c.contentType, c.body)
			h := newHarness(t, srv, withMaxResponseBytes(1024))
			_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, echoDef()))
			require.ErrorIs(t, err, errors.ErrAppResponseInvalid)
			require.Equal(t, c.reason, errors.ToAppError(err).Details["reason"])
			require.Equal(t, 1, h.hits(), "invalid responses are never retried")
		})
	}
}

func TestAppClient_App4xxIsToolFailedWithSanitisedMessage(t *testing.T) {
	srv := jsonServer(t, http.StatusUnprocessableEntity, `{"error":{"code":"CITY_UNKNOWN","message":"No city\u0007 named Atlantis`+strings.Repeat("!", 600)+`"}}`)
	h := newHarness(t, srv)
	_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, echoDef()))
	require.ErrorIs(t, err, errors.ErrAppToolFailed)
	details := errors.ToAppError(err).Details
	require.Equal(t, "CITY_UNKNOWN", details["appCode"])
	require.NotContains(t, details["appMessage"], "\u0007")
	require.LessOrEqual(t, utf8.RuneCountInString(details["appMessage"].(string)), 500)
	require.Equal(t, 1, h.hits())
}

func TestAppClient_BodyOverCapIsInvalid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.(http.Flusher).Flush() // No Content-Length: exercise the bounded reader, not the length precheck.
		_, _ = w.Write([]byte(`{"x":"` + strings.Repeat("a", 2048) + `"}`))
	}))
	defer srv.Close()
	h := newHarness(t, srv, withMaxResponseBytes(1024))
	_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, echoDef()))
	require.ErrorIs(t, err, errors.ErrAppResponseInvalid)
	require.Equal(t, "too_large", errors.ToAppError(err).Details["reason"])
	require.Equal(t, 1, h.hits())
	require.Empty(t, h.slept)
}

func TestAppClient_RetryRules(t *testing.T) {
	cases := []struct {
		name       string
		statuses   []int
		idempotent bool
		wantHits   int
		wantErr    error
	}{
		{"503 then ok, any tool", []int{503, 200}, false, 2, nil},
		{"429 then ok, any tool", []int{429, 200}, false, 2, nil},
		{"500 non-idempotent: once", []int{500, 200}, false, 1, errors.ErrAppUnavailable},
		{"500 idempotent: retried", []int{500, 200}, true, 2, nil},
		{"502 idempotent exhausts", []int{502, 502, 502}, true, 3, errors.ErrAppUnavailable},
		{"404 never retried", []int{404, 200}, true, 1, errors.ErrAppToolFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := sequenceServer(t, c.statuses) // each status answers once; 200 → {"ok":true}; 4xx → error body
			h := newHarness(t, srv)              // MaxAttempts 3, base 200ms, max 2s; sleep is recorded, not slept
			def := echoDef()
			def.ReadOnly, def.Idempotent = false, c.idempotent
			_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, def))
			if c.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, c.wantErr)
			}
			require.Equal(t, c.wantHits, h.hits())
			require.Len(t, h.slept, c.wantHits-1, "one backoff between attempts")
			keys := h.idempotencyKeys()
			for _, k := range keys {
				require.Equal(t, keys[0], k, "the same Idempotency-Key on every attempt")
			}
		})
	}
}

func TestAppClient_BodyWrittenThenConnectionDroppedIsNotRetriedForNonIdempotent(t *testing.T) {
	for _, idempotent := range []bool{false, true} {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = io.ReadAll(r.Body) // the App received the whole request and may have acted on it
			conn, _, err := w.(http.Hijacker).Hijack()
			require.NoError(t, err)
			_ = conn.Close() // no response at all
		}))
		h := newHarness(t, srv)
		def := echoDef()
		def.ReadOnly, def.Idempotent = false, idempotent
		_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, def))
		require.ErrorIs(t, err, errors.ErrAppUnavailable)
		if idempotent {
			require.Equal(t, int32(3), hits.Load(), "idempotent: retried up to MaxAttempts")
		} else {
			require.Equal(t, int32(1), hits.Load(), "written once: never resent, neither by AppClient nor by net/http")
		}
		srv.Close()
	}
}

func TestAppClient_ConnectionRefusedIsRetriedForAnyTool(t *testing.T) {
	h := newHarness(t, nil, withRefusingDialerThenServer(t, 1)) // first dial refused, second reaches a 200 server
	def := echoDef()
	def.ReadOnly, def.Idempotent = false, false
	_, err := h.client.Call(h.ctx(), newCall(t, h.serverURL, def))
	require.NoError(t, err)
	require.Equal(t, 1, h.hits())
}

func TestAppClient_RetryAfterIsHonoured(t *testing.T) {
	srv := sequenceServerWithHeaders(t, []response{{503, map[string]string{"Retry-After": "1"}}, {200, nil}})
	h := newHarness(t, srv)
	_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, echoDef()))
	require.NoError(t, err)
	require.GreaterOrEqual(t, h.slept[0], time.Second)
}

func TestAppClient_RetryAfterBeyondDeadlineFailsFast(t *testing.T) {
	srv := sequenceServerWithHeaders(t, []response{{503, map[string]string{"Retry-After": "120"}}, {200, nil}})
	h := newHarness(t, srv)
	def := echoDef()
	def.TimeoutMS = 5000
	_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, def))
	require.ErrorIs(t, err, errors.ErrAppUnavailable)
	require.Empty(t, h.slept)
	require.Equal(t, 1, h.hits())
}

func TestAppClient_LargeRetryAfterBeyondDeadlineFailsFast(t *testing.T) {
	for _, value := range []string{"2147483648", "9223372037", "18446744073709551616"} {
		t.Run(value, func(t *testing.T) {
			srv := sequenceServerWithHeaders(t, []response{{503, map[string]string{"Retry-After": value}}, {200, nil}})
			h := newHarness(t, srv)
			_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, echoDef()))
			require.ErrorIs(t, err, errors.ErrAppUnavailable)
			require.Equal(t, "retry_after_exceeds_deadline", errors.ToAppError(err).Details["reason"])
			require.Empty(t, h.slept)
			require.Equal(t, 1, h.hits())
		})
	}
}

func TestAppClient_TimeoutWhileReading4xxIsDependencyTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	h := newHarness(t, srv, withRealClock())
	def := echoDef()
	def.TimeoutMS = 100
	_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, def))
	require.ErrorIs(t, err, errors.ErrDependencyTimeout)
	require.Equal(t, 1, h.hits(), "a 4xx body timeout must not resend the request")
	require.Empty(t, h.slept)
}

func TestAppClient_TimeoutIsDependencyTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	h := newHarness(t, srv, withRealClock())
	def := echoDef()
	def.TimeoutMS, def.Idempotent = 200, false
	started := time.Now()
	_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, def))
	require.ErrorIs(t, err, errors.ErrDependencyTimeout)
	require.Less(t, time.Since(started), 2*time.Second)
	require.Equal(t, 1, h.hits())
}

func TestAppClient_TimeoutCappedByConfig(t *testing.T) {
	h := newHarness(t, nil, withMaxTimeout(100*time.Millisecond))
	require.Equal(t, 100*time.Millisecond, h.client.EffectiveTimeoutForTest(appmodel.ToolDef{TimeoutMS: 30000}))
}

func TestAppClient_RedirectIsRejected(t *testing.T) {
	srv := httptest.NewServer(http.RedirectHandler("http://127.0.0.1:1/", http.StatusTemporaryRedirect))
	defer srv.Close()
	h := newHarness(t, srv)
	_, err := h.client.Call(h.ctx(), newCall(t, srv.URL, echoDef()))
	require.ErrorIs(t, err, errors.ErrAppDestinationRejected)
}

func TestAppClient_RebindingAnswerIsRejected(t *testing.T) {
	h := newHarnessWithResolver(t, map[string][]netip.Addr{"apps.example": {netip.MustParseAddr("10.1.2.3")}})
	_, err := h.client.Call(h.ctx(), newCall(t, "https://apps.example", echoDef()))
	require.ErrorIs(t, err, errors.ErrAppDestinationRejected)
	require.Zero(t, h.dials())
}

func TestAppClient_MissingTenantOrRequestID(t *testing.T) {
	srv := jsonServer(t, http.StatusOK, `{}`)
	h := newHarness(t, srv)
	_, err := h.client.Call(context.Background(), newCall(t, srv.URL, echoDef()))
	require.ErrorIs(t, err, errors.ErrMissingTenant)
	require.Zero(t, h.hits())
}

func TestIdempotencyKey_StableAndValidHeader(t *testing.T) {
	run := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	a := appclient.IdempotencyKey(run, "call_1")
	require.Equal(t, a, appclient.IdempotencyKey(run, "call_1"))
	require.NotEqual(t, a, appclient.IdempotencyKey(run, "call_2"))
	require.True(t, httpx.ValidIdempotencyKey(a))
}

func TestAppClient_LogsNeverContainTokenURLOrBody(t *testing.T) {
	srv := jsonServer(t, http.StatusOK, `{"secret":"s3cr3t"}`)
	h := newHarness(t, srv)
	_, _ = h.client.Call(h.ctx(), newCall(t, srv.URL+"/base", echoDef()))
	logs := h.logBuffer.String()
	require.Contains(t, logs, `"msg":"app call"`)
	require.Contains(t, logs, `"jti":`)
	for _, leaked := range []string{"Bearer", "eyJ", "s3cr3t", "/tools/echo_time", `"note"`} {
		require.NotContains(t, logs, leaked)
	}
}
