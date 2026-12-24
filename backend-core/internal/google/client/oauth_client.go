package client

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"golang.org/x/oauth2"
)

const (
	GoogleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	GoogleTokenURL    = "https://oauth2.googleapis.com/token"
	GoogleUserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"
	GoogleRevokeURL   = "https://oauth2.googleapis.com/revoke"
	GoogleDriveScope  = "https://www.googleapis.com/auth/drive.file"
	GoogleEmailScope  = "https://www.googleapis.com/auth/userinfo.email"
)

const (
	authPromptParam       = "prompt"
	promptConsent         = "consent"
	promptSelectAccount   = "select_account"
	errorCodeInvalidGrant = "invalid_grant"
	operationExchange     = "exchange"
	operationRefresh      = "refresh"
	operationUserinfo     = "userinfo"
	operationIdentity     = "identity"
	operationRevoke       = "revoke"
	logOAuthCall          = "google OAuth call"
	logOperation          = "operation"
	formToken             = "token"
	mediaTypeForm         = "application/x-www-form-urlencoded"
)

// GoogleSignInScopes are the OpenID scopes of member sign-in: identity only, no Drive access.
var GoogleSignInScopes = []string{"openid", "email", "profile"}

type OAuthClientConfig struct {
	ClientID, ClientSecret, RedirectURL string
	AuthURL, TokenURL, UserInfoURL      string
	RevokeURL                           string
	// Scopes replaces the Drive scopes; member sign-in sets the OpenID ones.
	Scopes  []string
	Timeout time.Duration
}

type OAuthClient struct {
	cfg  OAuthClientConfig
	http *http.Client
	log  *slog.Logger
}

func NewOAuthClient(cfg OAuthClientConfig, httpClient *http.Client, log *slog.Logger) *OAuthClient {
	bounded := *httpClient
	bounded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &OAuthClient{cfg: cfg, http: &bounded, log: log}
}

func (c *OAuthClient) config() *oauth2.Config {
	scopes := c.cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{GoogleDriveScope, GoogleEmailScope}
	}
	return &oauth2.Config{ClientID: c.cfg.ClientID, ClientSecret: c.cfg.ClientSecret, RedirectURL: c.cfg.RedirectURL, Scopes: scopes, Endpoint: oauth2.Endpoint{AuthURL: c.cfg.AuthURL, TokenURL: c.cfg.TokenURL, AuthStyle: oauth2.AuthStyleInParams}}
}

func (c *OAuthClient) AuthorizationURL(state, verifier string) string {
	return c.config().AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.AccessTypeOffline, oauth2.SetAuthURLParam(authPromptParam, promptConsent))
}

// SignInURL is the authorization URL of member sign-in: PKCE S256 and no offline access, because sign-in keeps no Google token.
func (c *OAuthClient) SignInURL(state, verifier string) string {
	return c.config().AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam(authPromptParam, promptSelectAccount))
}

func (c *OAuthClient) Exchange(ctx context.Context, code, verifier string) (*oauth2.Token, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	token, err := c.config().Exchange(context.WithValue(ctx, oauth2.HTTPClient, c.http), code, oauth2.VerifierOption(verifier))
	token, err = safeToken(token, err, false)
	c.record(ctx, operationExchange, start, err)
	return token, err
}

func (c *OAuthClient) Refresh(ctx context.Context, refreshToken string) (*oauth2.Token, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	token, err := c.config().TokenSource(context.WithValue(ctx, oauth2.HTTPClient, c.http), &oauth2.Token{RefreshToken: refreshToken, Expiry: time.Unix(0, 0)}).Token()
	token, err = safeToken(token, err, true)
	c.record(ctx, operationRefresh, start, err)
	return token, err
}

