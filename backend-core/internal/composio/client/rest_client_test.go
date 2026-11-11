package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	testKey     = "ak_test_super_secret_key_value"
	testUser    = "thomas-org-tenant-1"
	mcpPathLeak = "/tool_router/trs_secretsession/mcp"
)

type recordedRequest struct {
	method, path, rawQuery string
	header                 http.Header
	body                   []byte
}

// composioStub serves the two Composio endpoints the client uses and records what it received.
type composioStub struct {
	*httptest.Server
	last    atomic.Pointer[recordedRequest]
	status  int
	reply   string
	headers map[string]string
}

func newStub(t *testing.T, status int, reply string) *composioStub {
	t.Helper()
	stub := &composioStub{status: status, reply: reply}
	stub.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		stub.last.Store(&recordedRequest{method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery, header: r.Header.Clone(), body: body})
		for k, v := range stub.headers {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(stub.status)
		_, _ = io.WriteString(w, stub.reply)
	}))
	t.Cleanup(stub.Close)
	return stub
}

func (s *composioStub) sessionReply() string {
	return `{"session_id":"trs_abc","mcp":{"url":"` + s.URL + mcpPathLeak + `"},"config":{},"warnings":[]}`
}

func newClient(t *testing.T, stub *composioStub, extraOrigins ...string) (*composioclient.RESTClient, *bytes.Buffer) {
	t.Helper()
	logs := &bytes.Buffer{}
	cfg := config.ComposioConfig{BaseURL: stub.URL, MCPOrigins: extraOrigins, Timeout: 2 * time.Second}
	return composioclient.NewComposioRESTClient(http.DefaultClient, cfg, slog.New(slog.NewJSONHandler(logs, nil))), logs
}

func TestCreateSession_SendsTheExactS3Request(t *testing.T) {
	stub := newStub(t, http.StatusCreated, "")
	stub.reply = stub.sessionReply()
	client, _ := newClient(t, stub)

	session, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
	require.NoError(t, err)
	require.Equal(t, "trs_abc", session.SessionID)
	require.Equal(t, stub.URL+mcpPathLeak, session.MCPURL)

	got := stub.last.Load()
	require.Equal(t, http.MethodPost, got.method)
	require.Equal(t, "/api/v3.1/tool_router/session", got.path)
	require.Equal(t, testKey, got.header.Get("x-api-key"))
	require.Empty(t, got.header.Get("Authorization"), "S3: the key goes in x-api-key, without Bearer")
	require.Empty(t, got.header.Get("X-Request-Id"), "Composio is a third party (R17)")
	require.Equal(t, "application/json", got.header.Get("Content-Type"))
	require.JSONEq(t, `{"user_id":"thomas-org-tenant-1","toolkits":{"enable":["github"]},"instant":false}`, string(got.body))
}

func TestCreateSession_RefusesAForeignMCPHost(t *testing.T) {
	stub := newStub(t, http.StatusCreated, `{"session_id":"s","mcp":{"url":"https://evil.example.com/mcp"}}`)
	client, logs := newClient(t, stub)

	_, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
	require.ErrorIs(t, err, errors.ErrComposioRejected)
	require.NotContains(t, logs.String(), "evil.example.com")
}

func TestCreateSession_AcceptsAnAllowlistedMCPOrigin(t *testing.T) {
	stub := newStub(t, http.StatusCreated, `{"session_id":"s","mcp":{"url":"https://app.composio.dev/mcp"}}`)
	client, _ := newClient(t, stub, "https://app.composio.dev")

	session, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
	require.NoError(t, err)
	require.Equal(t, "https://app.composio.dev/mcp", session.MCPURL)
}

func TestCreateSession_RefusesMalformedMCPURLs(t *testing.T) {
	for name, mcp := range map[string]string{
		"missing":        "",
		"relative":       "/mcp",
		"userinfo":       "https://user:pw@BASE/mcp",
		"fragment":       "https://BASE/mcp#x",
		"other scheme":   "ftp://BASE/mcp",
		"scheme change":  "https://BASE/mcp",
		"different port": "http://127.0.0.1:1/mcp",
	} {
		stub := newStub(t, http.StatusCreated, "")
		stub.reply = `{"session_id":"s","mcp":{"url":"` + strings.ReplaceAll(mcp, "BASE", strings.TrimPrefix(stub.URL, "http://")) + `"}}`
		client, _ := newClient(t, stub)
		_, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
		require.ErrorIs(t, err, errors.ErrComposioRejected, name)
	}
}

