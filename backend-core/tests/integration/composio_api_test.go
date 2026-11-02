package integration

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composiocontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/controller"
	composiorepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/repository"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const (
	composioPath       = "/composio"
	composioKeyPath    = "/composio/key"
	composioAccounts   = "/composio/accounts"
	composioMaxToolkit = 3
	composioTestKey    = "ak_integration_test_key_0001"
	composioNewKey     = "ak_integration_test_key_0002"
)

// composioStub is a Composio the core talks to over a real socket: it records every request and answers the two
// endpoints the client uses. It lives only in tests; the E2E task runs against the real Composio.
type composioStub struct {
	*httptest.Server
	mu       sync.Mutex
	requests []composioRequest
	sessions int
	status   int
}

type composioRequest struct {
	method, path, query, apiKey string
	body                        string
}

func newComposioStub(t *testing.T) *composioStub {
	t.Helper()
	stub := &composioStub{status: http.StatusCreated}
	stub.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		stub.mu.Lock()
		defer stub.mu.Unlock()
		stub.requests = append(stub.requests, composioRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, apiKey: r.Header.Get("x-api-key"), body: string(raw)})
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/tool_router/session") {
			if stub.status != http.StatusCreated {
				w.WriteHeader(stub.status)
				_, _ = io.WriteString(w, `{}`)
				return
			}
			stub.sessions++
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"session_id":"trs_`+uuid.NewString()[:8]+`","mcp":{"url":"`+stub.URL+`/tool_router/mcp"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"items":[{"status":"ACTIVE","toolkit":{"slug":"github"},"created_at":"2026-11-02T10:00:00Z"}]}`)
	}))
	t.Cleanup(stub.Close)
	return stub
}

func (s *composioStub) recorded() []composioRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]composioRequest(nil), s.requests...)
}

type composioFixture struct {
	*customAppFixture
	stub  *composioStub
	logs  *bytes.Buffer
	svc   composioservice.ComposioService
	store *vault.Store
}

type composioSettingsView struct {
	Configured    bool     `json:"configured"`
	HasKey        bool     `json:"hasKey"`
	Toolkits      []string `json:"toolkits"`
	Status        string   `json:"status"`
	LastErrorCode string   `json:"lastErrorCode"`
	SourceID      *string  `json:"sourceId"`
}

func newComposioFixture(t *testing.T) *composioFixture {
	t.Helper()
	auth, _ := newAuthFixture(t)
	orgs := map[string]string{"org-a": uuid.NewString(), "org-b": uuid.NewString()}
	for _, id := range orgs {
		seedReadyOrg(t, auth.pool, id)
	}
	organizations, _, _ := proxyServices(t, newFakeRagx(t), auth.pool, &bytes.Buffer{})
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, err := vault.NewCipher("v1", base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	store := vault.NewStore(cipher)
	stub := newComposioStub(t)

	// The real guard with the stub's host:port allowlisted, so the REST call crosses the policy a deployed core applies.
	cfg := config.ComposioConfig{BaseURL: stub.URL, Timeout: 5 * time.Second, MaxToolkits: composioMaxToolkit}
	allowlist := []string{strings.TrimPrefix(stub.URL, "http://")}
	guarded, err := outbound.NewGuardedClient(composioclient.GuardConfig(cfg, allowlist))
	require.NoError(t, err)
	logs := &bytes.Buffer{}
	rest := composioclient.NewComposioRESTClient(guarded, cfg, slog.New(slog.NewJSONHandler(logs, nil)))
	svc := composioservice.NewComposioService(composiorepository.NewComposioRepo(), customapprepository.NewToolRepo(), store, rest,
		postgres.NewTransactor(auth.pool), audit.NewWriter(), composioMaxToolkit, nil)

	router := httpx.NewRouter(nil)
	api := router.Group("", httpx.LimitRequestDuration(customAppRouteBudget))
	session := api.Group("", authmiddleware.RequireSession(auth, false))
	scoped := session.Group("", orgmiddleware.RequireOrg(organizations))
	controller := composiocontroller.NewComposioController(svc, mcpBodyLimit)
	scoped.GET("/api/v1/orgs/:orgId/composio", controller.HandleGetSettings)
	scoped.PUT("/api/v1/orgs/:orgId/composio", controller.HandlePutToolkits)
	scoped.DELETE("/api/v1/orgs/:orgId/composio", controller.HandleDelete)
	scoped.PUT("/api/v1/orgs/:orgId/composio/key", controller.HandlePutKey)
	scoped.GET("/api/v1/orgs/:orgId/composio/accounts", controller.HandleListAccounts)

	user, issued, err := auth.Login(platformContext(t.Context()), ownerEmail, ownerPassword)
	require.NoError(t, err)
	base := &customAppFixture{router: router, pool: auth.pool, ownerID: user.ID, headers: sessionHeaders(issued.Token, issued.CSRFToken), orgs: orgs}
	return &composioFixture{customAppFixture: base, stub: stub, logs: logs, svc: svc, store: store}
}

func (f *composioFixture) settings(t *testing.T, org string) composioSettingsView {
	t.Helper()
	res := f.get(t, org, composioPath)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	return decodeData[composioSettingsView](t, res)
}

func (f *composioFixture) setKey(t *testing.T, org, value string) {
	t.Helper()
	res := f.put(t, org, composioKeyPath, map[string]any{"value": value})
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	require.Empty(t, res.Body.String(), "the key is write-only: no body echoes it")
}

func (f *composioFixture) setToolkits(t *testing.T, org string, toolkits []string) composioSettingsView {
	t.Helper()
	res := f.put(t, org, composioPath, map[string]any{"toolkits": toolkits})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	return decodeData[composioSettingsView](t, res)
}

func (f *composioFixture) actions(t *testing.T, org string) []string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT action FROM audit_events WHERE tenant_id = $1 AND action LIKE 'composio.%' ORDER BY created_at`, f.orgs[org])
	require.NoError(t, err)
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action string
		require.NoError(t, rows.Scan(&action))
		actions = append(actions, action)
	}
	return actions
}

