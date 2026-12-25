package client

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	opExchange = "exchange"
	opRefresh  = "refresh"
	// paramResource is the RFC 8707 resource indicator, sent on the authorization request and the token request.
	paramResource = "resource"
	// tokenTypeBearer is the only token type core sends; scopeField is the token response member that names the scope.
	tokenTypeBearer = "bearer"
	scopeField      = "scope"
)

// OAuthTokenClient builds authorization URLs and trades codes for tokens (OAuth 2.1 authorization code + PKCE S256).
// Every request goes through the guarded client of target "mcp", so the token endpoint obeys the SSRF policy.
type OAuthTokenClient struct {
	http    *http.Client
	timeout time.Duration
	log     *slog.Logger
}

// NewOAuthTokenClient takes the guarded client and the budget of one exchange (CORE_MCP_TOOL_TIMEOUT), for the same
// reason NewOAuthDiscovery bounds its calls. The oauth2 library caps the token response itself.
func NewOAuthTokenClient(httpClient *http.Client, timeout time.Duration, log *slog.Logger) *OAuthTokenClient {
	return &OAuthTokenClient{http: httpClient, timeout: timeout, log: log}
}

// config is the oauth2 view of one authorization server and client. A public client names itself in the form body;
// with a secret the library picks the style the server accepts.
func config(endpointAuth, tokenEndpoint, clientID, clientSecret, redirectURL string, scopes []string) *oauth2.Config {
	style := oauth2.AuthStyleInParams
	if clientSecret != "" {
		style = oauth2.AuthStyleAutoDetect
	}
	return &oauth2.Config{ClientID: clientID, ClientSecret: clientSecret, RedirectURL: redirectURL, Scopes: scopes,
		Endpoint: oauth2.Endpoint{AuthURL: endpointAuth, TokenURL: tokenEndpoint, AuthStyle: style}}
}

// AuthorizationURL is the URL the operator's browser opens. It carries the S256 challenge of the verifier, never the
// verifier itself.
func (c *OAuthTokenClient) AuthorizationURL(req mcpmodel.AuthorizationRequest) string {
	cfg := config(req.AuthorizationEndpoint, "", req.ClientID, "", req.RedirectURL, req.Scopes)
	return cfg.AuthCodeURL(req.State, oauth2.S256ChallengeOption(req.Verifier), oauth2.SetAuthURLParam(paramResource, req.Resource))
}

// Exchange trades the code (with its PKCE verifier) for tokens.
func (c *OAuthTokenClient) Exchange(ctx context.Context, req mcpmodel.TokenExchange) (mcpmodel.OAuthTokenSet, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	set, err := c.exchange(ctx, req)
	c.logCall(ctx, opExchange, time.Since(start), err)
	return set, err
}

func (c *OAuthTokenClient) exchange(ctx context.Context, req mcpmodel.TokenExchange) (mcpmodel.OAuthTokenSet, error) {
	cfg := config("", req.TokenEndpoint, req.ClientID, req.ClientSecret, req.RedirectURL, nil)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.http)
	opts := []oauth2.AuthCodeOption{oauth2.VerifierOption(req.Verifier)}
	if req.Resource != "" {
		opts = append(opts, oauth2.SetAuthURLParam(paramResource, req.Resource))
	}
	token, err := cfg.Exchange(ctx, req.Code, opts...)
	return tokenSet(token, err)
}

// Refresh trades a refresh token for a new access token. A refusal of the grant (revoked, expired, rotated away) is
// ErrMCPOAuthFailed; the caller decides what that means for the server. The RFC 8707 resource is not sent: the server
// keeps the audience the original grant was bound to.
func (c *OAuthTokenClient) Refresh(ctx context.Context, req mcpmodel.TokenRefresh) (mcpmodel.OAuthTokenSet, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	cfg := config("", req.TokenEndpoint, req.ClientID, req.ClientSecret, "", nil)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.http)
	// An expired access token forces the library to take the refresh grant.
	token, err := cfg.TokenSource(ctx, &oauth2.Token{RefreshToken: req.RefreshToken, Expiry: time.Unix(0, 0)}).Token()
	set, err := tokenSet(token, err)
	c.logCall(ctx, opRefresh, time.Since(start), err)
	return set, err
}

// tokenSet turns the library's answer into the set core stores, refusing anything that is not a bearer token.
func tokenSet(token *oauth2.Token, err error) (mcpmodel.OAuthTokenSet, error) {
	if err != nil {
		return mcpmodel.OAuthTokenSet{}, classifyExchange(err)
	}
	if token.AccessToken == "" || !strings.EqualFold(token.Type(), tokenTypeBearer) {
		return mcpmodel.OAuthTokenSet{}, errors.ErrMCPOAuthFailed
	}
	set := mcpmodel.OAuthTokenSet{AccessToken: token.AccessToken, RefreshToken: token.RefreshToken}
	if !token.Expiry.IsZero() {
		expires := token.Expiry.UTC()
		set.ExpiresAt = &expires
	}
	if scope, ok := token.Extra(scopeField).(string); ok {
		set.Scope = scope
	}
	return set, nil
}

// classifyExchange keeps the guard's verdicts and turns every other failure, including the authorization server's own
// error body, into the OAuth failure without its text: that text is the server's, not ours to relay.
func classifyExchange(err error) error {
	var retrieve *oauth2.RetrieveError
	if stderrors.As(err, &retrieve) {
		return errors.ErrMCPOAuthFailed
	}
	return classify(err)
}

func (c *OAuthTokenClient) logCall(ctx context.Context, op string, elapsed time.Duration, err error) {
	logOAuthCall(ctx, c.log, op, elapsed, err)
}

// logOAuthCall writes the boundary line of an OAuth request: the operation, duration and catalog code, never a URL,
// token, code, verifier or client id.
func logOAuthCall(ctx context.Context, log *slog.Logger, op string, elapsed time.Duration, err error, extra ...any) {
	if log == nil {
		return
	}
	attrs := append([]any{logOp, op, logging.FieldDurationMS, elapsed.Milliseconds()}, extra...)
	if err != nil {
		log.WarnContext(ctx, oauthLogMessage, append(attrs, logStatus, statusFailure, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	log.InfoContext(ctx, oauthLogMessage, append(attrs, logStatus, statusOK)...)
}
