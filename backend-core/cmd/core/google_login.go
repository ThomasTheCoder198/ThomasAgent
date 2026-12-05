package main

import (
	"net/netip"

	"github.com/redis/go-redis/v9"

	authclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/client"
	authcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/controller"
	authlimiter "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/limiter"
	authloginstate "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/loginstate"
	authservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/service"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// googleLoginOptions turns member sign-in on when the owner configured the shared Google OAuth client and a login
// redirect URL; otherwise /auth/providers answers {google:false} and the routes redirect to the login page with an error.
// It reuses the Drive client's endpoints and HTTP transport with its own redirect URL and the OpenID scopes.
func (rt *coreRuntime) googleLoginOptions(redisClient *redis.Client) []authservice.Option {
	cfg := rt.cfg.Google
	if !cfg.LoginEnabled() {
		return nil
	}
	oauth := googleclient.NewOAuthClient(googleclient.OAuthClientConfig{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURL: cfg.LoginRedirectURL,
		AuthURL: googleclient.GoogleAuthURL, TokenURL: googleclient.GoogleTokenURL, UserInfoURL: googleclient.GoogleUserInfoURL,
		Scopes: googleclient.GoogleSignInScopes, Timeout: cfg.HTTPTimeout}, rt.newGoogleHTTPClient(), rt.log)
	deps := authservice.GoogleLoginDeps{
		Client:   authclient.NewGoogleSignInClient(oauth),
		States:   authloginstate.NewStore(redisClient),
		Members:  func(db postgres.DBTX) authservice.LoginMemberships { return memberrepository.NewMemberRepo(db) },
		Log:      rt.log,
		StateTTL: rt.cfg.Auth.GoogleStateTTL,
	}
	if rt.metrics != nil { // a nil *Metrics inside an interface would panic on the first call
		deps.Recorder = rt.metrics
	}
	return []authservice.Option{authservice.WithGoogleLogin(deps)}
}

// newAuthController wires login, logout, /me and member sign-in; the limiter budgets are shared by the password and
// Google routes.
func (rt *coreRuntime) newAuthController(services ServiceContainer, redisClient *redis.Client, proxyNetworks []netip.Prefix) *authcontroller.AuthController {
	return authcontroller.NewAuthController(authcontroller.AuthControllerParams{
		AuthService:        services.AuthService,
		Limiter:            authlimiter.NewLoginLimiter(redisClient, rt.cfg.Auth, []byte(rt.cfg.Auth.LoginLimiterKey)),
		CookieSecure:       rt.cfg.Auth.CookieSecure,
		TrustedProxyHeader: rt.cfg.Auth.TrustedProxyHeader,
		TrustedProxyCIDRs:  proxyNetworks,
		Logger:             rt.log,
		Memberships:        services.MembershipDirectory,
		PublicWebURL:       rt.cfg.PublicWebURL,
		GoogleStateTTL:     rt.cfg.Auth.GoogleStateTTL,
	})
}