func TestComposioAPI_Lifecycle(t *testing.T) {
	f := newComposioFixture(t)
	org := f.orgs["org-a"]

	empty := f.settings(t, "org-a")
	require.False(t, empty.Configured)
	require.False(t, empty.HasKey)
	require.Empty(t, empty.Toolkits)
	require.NotNil(t, empty.Toolkits, "toolkits is a list even when empty")
	require.Nil(t, empty.SourceID)

	f.setKey(t, "org-a", composioTestKey)
	keyed := f.settings(t, "org-a")
	require.True(t, keyed.HasKey)
	require.False(t, keyed.Configured, "a key without toolkits cannot open a session")
	require.NotNil(t, keyed.SourceID)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE id = $1 AND kind = 'composio' AND app_id IS NULL AND tenant_id = $2`, *keyed.SourceID, org))
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1 AND user_id = $2 AND session_id IS NULL`, org, "thomas-org-"+org))

	// The vault holds the key encrypted, bound to the org (no plaintext in the row).
	var ciphertext []byte
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT s.ciphertext FROM secrets s JOIN composio_connections c ON c.secret_id = s.id WHERE c.tenant_id = $1`, org).Scan(&ciphertext))
	require.NotContains(t, string(ciphertext), composioTestKey)

	configured := f.setToolkits(t, "org-a", []string{"github"})
	require.True(t, configured.Configured)
	require.Equal(t, []string{"github"}, configured.Toolkits)

	// Listing the accounts opens the session (interim, until 3b.5-3's refresh route): the stub sees S3's exact request.
	res := f.get(t, "org-a", composioAccounts)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	accounts := decodeData[[]struct {
		Toolkit string `json:"toolkit"`
		Status  string `json:"status"`
	}](t, res)
	require.Len(t, accounts, 1)
	require.Equal(t, "github", accounts[0].Toolkit)

	requests := f.stub.recorded()
	require.Len(t, requests, 2)
	require.Equal(t, composioRequest{method: http.MethodPost, path: "/api/v3.1/tool_router/session", apiKey: composioTestKey,
		body: `{"user_id":"thomas-org-` + org + `","toolkits":{"enable":["github"]},"instant":false}`}, requests[0])
	require.Equal(t, composioRequest{method: http.MethodGet, path: "/api/v3/connected_accounts", query: "user_ids=thomas-org-" + org, apiKey: composioTestKey}, requests[1])

	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1 AND session_id LIKE 'trs_%' AND mcp_url = $2 AND session_toolkits = '{github}' AND status = 'ok'`,
		org, f.stub.URL+"/tool_router/mcp"))
	require.Equal(t, "ok", f.settings(t, "org-a").Status)

	// A second read reuses the session; changing the toolkits invalidates it.
	require.Equal(t, http.StatusOK, f.get(t, "org-a", composioAccounts).Code)
	require.Equal(t, 1, f.stub.sessions)
	f.setToolkits(t, "org-a", []string{"github", "gmail"})
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1 AND session_id IS NULL`, org))
	require.Equal(t, http.StatusOK, f.get(t, "org-a", composioAccounts).Code)
	require.Equal(t, 2, f.stub.sessions)

	// Replacing the key keeps the source and drops the session; the new key is what Composio then receives.
	f.setKey(t, "org-a", composioNewKey)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE tenant_id = $1 AND kind = 'composio'`, org))
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1 AND session_id IS NULL AND status = 'unknown'`, org))
	require.Equal(t, http.StatusOK, f.get(t, "org-a", composioAccounts).Code)
	last := f.stub.recorded()
	require.Equal(t, composioNewKey, last[len(last)-1].apiKey)

	// Delete removes the connection, the source with its tools and Agent rows, and the secret.
	sourceID := *keyed.SourceID
	_, err := f.pool.Exec(t.Context(), `INSERT INTO tools (tenant_id, source_id, name, policy, fingerprint) VALUES ($1, $2, 'COMPOSIO_SEARCH_TOOLS', 'auto', 'fp')`, org, sourceID)
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", composioPath).Code)
	require.Equal(t, 0, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE tenant_id = $1 AND kind = 'composio'`, org))
	require.Equal(t, 0, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1`, org))
	require.Equal(t, 0, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1`, sourceID))
	require.Equal(t, 0, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, org))
	require.False(t, f.settings(t, "org-a").HasKey)
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", composioPath).Code, "deleting nothing succeeds")

	require.Equal(t, []string{"composio.key.set", "composio.toolkits.updated", "composio.toolkits.updated", "composio.key.set", "composio.deleted"}, f.actions(t, "org-a"))
	// Neither the audit metadata nor the logs carry a key or the MCP URL.
	var metadata string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT string_agg(metadata::text, ' ') FROM audit_events WHERE tenant_id = $1 AND action LIKE 'composio.%'`, org).Scan(&metadata))
	for _, secret := range []string{composioTestKey, composioNewKey, "/tool_router/mcp"} {
		require.NotContains(t, metadata, secret)
		require.NotContains(t, f.logs.String(), secret)
	}
	require.Contains(t, f.logs.String(), "composio call")
}

func TestComposioAPI_TenantIsolation(t *testing.T) {
	f := newComposioFixture(t)
	f.setKey(t, "org-a", composioTestKey)
	f.setToolkits(t, "org-a", []string{"github"})
	require.Equal(t, http.StatusOK, f.get(t, "org-a", composioAccounts).Code)
	callsBefore := len(f.stub.recorded())

	b := f.settings(t, "org-b")
	require.False(t, b.Configured)
	require.False(t, b.HasKey)
	require.Nil(t, b.SourceID)

	res := f.get(t, "org-b", composioAccounts)
	require.Equal(t, http.StatusConflict, res.Code)
	requireErrorCode(t, res, "COMPOSIO_NOT_CONFIGURED")
	res = f.put(t, "org-b", composioPath, map[string]any{"toolkits": []string{"github"}})
	requireErrorCode(t, res, "COMPOSIO_NOT_CONFIGURED")
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-b", composioPath).Code, "org B's delete is a no-op")
	require.Len(t, f.stub.recorded(), callsBefore, "org B's calls never reach Composio")

	require.True(t, f.settings(t, "org-a").HasKey, "org A is untouched")

	// Each org has its own connection and its own Composio user.
	f.setKey(t, "org-b", composioNewKey)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1 AND user_id = $2`, f.orgs["org-b"], "thomas-org-"+f.orgs["org-b"]))
	require.Equal(t, 2, f.countRows(t, `SELECT count(*) FROM composio_connections`))
}