func TestCreateSession_AReplyWithoutSessionIDIsRejected(t *testing.T) {
	stub := newStub(t, http.StatusCreated, `{"mcp":{"url":"x"}}`)
	client, _ := newClient(t, stub)
	_, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
	require.ErrorIs(t, err, errors.ErrComposioRejected)
}

func TestCreateSession_MapsErrorStatuses(t *testing.T) {
	for status, want := range map[int]errors.NamedError{
		http.StatusUnauthorized:        errors.ErrComposioRejected,
		http.StatusForbidden:           errors.ErrComposioRejected,
		http.StatusBadRequest:          errors.ErrComposioRejected,
		http.StatusTooManyRequests:     errors.ErrComposioUnavailable,
		http.StatusInternalServerError: errors.ErrComposioUnavailable,
		http.StatusBadGateway:          errors.ErrComposioUnavailable,
		http.StatusServiceUnavailable:  errors.ErrComposioUnavailable,
	} {
		stub := newStub(t, status, `{"error":{"message":"`+testKey+` echoed"}}`)
		client, logs := newClient(t, stub)
		_, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
		require.ErrorIs(t, err, want, status)
		require.NotContains(t, err.Error(), testKey)
		require.NotContains(t, logs.String(), testKey)
	}
}

func TestCreateSession_NeverFollowsARedirect(t *testing.T) {
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed.Store(true) }))
	t.Cleanup(target.Close)
	stub := newStub(t, http.StatusTemporaryRedirect, "")
	stub.headers = map[string]string{"Location": target.URL + "/steal"}
	client, _ := newClient(t, stub)

	_, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
	require.ErrorIs(t, err, errors.ErrComposioRejected)
	require.False(t, followed.Load(), "the key must not be sent to a redirect target")
}

func TestCreateSession_NetworkFailureIsUnavailable(t *testing.T) {
	stub := newStub(t, http.StatusCreated, "")
	client, _ := newClient(t, stub)
	stub.Close()
	_, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
}

func TestCreateSession_TimeoutIsUnavailable(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) }) // runs before slow.Close, so the stuck handler cannot hold it
	cfg := config.ComposioConfig{BaseURL: slow.URL, Timeout: 50 * time.Millisecond}
	client := composioclient.NewComposioRESTClient(http.DefaultClient, cfg, nil)
	_, err := client.CreateSession(context.Background(), testKey, testUser, []string{"github"})
	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
}

func TestCreateSession_LogsTheCallWithoutSecrets(t *testing.T) {
	stub := newStub(t, http.StatusCreated, "")
	stub.reply = stub.sessionReply()
	client, logs := newClient(t, stub)
	_, err := client.CreateSession(t.Context(), testKey, testUser, []string{"github"})
	require.NoError(t, err)

	var line map[string]any
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &line))
	require.Equal(t, "composio call", line["msg"])
	require.Equal(t, "create_session", line["op"])
	require.Equal(t, "ok", line["status"])
	require.Contains(t, line, "duration_ms")
	for _, secret := range []string{testKey, "trs_secretsession", "trs_abc", mcpPathLeak, testUser} {
		require.NotContains(t, logs.String(), secret)
	}
}

var testAccountParams = pagination.Params{Limit: 25}

func TestListConnectedAccounts(t *testing.T) {
	stub := newStub(t, http.StatusOK, `{"items":[
		{"id":"ca_1","status":"ACTIVE","toolkit":{"slug":"github"},"created_at":"2026-11-02T10:00:00.000Z","auth_config":{"id":"ac_1"}},
		{"id":"ca_2","status":"INITIATED","toolkit":{"slug":"gmail"},"created_at":"2026-11-02T11:00:00Z"}],"total_pages":1}`)
	client, logs := newClient(t, stub)

	page, err := client.ListConnectedAccounts(t.Context(), testKey, testUser, testAccountParams)
	require.NoError(t, err)
	accounts := page.Items
	require.Len(t, accounts, 2)
	require.Empty(t, page.NextCursor)
	require.Equal(t, "github", accounts[0].Toolkit)
	require.Equal(t, "ACTIVE", accounts[0].Status)
	require.Equal(t, time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC), accounts[0].CreatedAt.UTC())
	require.Equal(t, "gmail", accounts[1].Toolkit)

	got := stub.last.Load()
	require.Equal(t, http.MethodGet, got.method)
	require.Equal(t, "/api/v3/connected_accounts", got.path)
	require.Equal(t, "limit=25&user_ids="+testUser, got.rawQuery)
	require.Equal(t, testKey, got.header.Get("x-api-key"))
	require.Contains(t, logs.String(), "list_connected_accounts")
	require.NotContains(t, logs.String(), testKey)
}