func safeToken(token *oauth2.Token, err error, refresh bool) (*oauth2.Token, error) {
	if err != nil {
		var retrieve *oauth2.RetrieveError
		if refresh && stderrors.As(err, &retrieve) && retrieve.ErrorCode == errorCodeInvalidGrant {
			return nil, errors.ErrGoogleAuthRequired
		}
		return nil, errors.ErrGoogleOAuthFailed
	}
	if token == nil || token.AccessToken == "" || !strings.EqualFold(token.Type(), httpx.AuthSchemeBearer) || token.Expiry.IsZero() {
		return nil, errors.ErrGoogleOAuthFailed
	}
	return token, nil
}

// userInfo is the part of Google's OpenID userinfo reply that Email and Identity read.
type userInfo struct {
	Sub           string          `json:"sub"`
	Email         string          `json:"email"`
	EmailVerified json.RawMessage `json:"email_verified"`
	Name          string          `json:"name"`
}

// fetchUserInfo asks the userinfo endpoint who owns token. Every failure is ErrGoogleOAuthFailed: the cause is never
// shown to the caller. Callers time and record the call themselves, under their own operation name.
func (c *OAuthClient) fetchUserInfo(ctx context.Context, token string) (userInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.UserInfoURL, nil)
	if err != nil {
		return userInfo{}, errors.ErrGoogleOAuthFailed
	}
	req.Header.Set(httpx.HeaderAuthorization, httpx.AuthSchemeBearer+" "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return userInfo{}, errors.ErrGoogleOAuthFailed
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return userInfo{}, errors.ErrGoogleOAuthFailed
	}
	var body userInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxMetadataBytes)).Decode(&body); err != nil {
		return userInfo{}, errors.ErrGoogleOAuthFailed
	}
	return body, nil
}

func (c *OAuthClient) Email(ctx context.Context, token string) (email string, err error) {
	start := time.Now()
	defer func() { c.record(ctx, operationUserinfo, start, err) }()
	body, err := c.fetchUserInfo(ctx, token)
	if err != nil {
		return "", err
	}
	if body.Email == "" {
		return "", errors.ErrGoogleOAuthFailed
	}
	return body.Email, nil
}

// Identity is what Google's OpenID userinfo says about the signed-in account. Subject never changes for an account,
// while the email can.
type Identity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// Identity reads the userinfo of an access token. A reply without sub or email is a failed authorization.
func (c *OAuthClient) Identity(ctx context.Context, token string) (identity Identity, err error) {
	start := time.Now()
	defer func() { c.record(ctx, operationIdentity, start, err) }()
	body, err := c.fetchUserInfo(ctx, token)
	if err != nil {
		return Identity{}, err
	}
	if body.Sub == "" || body.Email == "" {
		return Identity{}, errors.ErrGoogleOAuthFailed
	}
	// Google sends a bool; older tokens sent the string "true". Anything else is not verified.
	verified := string(body.EmailVerified) == "true" || string(body.EmailVerified) == `"true"`
	return Identity{Subject: body.Sub, Email: body.Email, EmailVerified: verified, Name: body.Name}, nil
}

// Revoke tells Google to forget a token. The token travels in the form body, never the URL, so no access log keeps it.
func (c *OAuthClient) Revoke(ctx context.Context, token string) (err error) {
	start := time.Now()
	defer func() { c.record(ctx, operationRevoke, start, err) }()
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.RevokeURL, strings.NewReader(url.Values{formToken: {token}}.Encode()))
	if err != nil {
		return errors.ErrGoogleOAuthFailed
	}
	req.Header.Set(httpx.HeaderContentType, mediaTypeForm)
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.ErrGoogleOAuthFailed
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return errors.ErrGoogleOAuthFailed
	}
	return nil
}

func (c *OAuthClient) record(ctx context.Context, operation string, start time.Time, err error) {
	if c.log == nil {
		return
	}
	attrs := []any{logOperation, operation, logging.FieldDurationMS, time.Since(start).Milliseconds()}
	if err != nil {
		c.log.WarnContext(ctx, logOAuthCall, append(attrs, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	c.log.InfoContext(ctx, logOAuthCall, attrs...)
}