func TestComposioAPI_Validation(t *testing.T) {
	f := newComposioFixture(t)
	for name, value := range map[string]string{"empty": "", "newline": "ak\nbad", "too long": strings.Repeat("k", 4097)} {
		res := f.put(t, "org-a", composioKeyPath, map[string]any{"value": value})
		require.Equal(t, http.StatusBadRequest, res.Code, name+": "+res.Body.String())
		requireErrorCode(t, res, "VALIDATION_FAILED")
	}
	f.setKey(t, "org-a", composioTestKey)
	for name, toolkits := range map[string][]string{
		"upper case": {"GitHub"}, "dash": {"git-hub"}, "too many": {"a", "b", "c", "d"}, "too long": {strings.Repeat("a", 65)},
	} {
		res := f.put(t, "org-a", composioPath, map[string]any{"toolkits": toolkits})
		require.Equal(t, http.StatusBadRequest, res.Code, name+": "+res.Body.String())
		requireErrorCode(t, res, "VALIDATION_FAILED")
	}
	res := f.put(t, "org-a", composioPath, map[string]any{})
	require.Equal(t, http.StatusBadRequest, res.Code, "a missing list is refused")
	require.False(t, f.settings(t, "org-a").Configured)
}

func TestComposioAPI_RejectedKeyIsReportedAndRecorded(t *testing.T) {
	f := newComposioFixture(t)
	f.setKey(t, "org-a", composioTestKey)
	f.setToolkits(t, "org-a", []string{"github"})
	f.stub.status = http.StatusUnauthorized

	res := f.get(t, "org-a", composioAccounts)
	requireErrorCode(t, res, "COMPOSIO_REJECTED")
	require.NotContains(t, res.Body.String(), composioTestKey)
	state := f.settings(t, "org-a")
	require.Equal(t, "rejected", state.Status)
	require.Equal(t, "COMPOSIO_REJECTED", state.LastErrorCode)

	f.stub.status = http.StatusBadGateway
	res = f.get(t, "org-a", composioAccounts)
	require.Equal(t, http.StatusBadGateway, res.Code)
	requireErrorCode(t, res, "COMPOSIO_UNAVAILABLE")
	require.Equal(t, "unavailable", f.settings(t, "org-a").Status)

	f.stub.status = http.StatusCreated
	require.Equal(t, http.StatusOK, f.get(t, "org-a", composioAccounts).Code)
	require.Equal(t, "ok", f.settings(t, "org-a").Status)
}

func TestComposioAPI_ResponseNeverCarriesTheKey(t *testing.T) {
	f := newComposioFixture(t)
	f.setKey(t, "org-a", composioTestKey)
	raw := f.get(t, "org-a", composioPath).Body.Bytes()
	require.NotContains(t, string(raw), composioTestKey)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(rawDataOf(t, f.get(t, "org-a", composioPath)), &decoded))
	require.ElementsMatch(t, []string{"configured", "hasKey", "toolkits", "status", "lastErrorCode", "sourceId", "tools"}, keysOf(decoded))

	var unconfigured map[string]any
	require.NoError(t, json.Unmarshal(rawDataOf(t, f.get(t, "org-b", composioPath)), &unconfigured))
	require.ElementsMatch(t, []string{"configured", "hasKey", "toolkits", "status", "lastErrorCode", "tools"}, keysOf(unconfigured), "no sourceId before a key")
}

func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
