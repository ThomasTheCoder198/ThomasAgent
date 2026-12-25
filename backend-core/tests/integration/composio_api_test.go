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
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const (
	composioPath       = "/composio"
	composioKeyPath    = "/composio/key"
	composioAccounts   = "/composio/accounts"
	composioMaxToolkit = 3
	composioTestKey    = "ak_integration_test_key_0001"
	composioTestLink   = "https://connect.composio.dev/link/integration-secret"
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
	// linked are the toolkits a link was made for; like Composio, the stub then lists an INITIATED account for each,
	// created at linkedAt.
	linked   []string
	linkedAt time.Time
	// deadAccount adds an account Composio expired because its sign-in was never completed.
	deadAccount bool
}

type composioRequest struct {
	method, path, query, apiKey string
	body                        string
}

func newComposioStub(t *testing.T) *composioStub {
	t.Helper()
	stub := &composioStub{status: http.StatusCreated, linkedAt: time.Now()}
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
		switch {
		case strings.HasSuffix(r.URL.Path, "/link"):
			var linkBody struct {
				Toolkit string `json:"toolkit"`
			}
			_ = json.Unmarshal(raw, &linkBody)
			stub.linked = append(stub.linked, linkBody.Toolkit)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"link_token":"lt","redirect_url":"`+composioTestLink+`","connected_account_id":"ca_secret"}`)
			return
		case strings.Contains(r.URL.Path, "/api/v3.1/toolkits/"):
			slug := strings.TrimPrefix(r.URL.Path, "/api/v3.1/toolkits/")
			_, _ = io.WriteString(w, `{"slug":"`+slug+`","name":"`+slug+`","auth_schemes":["OAUTH2"],"meta":{"logo":"https://logos.composio.dev/api/x","description":"d","categories":[]}}`)
			return
		}
		items := []string{`{"id":"ca_github","status":"ACTIVE","toolkit":{"slug":"github"},"created_at":"2026-11-02T10:00:00Z"}`}
		if stub.deadAccount {
			items = append(items, `{"id":"ca_dead","status":"EXPIRED","toolkit":{"slug":"googlemeet"},"created_at":"2026-11-11T15:34:29Z","status_reason":"Authorization was started but not completed within 10 minutes","state":{"val":{"status":"EXPIRED","redirectUrl":"https://x"}}}`)
		}
		for _, slug := range stub.linked {
			items = append(items, `{"id":"ca_init_`+slug+`","status":"INITIATED","toolkit":{"slug":"`+slug+`"},"created_at":"`+stub.linkedAt.UTC().Format(time.RFC3339)+`"}`)
		}
		_, _ = io.WriteString(w, `{"items":[`+strings.Join(items, ",")+`]}`)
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
	svc := composioservice.NewComposioService(composiorepository.NewConnectionRepo(), customapprepository.NewToolRepo(), composioTestKey, rest,
		postgres.NewTransactor(auth.pool), audit.NewWriter(), composioMaxToolkit, nil,
		composioservice.WithConnectLinks([]string{"connect.composio.dev"}, 10*time.Minute),
		composioservice.WithCatalog(time.Minute, 10, "https://app.example.test/tools/composio/connected"))

	router := httpx.NewRouter(nil)
	api := router.Group("", httpx.LimitRequestDuration(customAppRouteBudget))
	session := api.Group("", authmiddleware.RequireSession(auth, false))
	scoped := session.Group("", orgmiddleware.RequireOrg(organizations))
	controller := composiocontroller.NewComposioController(svc, mcpBodyLimit, testListLimits)
	scoped.GET("/api/v1/orgs/:orgId/composio", controller.HandleGetSettings)
	scoped.PUT("/api/v1/orgs/:orgId/composio", controller.HandlePutToolkits)
	scoped.DELETE("/api/v1/orgs/:orgId/composio", controller.HandleDelete)
	scoped.GET("/api/v1/orgs/:orgId/composio/accounts", controller.HandleListAccounts)
	scoped.GET("/api/v1/orgs/:orgId/composio/toolkits", controller.HandleListToolkits)
	scoped.GET("/api/v1/orgs/:orgId/composio/toolkits/:slug", controller.HandleGetToolkit)
	scoped.POST("/api/v1/orgs/:orgId/composio/toolkits/:slug/connect", controller.HandleConnect)
	scoped.DELETE("/api/v1/orgs/:orgId/composio/toolkits/:slug/account", controller.HandleDisconnect)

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
	require.True(t, empty.Configured)
	require.True(t, empty.HasKey)
	require.Empty(t, empty.Toolkits)
	require.NotNil(t, empty.Toolkits, "toolkits is a list even when empty")
	require.Nil(t, empty.SourceID)

	keyed := f.setToolkits(t, "org-a", []string{})
	require.True(t, keyed.HasKey)
	require.True(t, keyed.Configured)
	require.NotNil(t, keyed.SourceID)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE id = $1 AND kind = 'composio' AND app_id IS NULL AND tenant_id = $2`, *keyed.SourceID, org))
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1 AND user_id = $2 AND session_id IS NULL`, org, "thomas-org-"+org))

	configured := f.setToolkits(t, "org-a", []string{"github"})
	require.True(t, configured.Configured)
	require.Equal(t, []string{"github"}, configured.Toolkits)

	// Listing the accounts opens the session (interim, until 3b.5-3's refresh route): the stub sees S3's exact request.
	_, sessionErr := f.svc.EnsureSession(tenant.WithID(t.Context(), org))
	require.NoError(t, sessionErr)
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
	require.Equal(t, composioRequest{method: http.MethodGet, path: "/api/v3/connected_accounts", query: "limit=100&user_ids=thomas-org-" + org, apiKey: composioTestKey}, requests[1])

	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1 AND session_id LIKE 'trs_%' AND mcp_url = $2 AND session_toolkits = '{github}' AND status = 'ok'`,
		org, f.stub.URL+"/tool_router/mcp"))
	require.Equal(t, "ok", f.settings(t, "org-a").Status)

	// A second read reuses the session; changing the toolkits invalidates it.
	require.Equal(t, http.StatusOK, f.get(t, "org-a", composioAccounts).Code)
	require.Equal(t, 1, f.stub.sessions)
	f.setToolkits(t, "org-a", []string{"github", "gmail"})
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1 AND session_id IS NULL`, org))
	require.Equal(t, http.StatusOK, f.get(t, "org-a", composioAccounts).Code)
	_, sessionErr = f.svc.EnsureSession(tenant.WithID(t.Context(), org))
	require.NoError(t, sessionErr)
	require.Equal(t, 2, f.stub.sessions)

	// Delete removes the connection, the source with its tools and Agent rows, and the secret.
	sourceID := *keyed.SourceID
	_, err := f.pool.Exec(t.Context(), `INSERT INTO tools (tenant_id, source_id, name, policy, fingerprint) VALUES ($1, $2, 'COMPOSIO_SEARCH_TOOLS', 'auto', 'fp')`, org, sourceID)
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", composioPath).Code)
	require.Equal(t, 0, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE tenant_id = $1 AND kind = 'composio'`, org))
	require.Equal(t, 0, f.countRows(t, `SELECT count(*) FROM composio_connections WHERE tenant_id = $1`, org))
	require.Equal(t, 0, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1`, sourceID))
	require.Equal(t, 0, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, org))
	require.True(t, f.settings(t, "org-a").HasKey)
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", composioPath).Code, "deleting nothing succeeds")

	require.Equal(t, []string{"composio.toolkits.updated", "composio.toolkits.updated", "composio.toolkits.updated", "composio.deleted"}, f.actions(t, "org-a"))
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
	for _, org := range []string{"org-a", "org-b"} {
		f.setToolkits(t, org, []string{"github"})
		require.Equal(t, http.StatusOK, f.get(t, org, composioAccounts).Code)
		calls := f.stub.recorded()
		require.Equal(t, composioTestKey, calls[len(calls)-1].apiKey)
		require.Contains(t, calls[len(calls)-1].query, "thomas-org-"+f.orgs[org])
	}
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-b", composioPath).Code)
	require.NotNil(t, f.settings(t, "org-a").SourceID)
	require.Nil(t, f.settings(t, "org-b").SourceID)
	require.True(t, f.settings(t, "org-b").Configured)
}

func TestComposioAPI_Validation(t *testing.T) {
	f := newComposioFixture(t)
	res := f.put(t, "org-a", composioKeyPath, map[string]any{"value": "unused"})
	require.Equal(t, http.StatusNotFound, res.Code)
	for name, toolkits := range map[string][]string{
		"upper case": {"GitHub"}, "dash": {"git-hub"}, "too many": {"a", "b", "c", "d"}, "too long": {strings.Repeat("a", 65)},
	} {
		res := f.put(t, "org-a", composioPath, map[string]any{"toolkits": toolkits})
		require.Equal(t, http.StatusBadRequest, res.Code, name+": "+res.Body.String())
		requireErrorCode(t, res, "VALIDATION_FAILED")
	}
	res = f.put(t, "org-a", composioPath, map[string]any{})
	require.Equal(t, http.StatusBadRequest, res.Code, "a missing list is refused")
	require.True(t, f.settings(t, "org-a").Configured)
}

func TestComposioAPI_RejectedKeyIsReportedAndRecorded(t *testing.T) {
	f := newComposioFixture(t)
	f.setToolkits(t, "org-a", []string{"github"})
	f.stub.status = http.StatusUnauthorized
	_, err := f.svc.EnsureSession(tenant.WithID(t.Context(), f.orgs["org-a"]))
	require.ErrorIs(t, err, errors.ErrComposioRejected)
	require.Equal(t, "rejected", f.settings(t, "org-a").Status)
	f.stub.status = http.StatusCreated
	_, err = f.svc.EnsureSession(tenant.WithID(t.Context(), f.orgs["org-a"]))
	require.NoError(t, err)
	require.Equal(t, "ok", f.settings(t, "org-a").Status)
}

func TestComposioAPI_ResponseNeverCarriesTheKey(t *testing.T) {
	f := newComposioFixture(t)
	f.setToolkits(t, "org-a", []string{"github"})
	raw := f.get(t, "org-a", composioPath).Body.Bytes()
	require.NotContains(t, string(raw), composioTestKey)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(rawDataOf(t, f.get(t, "org-a", composioPath)), &decoded))
	require.ElementsMatch(t, []string{"configured", "hasKey", "toolkits", "status", "lastErrorCode", "sourceId", "maxToolkits"}, keysOf(decoded))

	var unconfigured map[string]any
	require.NoError(t, json.Unmarshal(rawDataOf(t, f.get(t, "org-b", composioPath)), &unconfigured))
	require.ElementsMatch(t, []string{"configured", "hasKey", "toolkits", "status", "lastErrorCode", "maxToolkits"}, keysOf(unconfigured), "no sourceId before a key")
}

func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func TestComposioAPI_ConnectAndDisconnectToolkit(t *testing.T) {
	f := newComposioFixture(t)
	connect := f.post(t, "org-a", composioPath+"/toolkits/gmail/connect", nil)
	require.Equal(t, http.StatusOK, connect.Code, connect.Body.String())
	require.Contains(t, connect.Body.String(), composioTestLink, "the link reaches the user who asked for it")
	require.Equal(t, []string{"gmail"}, f.settings(t, "org-a").Toolkits)
	require.Empty(t, f.settings(t, "org-b").Toolkits, "another org is untouched")

	var link *composioRequest
	for _, req := range f.stub.recorded() {
		if strings.HasSuffix(req.path, "/link") {
			link = &req
		}
	}
	require.NotNil(t, link)
	require.JSONEq(t, `{"toolkit":"gmail","callback_url":"https://app.example.test/tools/composio/connected"}`, link.body)
	require.Equal(t, composioTestKey, link.apiKey)

	// The link is a capability: neither the log nor the audit row may hold it, and the audit holds only the slug.
	require.NotContains(t, f.logs.String(), "integration-secret")
	require.NotContains(t, f.logs.String(), "ca_secret")
	var metadata string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT metadata::text FROM audit_events WHERE tenant_id = $1 AND action = 'composio.toolkit.connect_started'`, f.orgs["org-a"]).Scan(&metadata))
	require.JSONEq(t, `{"toolkit":"gmail"}`, metadata)

	missing := f.post(t, "org-a", composioPath+"/toolkits/Bad_Slug!/connect", nil)
	require.Equal(t, http.StatusNotFound, missing.Code)

	gone := f.delete(t, "org-a", composioPath+"/toolkits/gmail/account")
	require.Equal(t, http.StatusNoContent, gone.Code, gone.Body.String())
	require.Empty(t, f.settings(t, "org-a").Toolkits)
	require.Contains(t, f.actions(t, "org-a"), "composio.toolkit.disconnected")
	again := f.delete(t, "org-a", composioPath+"/toolkits/gmail/account")
	require.Equal(t, http.StatusNoContent, again.Code, "disconnecting nothing succeeds")
}

