package integration

import (
	"bytes"
	"context"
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
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	authclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/client"
	authcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/controller"
	authlimiter "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/limiter"
	authloginstate "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/loginstate"
	authrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/repository"
	authservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/service"
	authutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/util"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	loginWeb          = "https://app.test"
	loginAccessToken  = "synthetic-login-access"
	loginGoodCode     = "synthetic-auth-code"
	loginStateTTL     = 7 * time.Minute
	loginMemberEmail  = "member@example.test"
	loginRemoteAddr   = "10.0.0.1:1234"
	loginStateKeyBase = "core:login-oauth:"
)

// loginGoogle is a fake Google that answers the token and userinfo endpoints with the identity a test sets.
type loginGoogle struct {
	*httptest.Server
	mu       sync.Mutex
	identity map[string]any
	codes    []string
}

func newLoginGoogle(t *testing.T) *loginGoogle {
	t.Helper()
	g := &loginGoogle{}
	g.setIdentity("sub-1", loginMemberEmail, true)
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		g.mu.Lock()
		g.codes = append(g.codes, r.Form.Get("code"))
		g.mu.Unlock()
		if r.Form.Get("code") != loginGoodCode || r.Form.Get("code_verifier") == "" {
			writeJSONBody(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{"access_token": loginAccessToken, "token_type": "Bearer", "expires_in": 3600})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+loginAccessToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		writeJSONBody(w, http.StatusOK, g.identity)
	})
	g.Server = httptest.NewServer(mux)
	t.Cleanup(g.Close)
	return g
}

func (g *loginGoogle) setIdentity(sub, email string, verified bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.identity = map[string]any{"sub": sub, "email": email, "email_verified": verified, "name": "Member Name"}
}

type googleLoginFixture struct {
	pool    *pgxpool.Pool
	redis   *redis.Client
	google  *loginGoogle
	metrics *metrics.Metrics
	logs    *bytes.Buffer
	svc     authservice.AuthService
	router  *gin.Engine
	admin   uuid.UUID
	now     func() time.Time
}

type googleLoginOptions struct {
	notConfigured bool
	ipMax         int
}

func newGoogleLoginFixture(t *testing.T, options googleLoginOptions) *googleLoginFixture {
	t.Helper()
	pool := pgtest.Start(t)
	f := &googleLoginFixture{pool: pool, redis: redistest.Start(t), google: newLoginGoogle(t), logs: &bytes.Buffer{}, now: time.Now,
		metrics: metrics.New([]float64{0.1, 1}, []float64{0.1, 1})}
	f.admin = seedUser(t, pool, ownerEmail)
	log := logger(t, f.logs)
	authConfig := config.AuthConfig{SessionTTL: time.Hour, MinPasswordLength: 12}
	var opts []authservice.Option
	if !options.notConfigured {
		oauth := googleclient.NewOAuthClient(googleclient.OAuthClientConfig{ClientID: "client", ClientSecret: "client-secret", RedirectURL: loginWeb + "/api/v1/auth/google/callback",
			AuthURL: f.google.URL + "/auth", TokenURL: f.google.URL + "/token", UserInfoURL: f.google.URL + "/userinfo", Scopes: googleclient.GoogleSignInScopes, Timeout: 5 * time.Second},
			f.google.Client(), log)
		opts = append(opts, authservice.WithGoogleLogin(authservice.GoogleLoginDeps{
			Client: authclient.NewGoogleSignInClient(oauth), States: authloginstate.NewStore(f.redis), Recorder: f.metrics, Log: log, StateTTL: loginStateTTL,
			Members: func(db postgres.DBTX) authservice.LoginMemberships { return memberrepository.NewMemberRepo(db) },
		}))
	}
	f.svc = authservice.NewAuthService(authrepository.NewUserRepo(pool), authrepository.NewSessionRepo(pool, 0), pool, authConfig, func() time.Time { return f.now() }, opts...)
	ipMax := options.ipMax
	if ipMax == 0 {
		ipMax = config.DefaultLoginIPMaxAttempts
	}
	limiter := authlimiter.NewLoginLimiter(f.redis, config.AuthConfig{LoginMaxAttempts: 5, LoginEmailMaxAttempts: 5, LoginIPMaxAttempts: ipMax, LoginWindow: time.Minute}, testLimiterIdentityKey)
	controller := authcontroller.NewAuthController(authcontroller.AuthControllerParams{AuthService: f.svc, Limiter: limiter, CookieSecure: true, Logger: log,
		PublicWebURL: loginWeb + "/", GoogleStateTTL: loginStateTTL})
	f.router = httpx.NewRouter(httpx.NewSlogErrorLogger(log), httpx.LogAccess(log)) // the access log is what production mounts, and the callback URL carries state and code
	f.router.GET(authcontroller.ProvidersPath, controller.HandleProviders)
	f.router.GET(authcontroller.GoogleStartPath, controller.HandleGoogleStart)
	f.router.GET(authcontroller.GoogleCallbackPath, controller.HandleGoogleCallback)
	return f
}

