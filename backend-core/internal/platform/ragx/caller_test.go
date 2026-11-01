package ragx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	testOrg         = "3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"
	testRequestID   = "req_7d1f2a3b-4c5d-4e6f-8a9b-0c1d2e3f4a5b"
	provisionedJSON = `{"data":{"orgId":"3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21","name":"Acme","externalParsing":true,"settingsVersion":1,"defaultKbId":"8f14e45f-ceea-467a-9af2-7a1b2c3d4e5f","createdAt":"2026-10-10T00:00:00Z"},"meta":{"requestId":"x"}}`
)

type seen struct {
	method   string
	path     string
	rawQuery string
	header   http.Header
	claims   map[string]any
	body     []byte
	length   int64
	chunked  bool
}

type outboundCall struct{ target, outcome string }

type fakeRecorder struct{ calls []outboundCall }

func (f *fakeRecorder) ObserveOutbound(target, outcome string, _ time.Duration) {
	f.calls = append(f.calls, outboundCall{target, outcome})
}

func testConfig(url string) config.RagxConfig {
	return config.RagxConfig{
		URL: url, ConnectTimeout: time.Second, RequestTimeout: 200 * time.Millisecond, ResponseHeaderTimeout: time.Second,
		IdleConnTimeout: time.Minute, MaxErrorBodyBytes: 1 << 10, MaxResponseBytes: 1 << 10, ProvisionAttempts: 1, ToolTimeout: time.Second,
	}
}

func newCaller(t *testing.T, handler http.HandlerFunc) (*Caller, *[]seen, *fakeRecorder, *bytes.Buffer) {
	return newCallerWithToolLog(t, discardToolLog{}, handler)
}

type discardToolLog struct{}

func (discardToolLog) Tool(context.Context, calllog.ToolCall) {}

func newCallerWithToolLog(t *testing.T, toolLog ToolLogger, handler http.HandlerFunc) (*Caller, *[]seen, *fakeRecorder, *bytes.Buffer) {
	t.Helper()
	var requests []seen
	_, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		parts := strings.Split(token, ".")
		var claims map[string]any
		if len(parts) == 3 {
			raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
			_ = json.Unmarshal(raw, &claims)
		}
		requests = append(requests, seen{method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery, header: r.Header.Clone(), claims: claims, body: body, length: r.ContentLength, chunked: len(r.TransferEncoding) > 0})
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	caller, recorder, logs := callerWith(t, testConfig(server.URL), key, toolLog)
	return caller, &requests, recorder, logs
}

func callerAt(t *testing.T, url string, key ed25519.PrivateKey) (*Caller, *fakeRecorder, *bytes.Buffer) {
	t.Helper()
	return callerWith(t, testConfig(url), key, discardToolLog{})
}

func callerWith(t *testing.T, cfg config.RagxConfig, key ed25519.PrivateKey, toolLog ToolLogger) (*Caller, *fakeRecorder, *bytes.Buffer) {
	t.Helper()
	signer := apptoken.NewAppTokenSigner(key, config.AppConfig{SigningKeyID: "dev-1", TokenIssuer: "thomas-core", TokenAudience: "ragx", TokenTTL: time.Minute},
		time.Now, func() string { return "jti-test" })
	recorder := &fakeRecorder{}
	var logs bytes.Buffer
	log, err := logging.NewLogger(&logs, "debug", "test", "test", nil)
	require.NoError(t, err)
	caller, err := NewRagxCaller(cfg, signer, recorder, log, toolLog)
	require.NoError(t, err)
	return caller, recorder, &logs
}

func slowCaller(t *testing.T, cfg config.RagxConfig, delay time.Duration) (*Caller, *fakeRecorder) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(delay):
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	cfg.URL = server.URL
	_, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	caller, recorder, _ := callerWith(t, cfg, key, discardToolLog{})
	return caller, recorder
}

func orgContext() context.Context {
	return requestid.NewContext(tenant.WithID(context.Background(), testOrg), testRequestID)
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Ragx-Trace-Id", "0af7651916cd43dd8448eb211c80319c")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func TestCaller_SignsOidFromTenantAndRidEqualToTheSentRequestID(t *testing.T) {
	caller, requests, recorder, logs := newCaller(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, provisionedJSON)
	})
	org, err := caller.ProvisionOrg(orgContext(), "Acme", true, 1)
	require.NoError(t, err)
	require.Equal(t, "8f14e45f-ceea-467a-9af2-7a1b2c3d4e5f", org.DefaultKbId.String())
	got := (*requests)[0]
	require.Equal(t, http.MethodPut, got.method)
	require.Equal(t, "/v1/orgs/"+testOrg, got.path)
	require.JSONEq(t, `{"name":"Acme","externalParsing":true,"settingsVersion":1}`, string(got.body))
	require.Equal(t, testRequestID, got.header.Get("X-Request-Id"))
	require.Equal(t, testRequestID, got.claims["rid"])
	require.Equal(t, testOrg, got.claims["oid"])
	require.Equal(t, "org:provision", got.claims["scp"])
	require.True(t, strings.HasPrefix(got.header.Get("Authorization"), "Bearer "))
	require.Equal(t, []outboundCall{{"ragx", "success"}}, recorder.calls)
	require.Contains(t, logs.String(), `"msg":"ragx call"`)
	require.Contains(t, logs.String(), `"ragx_trace_id":"0af7651916cd43dd8448eb211c80319c"`)
	require.Contains(t, logs.String(), "\"jti\":\"jti-test\"")
	require.NotContains(t, logs.String(), "Bearer")
}