func TestComposioAPI_ToolkitCatalogStateIsPerOrg(t *testing.T) {
	f := newComposioFixture(t)
	f.setToolkits(t, "org-a", []string{"github"})
	res := f.get(t, "org-a", composioPath+"/toolkits/github")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Contains(t, res.Body.String(), `"state":"connected"`)
	other := f.get(t, "org-b", composioPath+"/toolkits/github")
	require.Equal(t, http.StatusOK, other.Code)
	users := map[string]bool{}
	for _, req := range f.stub.recorded() {
		if strings.HasSuffix(req.path, "/connected_accounts") {
			users[req.query] = true
		}
	}
	require.Len(t, users, 2, "each org's accounts are asked for under its own Composio user")
}

func (s *composioStub) ageLinks(age time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.linkedAt = time.Now().Add(-age)
}

func (f *composioFixture) connectedSlugs(t *testing.T, org string) []string {
	t.Helper()
	res := f.get(t, org, composioPath+"/toolkits?connected=true&limit=20")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	items := decodeData[[]struct {
		Slug  string `json:"slug"`
		State string `json:"state"`
	}](t, res)
	var slugs []string
	for _, item := range items {
		require.NotEqual(t, "available", item.State, "the connected scope never shows an unconnected toolkit")
		slugs = append(slugs, item.Slug)
	}
	return slugs
}