func (f *googleLoginFixture) get(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = loginRemoteAddr
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// start runs GET /auth/google/start and returns Google's URL parameters plus the nonce cookie.
func (f *googleLoginFixture) start(t *testing.T) (state string, nonce *http.Cookie) {
	t.Helper()
	rec := f.get(authcontroller.GoogleStartPath)
	require.Equal(t, http.StatusFound, rec.Code)
	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	state = location.Query().Get("state")
	require.NotEmpty(t, state)
	return state, cookie(rec, authutil.LoginNonceCookie)
}

func (f *googleLoginFixture) callback(state, code string, nonce *http.Cookie) *httptest.ResponseRecorder {
	query := url.Values{"state": {state}}
	if code != "" {
		query.Set("code", code)
	}
	var cookies []*http.Cookie
	if nonce != nil {
		cookies = append(cookies, nonce)
	}
	return f.get(authcontroller.GoogleCallbackPath+"?"+query.Encode(), cookies...)
}

// signIn is the whole browser round trip for the identity Google currently reports.
func (f *googleLoginFixture) signIn(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	state, nonce := f.start(t)
	return f.callback(state, loginGoodCode, nonce)
}

func (f *googleLoginFixture) expectSignedIn(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, loginWeb+"/", rec.Header().Get("Location"))
	session := cookie(rec, authutil.SessionCookie)
	require.NotNil(t, session)
	require.NotEmpty(t, session.Value)
	require.True(t, session.HttpOnly)
	require.NotNil(t, cookie(rec, authutil.CSRFCookie))
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	nonce := cookie(rec, authutil.LoginNonceCookie)
	require.NotNil(t, nonce, "the nonce cookie is cleared")
	require.Negative(t, nonce.MaxAge)
}

func (f *googleLoginFixture) expectRefused(t *testing.T, rec *httptest.ResponseRecorder, code string) {
	t.Helper()
	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, loginWeb+"/login?error="+code, rec.Header().Get("Location"))
	require.Nil(t, cookie(rec, authutil.SessionCookie), "a refusal never sets a session")
	require.Nil(t, cookie(rec, authutil.CSRFCookie))
	nonce := cookie(rec, authutil.LoginNonceCookie)
	require.NotNil(t, nonce)
	require.Negative(t, nonce.MaxAge, "the nonce cookie is cleared on every outcome")
}

func (f *googleLoginFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

func (f *googleLoginFixture) invite(t *testing.T, org, email string, expiresIn time.Duration) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `INSERT INTO org_members (tenant_id, email, permissions, invited_by, invite_expires_at)
		VALUES ($1, $2, $3, $4, now() + $5::interval) RETURNING id`, org, email, []string{"agents.read"}, f.admin, expiresIn.String()).Scan(&id))
	return id
}

