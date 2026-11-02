package client

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// Wire vocabulary of the MCP authorization discovery (RFC 9728, RFC 8414, RFC 7591). The fixed strings are protocol
// meanings, not tunables.
const (
	oauthLogMessage = "mcp oauth"
	opDiscover      = "discover"
	opRegister      = "register"

	headerWWWAuthenticate  = "WWW-Authenticate"
	challengeParamMetadata = "resource_metadata"
	wellKnownPRM           = "/.well-known/oauth-protected-resource"
	wellKnownASMetadata    = "/.well-known/oauth-authorization-server"
	wellKnownOIDC          = "/.well-known/openid-configuration"
	pkceMethodS256         = "S256"

	registerClientName  = "ThomasAgent"
	authMethodNone      = "none"
	grantAuthzCode      = "authorization_code"
	grantRefreshToken   = "refresh_token"
	responseTypeCode    = "code"
	probeProtocolHeader = "2025-11-25"
	probeClientName     = "thomas-core-oauth-probe"
	probeClientVersion  = "1"
	probeRequestID      = 1
	jsonRPCVersion      = "2.0"
	methodInitialize    = "initialize"

	headerAccept      = "Accept"
	headerContentType = "Content-Type"
	mediaJSON         = "application/json"
	mediaEventStream  = "text/event-stream"

	// clientIDMaxBytes mirrors the bound the operator-entered client id has (model.OAuthClientIDMaxBytes).
	clientIDMaxBytes = mcpmodel.OAuthClientIDMaxBytes
)

// OAuthDiscovery learns how to authorize against an MCP server and registers core as a client. Every request goes
// through the guarded client of target "mcp", so the SSRF policy applies to every URL a server names, on any origin.
type OAuthDiscovery struct {
	http     *http.Client
	maxBytes int64
	timeout  time.Duration
	log      *slog.Logger
}

// NewOAuthDiscovery takes the guarded, instrumented client, the response cap (CORE_MCP_MAX_RESPONSE_BYTES) and the
// budget of one discovery or registration (CORE_MCP_TOOL_TIMEOUT). The client has no overall timeout of its own because
// the MCP dialer streams through it, so a server that stalls after its headers is cut off by this budget.
func NewOAuthDiscovery(httpClient *http.Client, maxResponseBytes int64, timeout time.Duration, log *slog.Logger) *OAuthDiscovery {
	return &OAuthDiscovery{http: httpClient, maxBytes: maxResponseBytes, timeout: timeout, log: log}
}

type protectedResourceMetadata struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	ScopesSupported      []string `json:"scopes_supported"`
}

type authServerMetadata struct {
	Issuer                        string   `json:"issuer"`
	AuthorizationEndpoint         string   `json:"authorization_endpoint"`
	TokenEndpoint                 string   `json:"token_endpoint"`
	RegistrationEndpoint          string   `json:"registration_endpoint"`
	ScopesSupported               []string `json:"scopes_supported"`
	CodeChallengeMethodsSupported []string `json:"code_challenge_methods_supported"`
}

// Discover probes the server without credentials. The server must answer 401; its challenge (or the well-known path)
// names the protected resource metadata, which names the authorization server.
func (d *OAuthDiscovery) Discover(ctx context.Context, server mcpmodel.Server) (mcpmodel.OAuthMetadata, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()
	meta, err := d.discover(ctx, server)
	d.logCall(ctx, opDiscover, server.Slug, time.Since(start), err)
	return meta, err
}

func (d *OAuthDiscovery) discover(ctx context.Context, server mcpmodel.Server) (mcpmodel.OAuthMetadata, error) {
	resourceURL, err := url.Parse(server.URL)
	if err != nil || resourceURL.Host == "" {
		return mcpmodel.OAuthMetadata{}, errors.ErrMCPOAuthFailed
	}
	challengeURL, err := d.probe(ctx, server)
	if err != nil {
		return mcpmodel.OAuthMetadata{}, err
	}
	prm, err := d.protectedResource(ctx, server.URL, resourceURL, challengeURL)
	if err != nil {
		return mcpmodel.OAuthMetadata{}, err
	}
	as, err := d.authServer(ctx, prm.AuthorizationServers[0])
	if err != nil {
		return mcpmodel.OAuthMetadata{}, err
	}
	scopes := prm.ScopesSupported
	if len(scopes) == 0 {
		scopes = as.ScopesSupported
	}
	return mcpmodel.OAuthMetadata{Issuer: as.Issuer, AuthorizationEndpoint: as.AuthorizationEndpoint, TokenEndpoint: as.TokenEndpoint,
		RegistrationEndpoint: as.RegistrationEndpoint, Scopes: scopes, Resource: server.URL}, nil
}