func TestCaller_UsesOneFreshJobIDWhenTheContextHasNone(t *testing.T) {
	caller, requests, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, provisionedJSON)
	})
	_, err := caller.ProvisionOrg(tenant.WithID(context.Background(), testOrg), "Acme", true, 1)
	require.NoError(t, err)
	header := (*requests)[0].header.Get("X-Request-Id")
	require.True(t, strings.HasPrefix(header, requestid.JobPrefix), header)
	require.Equal(t, header, (*requests)[0].claims["rid"])
}

func TestCaller_RequiresTrustedTenant(t *testing.T) {
	caller, requests, _, _ := newCaller(t, func(http.ResponseWriter, *http.Request) {})
	_, err := caller.ProvisionOrg(context.Background(), "Acme", true, 1)
	require.ErrorIs(t, err, errors.ErrMissingTenant)
	require.Empty(t, *requests)
}

func TestCaller_PassesCatalogClientErrorsThrough(t *testing.T) {
	caller, _, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, `{"error":{"code":"LLM_ROLE_NOT_ASSIGNED","message":"x","details":{"role":"embedding"}}}`)
	})
	_, err := caller.ProvisionOrg(orgContext(), "Acme", true, 1)
	require.ErrorIs(t, err, errors.ErrLLMRoleNotAssigned)
	require.Equal(t, map[string]any{"role": "embedding"}, errors.ToAppError(err).Details)
}

func TestCaller_MapsFailuresAndCredentialRejectionsToRagxUnavailable(t *testing.T) {
	for name, respond := range map[string]http.HandlerFunc{
		"500": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 500, `{"error":{"code":"INTERNAL_ERROR","message":"x"}}`)
		},
		"503": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) },
		"401 app token": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 401, `{"error":{"code":"APP_TOKEN_INVALID","message":"x"}}`)
		},
		"403 scope": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 403, `{"error":{"code":"FORBIDDEN","message":"x"}}`)
		},
		"unknown code": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 404, `{"error":{"code":"NOT_A_CODE","message":"x"}}`)
		},
		"status drift": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 400, `{"error":{"code":"KB_NOT_FOUND","message":"x"}}`)
		},
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.invalid/", http.StatusFound)
		},
		"huge body": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 404, strings.Repeat(" ", 4096)+`{"error":{"code":"KB_NOT_FOUND"}}`)
		},
		"timeout": func(w http.ResponseWriter, _ *http.Request) { time.Sleep(time.Second); w.WriteHeader(200) },
	} {
		t.Run(name, func(t *testing.T) {
			caller, _, _, _ := newCaller(t, respond)
			_, err := caller.ProvisionOrg(orgContext(), "Acme", true, 1)
			require.ErrorIs(t, err, errors.ErrRagxUnavailable)
		})
	}
}

func TestCaller_UnreachableRagxIsUnavailable(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(nil)
	signer := apptoken.NewAppTokenSigner(key, config.AppConfig{SigningKeyID: "k", TokenIssuer: "i", TokenAudience: "a", TokenTTL: time.Minute}, time.Now, uuid.NewString)
	caller, err := NewRagxCaller(testConfig("http://127.0.0.1:1"), signer, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), discardToolLog{})
	require.NoError(t, err)
	_, err = caller.ProvisionOrg(orgContext(), "Acme", true, 1)
	require.ErrorIs(t, err, errors.ErrRagxUnavailable)
}

func TestGetManifest_SignsKBReadAndReturnsTheDataMember(t *testing.T) {
	caller, requests, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, `{"data":{"schemaVersion":1,"id":"ragx"},"meta":{"requestId":"x"}}`)
	})
	data, err := caller.GetManifest(orgContext())
	require.NoError(t, err)
	require.JSONEq(t, `{"schemaVersion":1,"id":"ragx"}`, string(data))
	got := (*requests)[0]
	require.Equal(t, http.MethodGet, got.method)
	require.Equal(t, "/v1/manifest", got.path)
	require.Equal(t, "kb:read", got.claims["scp"])
	require.Equal(t, testOrg, got.claims["oid"])
	require.Equal(t, testRequestID, got.header.Get("X-Request-Id"))
}

func TestGetManifest_MapsAFailureToTheCatalogError(t *testing.T) {
	caller, _, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusServiceUnavailable, `{}`) })
	_, err := caller.GetManifest(orgContext())
	require.Equal(t, errors.CodeRagxUnavailable, errors.CodeOf(err))
}

func TestGetManifest_RejectsOversizedAndMissingData(t *testing.T) {
	for name, body := range map[string]string{
		"oversized data":     `{"data":{"padding":"` + strings.Repeat("x", 2048) + `"}}`,
		"oversized envelope": `{"data":{},"meta":{"padding":"` + strings.Repeat("x", 2048) + `"}}`,
		"missing data":       `{ "meta": {} }`,
		"null data":          `{"data":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			caller, _, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.(http.Flusher).Flush() // no Content-Length: enforce the cap while reading
				_, _ = io.WriteString(w, body)
			})
			_, err := caller.GetManifest(orgContext())
			require.ErrorIs(t, err, errors.ErrRagxUnavailable)
		})
	}
}