func (f *googleLoginFixture) userID(t *testing.T, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE email = $1`, email).Scan(&id))
	return id
}

func (f *googleLoginFixture) metricLine(t *testing.T, outcome string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	f.metrics.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	prefix := `core_auth_google_login_total{outcome="` + outcome + `"}`
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return "0"
}

func TestGoogleLogin_FirstLoginActivatesInvitesAndIssuesSession(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	orgs := []string{"org-a", "org-b", "org-c"}
	for _, org := range orgs {
		seedReadyOrg(t, f.pool, org)
		f.invite(t, org, loginMemberEmail, time.Hour)
	}
	f.google.setIdentity("sub-1", "  Member@Example.TEST ", true)

	rec := f.signIn(t)

	f.expectSignedIn(t, rec)
	user := f.userID(t, loginMemberEmail)
	var kind, sub string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT kind, google_sub FROM users WHERE id = $1`, user).Scan(&kind, &sub))
	require.Equal(t, "member", kind)
	require.Equal(t, "sub-1", sub)
	require.Equal(t, 3, f.count(t, `SELECT count(*) FROM org_members WHERE user_id = $1 AND status = 'active' AND joined_at IS NOT NULL`, user), "every pending invitation became a membership")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1`, user))
	require.Equal(t, 3, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'member.activate' AND actor = $1 AND metadata->>'via' = 'google'`, "user:"+user.String()))
	require.Equal(t, 3, f.count(t, `SELECT count(DISTINCT tenant_id) FROM audit_events WHERE action = 'member.activate' AND tenant_id = ANY($1)`, orgs), "one audit row per org, in that org's tenant")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'auth.login' AND actor = $1`, "user:"+user.String()))
	require.Equal(t, "1", f.metricLine(t, metrics.AuthGoogleSuccess))
}

func TestGoogleLogin_NotInvitedRefused(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	f.invite(t, "org-a", "someone-else@example.test", time.Hour)

	rec := f.signIn(t)

	f.expectRefused(t, rec, "AUTH_NOT_INVITED")
	require.Zero(t, f.count(t, `SELECT count(*) FROM users WHERE email = $1`, loginMemberEmail), "a refusal rolls back the user too")
	require.Zero(t, f.count(t, `SELECT count(*) FROM sessions WHERE user_id <> $1`, f.admin))
	require.Equal(t, "1", f.metricLine(t, metrics.AuthGoogleNotInvited))
}

func TestGoogleLogin_ExpiredInviteRefused(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	invite := f.invite(t, "org-a", loginMemberEmail, time.Hour)
	f.now = func() time.Time { return time.Now().Add(2 * time.Hour) } // the invitation lapsed

	rec := f.signIn(t)

	f.expectRefused(t, rec, "AUTH_NOT_INVITED")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM org_members WHERE id = $1 AND status = 'invited' AND user_id IS NULL`, invite))
	require.Zero(t, f.count(t, `SELECT count(*) FROM users WHERE email = $1`, loginMemberEmail))
}

func TestGoogleLogin_UnverifiedEmailRefused(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	invite := f.invite(t, "org-a", loginMemberEmail, time.Hour)
	f.google.setIdentity("sub-1", loginMemberEmail, false)

	rec := f.signIn(t)

	f.expectRefused(t, rec, "AUTH_NOT_INVITED")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM org_members WHERE id = $1 AND status = 'invited'`, invite), "an unverified address never claims an invitation")
	require.Zero(t, f.count(t, `SELECT count(*) FROM users WHERE email = $1`, loginMemberEmail))
	require.Equal(t, "1", f.metricLine(t, metrics.AuthGoogleUnverifiedEmail))
}

// Review Focus 5: the same email from another Google account is refused with a warning that names no email.
func TestGoogleLogin_SubMismatchRefused(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	f.expectSignedIn(t, f.signIn(t))
	user := f.userID(t, loginMemberEmail)
	sessions := f.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1`, user)
	f.logs.Reset()
	f.google.setIdentity("sub-recreated", loginMemberEmail, true)

	rec := f.signIn(t)

	f.expectRefused(t, rec, "AUTH_NOT_INVITED")
	require.Equal(t, sessions, f.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1`, user), "no session for the other account")
	var sub string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT google_sub FROM users WHERE id = $1`, user).Scan(&sub))
	require.Equal(t, "sub-1", sub, "the binding is untouched")
	logs := f.logs.String()
	require.Contains(t, logs, `"WARN"`)
	require.Contains(t, logs, metrics.AuthGoogleSubMismatch)
	require.NotContains(t, strings.ToLower(logs), "example.test", "the warning names no email")
	require.NotContains(t, logs, "sub-recreated")
	require.Equal(t, "1", f.metricLine(t, metrics.AuthGoogleSubMismatch))
}