// protectedResource reads the RFC 9728 document from the URL the challenge named, or from the well-known paths, and
// checks that it describes this resource and names an authorization server.
func (d *OAuthDiscovery) protectedResource(ctx context.Context, serverURL string, resourceURL *url.URL, challengeURL string) (protectedResourceMetadata, error) {
	candidates := []string{challengeURL}
	if challengeURL == "" {
		candidates = wellKnownResourceURLs(resourceURL)
	}
	var prm protectedResourceMetadata
	if err := d.getFirstJSON(ctx, candidates, &prm); err != nil {
		return prm, err
	}
	// A document for another resource must not steer core's tokens: when it names a resource it must be this one.
	if (prm.Resource != "" && !sameURL(prm.Resource, serverURL)) || len(prm.AuthorizationServers) == 0 {
		return prm, errors.ErrMCPOAuthFailed
	}
	return prm, nil
}

func (d *OAuthDiscovery) authServer(ctx context.Context, issuer string) (authServerMetadata, error) {
	var as authServerMetadata
	if err := d.getFirstJSON(ctx, wellKnownAuthServerURLs(issuer), &as); err != nil {
		return as, err
	}
	return as, validateAuthServer(as, issuer)
}

// probe sends one unauthenticated request shaped like the server's transport and returns the resource_metadata URL of
// its 401 challenge, or "" when the challenge names none. Any other answer means the server does not ask for OAuth.
func (d *OAuthDiscovery) probe(ctx context.Context, server mcpmodel.Server) (string, error) {
	request, err := probeRequest(ctx, server)
	if err != nil {
		return "", errors.ErrMCPOAuthFailed.WithCause(err)
	}
	response, err := d.http.Do(request)
	if err != nil {
		return "", classify(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusUnauthorized {
		return "", errors.ErrMCPOAuthFailed.WithMessage("the server does not ask for authorization")
	}
	return metadataURLOf(response.Header.Values(headerWWWAuthenticate)), nil
}

func probeRequest(ctx context.Context, server mcpmodel.Server) (*http.Request, error) {
	if server.Transport == mcpx.TransportSSE {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, http.NoBody)
		if err == nil {
			request.Header.Set(headerAccept, mediaEventStream)
		}
		return request, err
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": jsonRPCVersion, "id": probeRequestID, "method": methodInitialize, "params": map[string]any{
		"protocolVersion": probeProtocolHeader, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": probeClientName, "version": probeClientVersion}}})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, bytes.NewReader(body))
	if err == nil {
		request.Header.Set(headerContentType, mediaJSON)
		request.Header.Set(headerAccept, mediaJSON+", "+mediaEventStream)
	}
	return request, err
}

func metadataURLOf(headers []string) string {
	challenges, err := oauthex.ParseWWWAuthenticate(headers)
	if err != nil {
		return "" // an unreadable challenge falls back to the well-known path, as RFC 9728 allows
	}
	for _, challenge := range challenges {
		if challenge.Scheme == "bearer" {
			if value := challenge.Params[challengeParamMetadata]; value != "" {
				return value
			}
		}
	}
	return ""
}

// wellKnownResourceURLs follows RFC 9728 §3.1: the well-known segment goes between the host and the resource path, with
// the root as a fallback.
func wellKnownResourceURLs(resource *url.URL) []string {
	origin := resource.Scheme + "://" + resource.Host
	urls := []string{}
	if path := strings.TrimRight(resource.Path, "/"); path != "" {
		urls = append(urls, origin+wellKnownPRM+path)
	}
	return append(urls, origin+wellKnownPRM)
}

// wellKnownAuthServerURLs follows RFC 8414 §3.1 and then the OpenID Connect discovery paths, for issuers that serve only those.
func wellKnownAuthServerURLs(issuer string) []string {
	parsed, err := url.Parse(issuer)
	if err != nil || parsed.Host == "" {
		return nil
	}
	origin := parsed.Scheme + "://" + parsed.Host
	path := strings.TrimRight(parsed.Path, "/")
	return []string{origin + wellKnownASMetadata + path, origin + wellKnownOIDC + path, origin + path + wellKnownOIDC}
}

func validateAuthServer(meta authServerMetadata, issuer string) error {
	if !sameURL(meta.Issuer, issuer) || !httpURL(meta.AuthorizationEndpoint) || !httpURL(meta.TokenEndpoint) {
		return errors.ErrMCPOAuthFailed
	}
	if meta.RegistrationEndpoint != "" && !httpURL(meta.RegistrationEndpoint) {
		return errors.ErrMCPOAuthFailed
	}
	// OAuth 2.1 requires PKCE and the MCP authorization spec asks the server to say it supports S256.
	if !slices.Contains(meta.CodeChallengeMethodsSupported, pkceMethodS256) {
		return errors.ErrMCPOAuthFailed.WithMessage("the authorization server does not support PKCE S256")
	}
	return nil
}

// sameURL compares two URLs ignoring one trailing slash, the tolerance RFC 8414 §3.3 and RFC 9728 clients apply.
func sameURL(a, b string) bool {
	return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/")
}

// httpURL accepts an absolute http(s) URL with a host and no credentials: javascript: or data: URLs never reach a browser.
func httpURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" && parsed.User == nil
}

// getFirstJSON tries the candidates in order and decodes the first that answers 200; a guard refusal stops at once.
func (d *OAuthDiscovery) getFirstJSON(ctx context.Context, candidates []string, out any) error {
	var last error = errors.ErrMCPOAuthFailed
	for _, candidate := range candidates {
		if !httpURL(candidate) {
			continue
		}
		err := d.getJSON(ctx, candidate, out)
		if err == nil {
			return nil
		}
		if stderrors.Is(err, errors.ErrMCPDestinationRejected) || stderrors.Is(err, errors.ErrMCPUnavailable) {
			return err
		}
		last = err
	}
	return last
}

func (d *OAuthDiscovery) getJSON(ctx context.Context, target string, out any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return errors.ErrMCPOAuthFailed.WithCause(err)
	}
	request.Header.Set(headerAccept, mediaJSON)
	return d.doJSON(request, http.StatusOK, out)
}