func TestListConnectedAccounts_MapsErrors(t *testing.T) {
	stub := newStub(t, http.StatusUnauthorized, `{}`)
	client, _ := newClient(t, stub)
	_, err := client.ListConnectedAccounts(t.Context(), testKey, testUser, testAccountParams)
	require.ErrorIs(t, err, errors.ErrComposioRejected)

	stub = newStub(t, http.StatusBadGateway, `{}`)
	client, _ = newClient(t, stub)
	_, err = client.ListConnectedAccounts(t.Context(), testKey, testUser, testAccountParams)
	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
}

func TestListConnectedAccounts_InvalidBodyIsUnavailable(t *testing.T) {
	stub := newStub(t, http.StatusOK, `not json`)
	client, _ := newClient(t, stub)
	_, err := client.ListConnectedAccounts(t.Context(), testKey, testUser, testAccountParams)
	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
}

func TestListConnectedAccounts_PassesComposiosCursorThroughOnePageAtATime(t *testing.T) {
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Query().Get("cursor") == "" {
			_, _ = w.Write([]byte(`{"items":[{"status":"ACTIVE","toolkit":{"slug":"github"},"created_at":"2026-11-02T10:00:00Z"}],"next_cursor":"c2"}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"status":"ACTIVE","toolkit":{"slug":"gmail"},"created_at":"2026-11-02T11:00:00Z"}],"next_cursor":null}`))
	}))
	t.Cleanup(server.Close)
	client, _ := newClient(t, &composioStub{Server: server})

	first, err := client.ListConnectedAccounts(t.Context(), testKey, testUser, pagination.Params{Limit: 1})
	require.NoError(t, err)
	require.Len(t, first.Items, 1)
	require.Equal(t, "c2", first.NextCursor)

	second, err := client.ListConnectedAccounts(t.Context(), testKey, testUser, pagination.Params{Cursor: first.NextCursor, Limit: 1})
	require.NoError(t, err)
	require.Len(t, second.Items, 1)
	require.Empty(t, second.NextCursor)
	require.Equal(t, []string{"limit=1&user_ids=" + testUser, "cursor=c2&limit=1&user_ids=" + testUser}, queries, "one upstream call per page")
}

func TestListConnectedAccounts_FlagsASignInThatNeverCompleted(t *testing.T) {
	// Composio turns an abandoned link into EXPIRED with this reason and a state that holds only the link fields.
	stub := newStub(t, http.StatusOK, `{"items":[
		{"id":"ca_dead","status":"EXPIRED","toolkit":{"slug":"googlemeet"},"created_at":"2026-11-11T15:34:29Z",
		 "status_reason":"Authorization was started but not completed within 10 minutes",
		 "state":{"authScheme":"OAUTH2","val":{"status":"EXPIRED","redirectUrl":"https://x","callback_url":"https://y","finalRedirectUri":"https://z"}}},
		{"id":"ca_lapsed","status":"EXPIRED","toolkit":{"slug":"github"},"created_at":"2026-11-01T10:00:00Z",
		 "status_reason":"Authorization was started but not completed within 10 minutes",
		 "state":{"authScheme":"OAUTH2","val":{"status":"EXPIRED","access_token":"secret-token","redirectUrl":"https://x"}}},
		{"id":"ca_plain","status":"EXPIRED","toolkit":{"slug":"slack"},"created_at":"2026-11-01T10:00:00Z",
		 "state":{"authScheme":"OAUTH2","val":{"status":"EXPIRED","redirectUrl":"https://x"}}}],"total_pages":1}`)
	client, logs := newClient(t, stub)
	page, err := client.ListConnectedAccounts(t.Context(), testKey, testUser, testAccountParams)
	require.NoError(t, err)
	require.True(t, page.Items[0].NeverAuthorized, "reason says not completed and no credential fields")
	require.False(t, page.Items[1].NeverAuthorized, "a credential field means it was once authorized")
	require.False(t, page.Items[2].NeverAuthorized, "both signals are needed before anything may be deleted")
	require.NotContains(t, logs.String(), "secret-token")
}