func TestGoogleLogin_StateSingleUse(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	state, nonce := f.start(t)
	require.Equal(t, int64(1), f.redis.Exists(context.Background(), loginStateKeyBase+state).Val())
	require.InDelta(t, loginStateTTL.Seconds(), f.redis.TTL(context.Background(), loginStateKeyBase+state).Val().Seconds(), 5)

	f.expectSignedIn(t, f.callback(state, loginGoodCode, nonce))
	require.Zero(t, f.redis.Exists(context.Background(), loginStateKeyBase+state).Val(), "the state is spent")

	f.expectRefused(t, f.callback(state, loginGoodCode, nonce), "GOOGLE_OAUTH_FAILED")
	f.expectRefused(t, f.callback("never-issued", loginGoodCode, nonce), "GOOGLE_OAUTH_FAILED")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1`, f.userID(t, loginMemberEmail)), "the replay opened no second session")
}

func TestGoogleLogin_StateMustMatchBrowserCookie(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	for name, attacker := range map[string]*http.Cookie{
		"missing":   nil,
		"different": {Name: authutil.LoginNonceCookie, Value: "another-browsers-nonce"},
	} {
		t.Run(name, func(t *testing.T) {
			state, nonce := f.start(t)
			f.expectRefused(t, f.callback(state, loginGoodCode, attacker), "GOOGLE_OAUTH_FAILED")
			require.Zero(t, f.redis.Exists(context.Background(), loginStateKeyBase+state).Val(), "a refused callback still consumes the state")
			f.expectRefused(t, f.callback(state, loginGoodCode, nonce), "GOOGLE_OAUTH_FAILED")
			require.Empty(t, f.google.codes, "Google was never asked to exchange the code")
		})
	}
	require.Zero(t, f.count(t, `SELECT count(*) FROM users WHERE email = $1`, loginMemberEmail))
	require.Equal(t, "2", f.metricLine(t, metrics.AuthGoogleNonceMismatch))
}

func TestGoogleLogin_StartSetsNonceCookieAndPKCE(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	rec := f.get(authcontroller.GoogleStartPath)
	require.Equal(t, http.StatusFound, rec.Code)
	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	q := location.Query()
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.NotEmpty(t, q.Get("code_challenge"))
	require.Equal(t, "openid email profile", q.Get("scope"))
	require.Equal(t, loginWeb+"/api/v1/auth/google/callback", q.Get("redirect_uri"))
	nonce := cookie(rec, authutil.LoginNonceCookie)
	require.NotNil(t, nonce)
	require.True(t, nonce.HttpOnly)
	require.True(t, nonce.Secure)
	require.Equal(t, http.SameSiteLaxMode, nonce.SameSite)
	require.Equal(t, "/api/v1/auth/google", nonce.Path)
	require.Equal(t, int(loginStateTTL.Seconds()), nonce.MaxAge)
	// The verifier behind the challenge never leaves the server: the URL has the challenge only.
	require.NotEqual(t, oauth2.S256ChallengeFromVerifier(nonce.Value), q.Get("code_challenge"))
}

func TestGoogleLogin_ReinviteAfterRemovalBindsNewSub(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	f.expectSignedIn(t, f.signIn(t))
	user := f.userID(t, loginMemberEmail)
	// What MemberService.Remove does for a last membership: the row, the sessions and the binding go; the user stays.
	ctx := tenant.WithID(context.Background(), "org-a")
	_, err := f.pool.Exec(ctx, `DELETE FROM org_members WHERE tenant_id = 'org-a' AND user_id = $1`, user)
	require.NoError(t, err)
	repo := memberrepository.NewMemberRepo(f.pool)
	_, err = repo.DeleteUserSessions(ctx, user)
	require.NoError(t, err)
	require.NoError(t, repo.ClearUserGoogleSub(ctx, user))
	f.google.setIdentity("sub-new-account", loginMemberEmail, true)

	f.expectRefused(t, f.signIn(t), "AUTH_NOT_INVITED") // removed and not re-invited yet
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	f.expectSignedIn(t, f.signIn(t))

	var sub string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT google_sub FROM users WHERE id = $1`, user).Scan(&sub))
	require.Equal(t, "sub-new-account", sub, "the same user, bound to the new Google account")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM users WHERE email = $1`, loginMemberEmail))
}

func TestGoogleLogin_ExistingMemberActivatesNewOrgInvite(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	seedReadyOrg(t, f.pool, "org-b")
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	f.expectSignedIn(t, f.signIn(t))
	user := f.userID(t, loginMemberEmail)
	second := f.invite(t, "org-b", loginMemberEmail, time.Hour)

	f.expectSignedIn(t, f.signIn(t))

	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM org_members WHERE id = $1 AND status = 'active' AND user_id = $2`, second, user), "the next sign-in picks the new org up")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'member.activate' AND tenant_id = 'org-b' AND target_id = $1`, second.String()))
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'member.activate' AND tenant_id = 'org-a'`), "org-a was activated once, not again")
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1`, user))
}

func TestGoogleLogin_AdminEmailRefused(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	f.google.setIdentity("sub-admin", strings.ToUpper(ownerEmail), true)

	rec := f.signIn(t)

	f.expectRefused(t, rec, "AUTH_NOT_INVITED")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM users WHERE id = $1 AND google_sub IS NULL AND kind = 'platform_admin'`, f.admin), "the admin keeps the password and gets no binding")
	require.Zero(t, f.count(t, `SELECT count(*) FROM sessions`))
	require.Equal(t, "1", f.metricLine(t, metrics.AuthGoogleAdminRefused))
}