func (d *OAuthDiscovery) doJSON(request *http.Request, okStatus int, out any) error {
	response, err := d.http.Do(request)
	if err != nil {
		return classify(err)
	}
	defer func() { _ = response.Body.Close() }()
	// RFC 7591 answers 201, but some servers answer a registration with 200.
	acceptable := response.StatusCode == okStatus || (okStatus == http.StatusCreated && response.StatusCode == http.StatusOK)
	if !acceptable {
		return errors.ErrMCPOAuthFailed
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, d.maxBytes+1))
	if err != nil {
		return classify(err)
	}
	if int64(len(raw)) > d.maxBytes {
		return errors.ErrMCPOAuthFailed.WithMessage("metadata response is too large")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.ErrMCPOAuthFailed
	}
	return nil
}

// classify keeps the guard's verdicts (destination refused, unreachable) and turns anything else into the OAuth failure.
func classify(err error) error {
	if stderrors.Is(err, context.DeadlineExceeded) {
		return errors.ErrMCPUnavailable
	}
	for _, kept := range []errors.NamedError{errors.ErrMCPDestinationRejected, errors.ErrMCPUnavailable} {
		if stderrors.Is(err, kept) {
			return kept
		}
	}
	return errors.ErrMCPOAuthFailed
}

type registrationResponse struct {
	ClientID string `json:"client_id"`
}

// Register performs dynamic client registration as a public client (RFC 7591, token_endpoint_auth_method none) and
// returns only the client id: a secret the server volunteers is dropped, because core authenticates with PKCE alone.
func (d *OAuthDiscovery) Register(ctx context.Context, meta mcpmodel.OAuthMetadata, redirectURL string) (string, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()
	clientID, err := d.register(ctx, meta, redirectURL)
	d.logCall(ctx, opRegister, "", time.Since(start), err)
	return clientID, err
}

func (d *OAuthDiscovery) register(ctx context.Context, meta mcpmodel.OAuthMetadata, redirectURL string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"client_name": registerClientName, "redirect_uris": []string{redirectURL}, "token_endpoint_auth_method": authMethodNone,
		"grant_types": []string{grantAuthzCode, grantRefreshToken}, "response_types": []string{responseTypeCode},
	})
	if err != nil {
		return "", errors.ErrMCPOAuthFailed.WithCause(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, meta.RegistrationEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", errors.ErrMCPOAuthFailed.WithCause(err)
	}
	request.Header.Set(headerContentType, mediaJSON)
	request.Header.Set(headerAccept, mediaJSON)
	var registered registrationResponse
	if err := d.doJSON(request, http.StatusCreated, &registered); err != nil {
		return "", err
	}
	if registered.ClientID == "" || len(registered.ClientID) > clientIDMaxBytes {
		return "", errors.ErrMCPOAuthFailed
	}
	return registered.ClientID, nil
}

// logCall writes the boundary line: the operation, the duration and the catalog code, never a URL, token or client id.
func (d *OAuthDiscovery) logCall(ctx context.Context, op, slug string, elapsed time.Duration, err error) {
	if d.log == nil {
		return
	}
	attrs := []any{logOp, op, logging.FieldDurationMS, elapsed.Milliseconds()}
	if slug != "" {
		attrs = append(attrs, logServer, slug)
	}
	if err != nil {
		d.log.WarnContext(ctx, oauthLogMessage, append(attrs, logStatus, statusFailure, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	d.log.InfoContext(ctx, oauthLogMessage, append(attrs, logStatus, statusOK)...)
}
