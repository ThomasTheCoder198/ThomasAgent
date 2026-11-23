package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
	googlecontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/controller"
	googlerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/repository"
	googleservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redislock"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const (
	googleOrg        = "org-a"
	googleConnected  = "https://app.test/google/connected"
	googleDocID      = "doc-1"
	googleSheetID    = "sheet-1"
	googleSlidesID   = "slides-1"
	googleAccessOne  = "synthetic-access-1"
	googleRefreshOne = "synthetic-refresh-1"
	docMIME          = "application/vnd.google-apps.document"
	sheetMIME        = "application/vnd.google-apps.spreadsheet"
	slidesMIME       = "application/vnd.google-apps.presentation"
)

type driveFile struct {
	Name, MIME string
	Modified   time.Time
}

// fakeGoogle stands in for Google's token, userinfo, revoke and Drive endpoints. It never sees a real credential.
type fakeGoogle struct {
	*httptest.Server
	mu          sync.Mutex
	expiresIn   int
	refreshFail bool
	refreshes   int
	accessSeq   int
	revoked     []string
	files       map[string]driveFile
	lastVerif   string
	driveAuth   []string
	driveStatus int
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	t.Helper()
	g := &fakeGoogle{expiresIn: 3600, accessSeq: 1, files: map[string]driveFile{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", g.token)
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONBody(w, http.StatusOK, map[string]string{"email": "operator@example.test"})
	})
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		g.mu.Lock()
		g.revoked = append(g.revoked, r.Form.Get("token"))
		g.mu.Unlock()
	})
	mux.HandleFunc("/drive/files/", g.drive)
	g.Server = httptest.NewServer(mux)
	t.Cleanup(g.Close)
	return g
}

func (g *fakeGoogle) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Form.Get("grant_type") == "authorization_code" {
		g.lastVerif = r.Form.Get("code_verifier")
		writeJSONBody(w, http.StatusOK, map[string]any{"access_token": googleAccessOne, "refresh_token": googleRefreshOne, "token_type": "Bearer", "expires_in": g.expiresIn})
		return
	}
	if g.refreshFail {
		writeJSONBody(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	g.refreshes++
	g.accessSeq++
	g.expiresIn = 3600
	writeJSONBody(w, http.StatusOK, map[string]any{"access_token": "synthetic-access-" + string(rune('0'+g.accessSeq)), "token_type": "Bearer", "expires_in": 3600})
}

func (g *fakeGoogle) drive(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.driveAuth = append(g.driveAuth, r.Header.Get("Authorization"))
	if g.driveStatus != 0 {
		w.WriteHeader(g.driveStatus)
		return
	}
	file, ok := g.files[strings.TrimPrefix(r.URL.Path, "/drive/files/")]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	writeJSONBody(w, http.StatusOK, map[string]any{"id": strings.TrimPrefix(r.URL.Path, "/drive/files/"), "name": file.Name, "mimeType": file.MIME, "modifiedTime": file.Modified.Format(time.RFC3339)})
}

func (g *fakeGoogle) set(id string, file driveFile) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files[id] = file
}

func (g *fakeGoogle) setRefreshFail(fail bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refreshFail = fail
}

// setDriveStatus makes every Drive call answer status (0 serves the files again): a token Google rejects although the
// locally stored expiry has not passed.
func (g *fakeGoogle) setDriveStatus(status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.driveStatus = status
}

func (g *fakeGoogle) setExpiresIn(seconds int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.expiresIn = seconds
}

func (g *fakeGoogle) refreshCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.refreshes
}

type googleFixture struct {
	pool    *pgxpool.Pool
	google  *fakeGoogle
	ragx    *fakeRagx
	logs    *bytes.Buffer
	auth    googleservice.GoogleAuthService
	sources googleservice.KBSourceService
	sync    googleservice.SyncService
	router  *gin.Engine
	user    uuid.UUID
	kb      uuid.UUID
	clock   *time.Time
	cfg     config.GoogleConfig
}

type googleOptions struct{ unconfigured bool }