func TestGoogleLogin_OnlyDeletedOrgsRefused(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	seedReadyOrg(t, f.pool, "org-gone")
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	f.expectSignedIn(t, f.signIn(t))
	user := f.userID(t, loginMemberEmail)
	_, err := f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = now(), purge_after = now() + interval '1 day' WHERE id = 'org-a'`)
	require.NoError(t, err)

	f.expectRefused(t, f.signIn(t), "AUTH_NOT_INVITED")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1`, user), "no new session while every org is deleted")
	require.Equal(t, "1", f.metricLine(t, metrics.AuthGoogleNoLiveOrg))

	// A new email invited only to a deleted org is not invited anywhere.
	f.google.setIdentity("sub-2", "late@example.test", true)
	f.invite(t, "org-gone", "late@example.test", time.Hour)
	_, err = f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = now(), purge_after = now() + interval '1 day' WHERE id = 'org-gone'`)
	require.NoError(t, err)
	f.expectRefused(t, f.signIn(t), "AUTH_NOT_INVITED")
	require.Zero(t, f.count(t, `SELECT count(*) FROM users WHERE email = 'late@example.test'`))

	// Restoring the org gives the member their access back.
	_, err = f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = NULL, purge_after = NULL WHERE id = 'org-a'`)
	require.NoError(t, err)
	f.google.setIdentity("sub-1", loginMemberEmail, true)
	f.expectSignedIn(t, f.signIn(t))
}

func TestGoogleLogin_NotConfiguredProvidersFalse(t *testing.T) {
	providers := func(f *googleLoginFixture) bool {
		rec := f.get(authcontroller.ProvidersPath)
		require.Equal(t, http.StatusOK, rec.Code)
		var body struct{ Data struct{ Google bool } }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return body.Data.Google
	}
	off := newGoogleLoginFixture(t, googleLoginOptions{notConfigured: true})
	require.False(t, providers(off))
	rec := off.get(authcontroller.GoogleStartPath)
	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, loginWeb+"/login?error=GOOGLE_NOT_CONNECTED", rec.Header().Get("Location"))
	require.Nil(t, cookie(rec, authutil.LoginNonceCookie), "no cookie without a started sign-in")

	on := newGoogleLoginFixture(t, googleLoginOptions{})
	require.True(t, providers(on))
}

func TestGoogleLogin_CallbackIsBehindTheIPLimiter(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{ipMax: 2})
	for range 2 {
		f.expectRefused(t, f.callback("bogus", "", nil), "GOOGLE_OAUTH_FAILED")
	}
	f.expectRefused(t, f.callback("bogus", "", nil), "RATE_LIMITED")
}

func TestGoogleLogin_BadCodeRefusedAndStateSpent(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	state, nonce := f.start(t)
	f.expectRefused(t, f.callback(state, "a-bad-code", nonce), "GOOGLE_OAUTH_FAILED")
	f.expectRefused(t, f.callback(state, loginGoodCode, nonce), "GOOGLE_OAUTH_FAILED")
	// Google's own refusal (the user pressed cancel) arrives without a code.
	state, nonce = f.start(t)
	f.expectRefused(t, f.callback(state, "", nonce), "GOOGLE_OAUTH_FAILED")
	require.Equal(t, "2", f.metricLine(t, metrics.AuthGoogleExchangeFailed), "the bad code and the cancelled sign-in")
	require.Equal(t, "1", f.metricLine(t, metrics.AuthGoogleStateInvalid), "the replay after the bad code")
}

func TestGoogleLogin_LogsCarryNoTokenCodeOrEmail(t *testing.T) {
	f := newGoogleLoginFixture(t, googleLoginOptions{})
	seedReadyOrg(t, f.pool, "org-a")
	f.invite(t, "org-a", loginMemberEmail, time.Hour)
	state, nonce := f.start(t)
	f.expectRefused(t, f.callback(state, "a-bad-code", nonce), "GOOGLE_OAUTH_FAILED")
	f.expectSignedIn(t, f.signIn(t))
	f.google.setIdentity("sub-other", loginMemberEmail, true)
	f.expectRefused(t, f.signIn(t), "AUTH_NOT_INVITED")
	f.google.setIdentity("sub-x", "stranger@example.test", true)
	f.expectRefused(t, f.signIn(t), "AUTH_NOT_INVITED")

	logs := strings.ToLower(f.logs.String())
	require.NotEmpty(t, logs)
	for _, secret := range []string{loginAccessToken, loginGoodCode, "a-bad-code", "example.test", "sub-1", "sub-other", "sub-x", state, nonce.Value, "client-secret", "member name"} {
		require.NotContains(t, logs, strings.ToLower(secret), "the logs must not carry %q", secret)
	}
}