func TestComposioAPI_AbandonedConnectIsNotConnectedAndIsPruned(t *testing.T) {
	f := newComposioFixture(t)
	f.setToolkits(t, "org-a", []string{"gmail"}) // legacy entry from the old slug picker: no account
	require.Equal(t, []string{"github"}, f.connectedSlugs(t, "org-a"), "gmail has no account; github has the stub's ACTIVE one")

	require.Equal(t, http.StatusOK, f.post(t, "org-a", composioPath+"/toolkits/notion/connect", nil).Code)
	require.Equal(t, []string{"github"}, f.connectedSlugs(t, "org-a"), "sign-in in progress is pending, not connected")
	require.ElementsMatch(t, []string{"notion"}, f.settings(t, "org-a").Toolkits, "the count no longer holds legacy gmail")

	// The popup is closed: the UI withdraws the toolkit; no real account exists, so only the slug (and stale gmail) goes.
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", composioPath+"/toolkits/notion/account").Code)
	require.Empty(t, f.settings(t, "org-a").Toolkits)
	require.Equal(t, []string{"github"}, f.connectedSlugs(t, "org-a"))
	var stored []string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT toolkits FROM composio_connections WHERE tenant_id = $1`, f.orgs["org-a"]).Scan(&stored))
	require.Empty(t, stored, "the stored list went back to baseline")
}

func TestComposioAPI_AbandonedConnectOlderThanTheLinkTTLIsPrunedWithoutTheUI(t *testing.T) {
	f := newComposioFixture(t)
	require.Equal(t, http.StatusOK, f.post(t, "org-a", composioPath+"/toolkits/notion/connect", nil).Code)
	f.stub.ageLinks(time.Hour)
	require.Equal(t, http.StatusOK, f.post(t, "org-a", composioPath+"/toolkits/slack/connect", nil).Code)
	var stored []string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT toolkits FROM composio_connections WHERE tenant_id = $1`, f.orgs["org-a"]).Scan(&stored))
	require.Equal(t, []string{"slack"}, stored)
}