func newGoogleFixture(t *testing.T, options googleOptions) *googleFixture {
	t.Helper()
	pool := pgtest.Start(t)
	seedReadyOrg(t, pool, googleOrg)
	seedReadyOrg(t, pool, "org-b")
	user := seedUser(t, pool, "owner@test.local")
	g := newFakeGoogle(t)
	fakeRagx := newFakeRagx(t)
	logs := &bytes.Buffer{}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, err := vault.NewCipher("v1", base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	cfg := config.GoogleConfig{ClientID: "client", ClientSecret: "client-secret", RedirectURL: "http://web.test/api/v1/google/oauth/callback", ConnectedURL: googleConnected,
		PickerAPIKey: "picker-key", AppID: "app-id", OAuthStateTTL: 10 * time.Minute, RefreshSkew: time.Minute, SyncInterval: time.Hour, SyncBatch: 100,
		SyncTimeout: time.Minute, ImportTimeout: 30 * time.Second, HTTPTimeout: 5 * time.Second}
	if options.unconfigured {
		cfg.ClientID, cfg.ClientSecret = "", ""
	}
	now := time.Now()
	f := &googleFixture{pool: pool, google: g, ragx: fakeRagx, logs: logs, user: user, kb: uuid.New(), clock: &now, cfg: cfg}
	log := logger(t, logs)
	oauth := googleclient.NewOAuthClient(googleclient.OAuthClientConfig{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURL: cfg.RedirectURL,
		AuthURL: g.URL + "/auth", TokenURL: g.URL + "/token", UserInfoURL: g.URL + "/userinfo", RevokeURL: g.URL + "/revoke", Timeout: cfg.HTTPTimeout}, g.Client(), log)
	clock := func() time.Time { return *f.clock }
	locker := redislock.New(redistest.Start(t))
	f.auth = googleservice.NewGoogleAuthService(googleservice.AuthDeps{Tx: postgres.NewTransactor(pool), Connections: googlerepository.NewConnectionRepo(),
		States: googlerepository.NewOAuthStateRepo(), Sources: googlerepository.NewSourceRepo(), Secrets: vault.NewStore(cipher), OAuth: oauth, Locker: locker,
		Audit: audit.NewWriter(), Config: cfg, Log: log, Now: clock})
	deps := googleservice.SourceDeps{Tx: postgres.NewTransactor(pool), Sources: googlerepository.NewSourceRepo(), Tokens: f.auth,
		Drive: googleclient.NewDriveClient(g.Client(), g.URL+"/drive"), Ragx: fakeRagx.caller(t, logs), Locker: locker, Audit: audit.NewWriter(), Config: cfg, Log: log, Now: clock}
	f.sources = googleservice.NewKBSourceService(deps)
	f.sync = googleservice.NewSyncService(deps)
	fakeRagx.setResponder(f.importResponder)
	f.router = f.newRouter(t)
	return f
}

func (f *googleFixture) importResponder(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/imports") {
		ragxError(http.StatusNotFound, "NOT_FOUND")(w, r)
		return
	}
	writeJSONBody(w, http.StatusAccepted, map[string]any{"data": map[string]any{"id": uuid.NewString(), "kbId": f.kb.String(), "name": "x.md", "version": 1,
		"contentType": "text/markdown", "sizeBytes": 5, "sha256": "x", "status": "pending", "errorCode": "", "degraded": false,
		"createdAt": "2026-11-22T00:00:00Z", "updatedAt": "2026-11-22T00:00:00Z"}, "meta": map[string]any{"requestId": "x"}})
}

func (f *googleFixture) newRouter(t *testing.T) *gin.Engine {
	t.Helper()
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(logger(t, f.logs)))
	router.Use(func(c *gin.Context) {
		ctx := tenant.WithID(c.Request.Context(), c.Param("orgId"))
		c.Request = c.Request.WithContext(requestid.NewContext(authmiddleware.WithUser(ctx, authmodel.User{ID: f.user}), requestid.NewRequest()))
		c.Next()
	})
	google := googlecontroller.NewGoogleController(f.auth, f.cfg.ConnectedURL)
	sources := googlecontroller.NewKBSourceController(f.sources, pagination.Limits{Default: 50, Max: 100}, testMaxBodyBytes)
	router.GET(googlecontroller.CallbackPath, google.HandleCallback)
	router.GET(googlecontroller.ConnectionPath, google.HandleGetConnection)
	router.DELETE(googlecontroller.ConnectionPath, google.HandleDeleteConnection)
	router.POST(googlecontroller.StartPath, google.HandleStart)
	router.GET(googlecontroller.PickerConfigPath, google.HandlePickerConfig)
	router.GET(googlecontroller.SourcesPath, sources.HandleList)
	router.POST(googlecontroller.SourcesPath, sources.HandleCreate)
	router.POST(googlecontroller.SourceSyncPath, sources.HandleSync)
	router.DELETE(googlecontroller.SourcePath, sources.HandleDelete)
	return router
}

// ctx is an org operator's request context; the request id is what the ragx token is signed with.
func (f *googleFixture) ctx(org string) context.Context {
	ctx := tenant.WithID(context.Background(), org)
	return requestid.NewContext(authmiddleware.WithUser(ctx, authmodel.User{ID: f.user}), requestid.NewRequest())
}

// callbackCtx is the callback's context: a session user and no org, because the stored state names the tenant.
func (f *googleFixture) callbackCtx() context.Context {
	return authmiddleware.WithUser(context.Background(), authmodel.User{ID: f.user})
}

// connect runs Start and Callback like the browser would, against the fake Google.
func (f *googleFixture) connect(t *testing.T, org string) {
	t.Helper()
	authURL, err := f.auth.Start(f.ctx(org))
	require.NoError(t, err)
	parsed, err := url.Parse(authURL)
	require.NoError(t, err)
	require.NoError(t, f.auth.Callback(f.callbackCtx(), googleOAuthCallback(parsed.Query().Get("state"), "code")))
}

func (f *googleFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

func (f *googleFixture) importCalls() []ragxCall {
	var out []ragxCall
	for _, call := range f.ragx.calls() {
		if strings.HasSuffix(call.path, "/imports") {
			out = append(out, call)
		}
	}
	return out
}

func (f *googleFixture) importBody(t *testing.T, call ragxCall) map[string]string {
	t.Helper()
	var body map[string]string
	require.NoError(t, json.Unmarshal(call.body, &body))
	return body
}
