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

type OAuthClientConfig struct {
	ClientID, ClientSecret, RedirectURL string
	AuthURL, TokenURL, UserInfoURL      string
	RevokeURL                           string
	Timeout                             time.Duration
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
	return &oauth2.Config{ClientID: c.cfg.ClientID, ClientSecret: c.cfg.ClientSecret, RedirectURL: c.cfg.RedirectURL, Scopes: []string{GoogleDriveScope, GoogleEmailScope}, Endpoint: oauth2.Endpoint{AuthURL: c.cfg.AuthURL, TokenURL: c.cfg.TokenURL, AuthStyle: oauth2.AuthStyleInParams}}
}

func (c *OAuthClient) AuthorizationURL(state, verifier string) string {
	return c.config().AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"))
}

func (c *OAuthClient) Exchange(ctx context.Context, code, verifier string) (*oauth2.Token, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	token, err := c.config().Exchange(context.WithValue(ctx, oauth2.HTTPClient, c.http), code, oauth2.VerifierOption(verifier))
	token, err = safeToken(token, err, false)
	c.record(ctx, "exchange", start, err)
	return token, err
}

func (c *OAuthClient) Refresh(ctx context.Context, refreshToken string) (*oauth2.Token, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	token, err := c.config().TokenSource(context.WithValue(ctx, oauth2.HTTPClient, c.http), &oauth2.Token{RefreshToken: refreshToken, Expiry: time.Unix(0, 0)}).Token()
	token, err = safeToken(token, err, true)
	c.record(ctx, "refresh", start, err)
	return token, err
}

func safeToken(token *oauth2.Token, err error, refresh bool) (*oauth2.Token, error) {
	if err != nil {
		var retrieve *oauth2.RetrieveError
		if refresh && stderrors.As(err, &retrieve) && retrieve.ErrorCode == "invalid_grant" {
			return nil, errors.ErrGoogleAuthRequired
		}
		return nil, errors.ErrGoogleOAuthFailed
	}
	if token == nil || token.AccessToken == "" || !strings.EqualFold(token.Type(), "Bearer") || token.Expiry.IsZero() {
		return nil, errors.ErrGoogleOAuthFailed
	}
	return token, nil
}

func (c *OAuthClient) Email(ctx context.Context, token string) (email string, err error) {
	start := time.Now()
	defer func() { c.record(ctx, "userinfo", start, err) }()
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.UserInfoURL, nil)
	if err != nil {
		return "", errors.ErrGoogleOAuthFailed
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", errors.ErrGoogleOAuthFailed
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", errors.ErrGoogleOAuthFailed
	}
	var body struct {
		Email string `json:"email"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, maxMetadataBytes)).Decode(&body); err != nil || body.Email == "" {
		return "", errors.ErrGoogleOAuthFailed
	}
	return body.Email, nil
}

// Revoke tells Google to forget a token. The token travels in the form body, never the URL, so no access log keeps it.
func (c *OAuthClient) Revoke(ctx context.Context, token string) (err error) {
	start := time.Now()
	defer func() { c.record(ctx, "revoke", start, err) }()
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.RevokeURL, strings.NewReader(url.Values{"token": {token}}.Encode()))
	if err != nil {
		return errors.ErrGoogleOAuthFailed
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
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
	attrs := []any{"operation", operation, logging.FieldDurationMS, time.Since(start).Milliseconds()}
	if err != nil {
		c.log.WarnContext(ctx, "google OAuth call", append(attrs, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	c.log.InfoContext(ctx, "google OAuth call", attrs...)
}