func TestComposioAPI_ANeverCompletedSignInIsNotConnectedAndIsCleanedUp(t *testing.T) {
	f := newComposioFixture(t)
	f.stub.mu.Lock()
	f.stub.deadAccount = true
	f.stub.mu.Unlock()
	f.setToolkits(t, "org-a", []string{"googlemeet"})
	require.Equal(t, []string{"github"}, f.connectedSlugs(t, "org-a"), "an EXPIRED account that never held credentials is not 'needs re-auth'")
	require.Empty(t, f.settings(t, "org-a").Toolkits)
	res := f.get(t, "org-a", composioPath+"/toolkits/googlemeet")
	require.Contains(t, res.Body.String(), `"state":"available"`)

	require.Equal(t, http.StatusOK, f.post(t, "org-a", composioPath+"/toolkits/slack/connect", nil).Code)
	var stored []string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT toolkits FROM composio_connections WHERE tenant_id = $1`, f.orgs["org-a"]).Scan(&stored))
	require.Equal(t, []string{"slack"}, stored, "googlemeet is pruned")
	var deleted []string
	for _, req := range f.stub.recorded() {
		if req.method == http.MethodDelete {
			deleted = append(deleted, req.path)
		}
	}
	require.Equal(t, []string{"/api/v3.1/connected_accounts/ca_dead"}, deleted, "the dead account goes; the ACTIVE github one stays")
}
