package client

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	sessionPath          = "/api/v3.1/tool_router/session"
	connectedAccountPath = "/api/v3/connected_accounts"
	queryUserIDs         = "user_ids"
	queryCursor          = "cursor"
	queryLimit           = "limit"

	// maxResponseBytes bounds any Composio REST answer: a session or an account list is a few KB.
	maxResponseBytes = 1 << 20

	logMessage = "composio call"
	logOp      = "op"
	logStatus  = "status"

	opCreateSession   = "create_session"
	opListAccounts    = "list_connected_accounts"
	statusOK          = "ok"
	statusFailure     = "failure"
	reasonRedirect    = "redirect"
	reasonOrigin      = "mcp_origin"
	reasonBadResponse = "bad_response"
)

// GuardConfig is the SSRF policy of Composio REST calls (R11): the Composio origin is public https, or an exact
// allowlisted host:port in a dev stack; redirects are refused, DNS is checked at call time.
func GuardConfig(cfg config.ComposioConfig, privateAllowlist []string) outbound.GuardConfig {
	return outbound.GuardConfig{Timeout: cfg.Timeout, PrivateAllowlist: privateAllowlist,
		Rejected: errors.ErrComposioRejected, Unavailable: errors.ErrComposioUnavailable, TimedOut: errors.ErrComposioUnavailable}
}

// RESTClient talks to Composio's REST API with the org's API key. It holds no key itself: every call takes it, so a
// rotated or deleted key takes effect on the next call. It never logs the key, the session id or the MCP URL.
type RESTClient struct {
	http    *http.Client
	base    *url.URL
	origins map[string]bool
	timeout time.Duration
	log     *slog.Logger
}

// NewComposioRESTClient takes an HTTP client already wrapped with the SSRF guard and the outbound metrics. The client
// is copied so no redirect is ever followed, whatever the caller's policy (the key must not travel to a redirect target).
func NewComposioRESTClient(httpClient *http.Client, cfg config.ComposioConfig, log *slog.Logger) *RESTClient {
	noRedirect := *httpClient
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	base, _ := url.Parse(cfg.BaseURL) // validated at startup (ComposioConfig.validate)
	origins := map[string]bool{}
	for _, raw := range append([]string{cfg.BaseURL}, cfg.MCPOrigins...) {
		if origin, ok := originOf(raw); ok {
			origins[origin] = true
		}
	}
	return &RESTClient{http: &noRedirect, base: base, origins: origins, timeout: cfg.Timeout, log: log}
}

// Session is what Composio returns for a created Tool Router session.
type Session struct {
	SessionID string
	MCPURL    string
}

type createSessionBody struct {
	UserID   string          `json:"user_id"`
	Toolkits toolkitsEnabled `json:"toolkits"`
	Instant  bool            `json:"instant"`
}

type toolkitsEnabled struct {
	Enable []string `json:"enable"`
}

type createSessionReply struct {
	SessionID string `json:"session_id"`
	MCP       struct {
		URL string `json:"url"`
	} `json:"mcp"`
}

// CreateSession opens a Tool Router session (S3, R12). The MCP URL it returns must have the origin of the REST base or
// of an allowlisted origin (R11); anything else is refused before core would ever send the key there.
func (c *RESTClient) CreateSession(ctx context.Context, apiKey, userID string, toolkits []string) (Session, error) {
	start := time.Now()
	session, err := c.createSession(ctx, apiKey, userID, toolkits)
	c.logCall(ctx, opCreateSession, start, err)
	return session, err
}

func (c *RESTClient) createSession(ctx context.Context, apiKey, userID string, toolkits []string) (Session, error) {
	payload, err := json.Marshal(createSessionBody{UserID: userID, Toolkits: toolkitsEnabled{Enable: toolkits}})
	if err != nil {
		return Session{}, fmt.Errorf("encode composio session request: %w", err)
	}
	body, err := c.do(ctx, http.MethodPost, sessionPath, "", apiKey, payload)
	if err != nil {
		return Session{}, err
	}
	var reply createSessionReply
	if err := json.Unmarshal(body, &reply); err != nil || reply.SessionID == "" {
		return Session{}, errors.ErrComposioRejected.WithDetails(map[string]any{composiomodel.DetailReason: reasonBadResponse})
	}
	if !c.allowedMCPURL(reply.MCP.URL) {
		return Session{}, errors.ErrComposioRejected.WithDetails(map[string]any{composiomodel.DetailReason: reasonOrigin})
	}
	return Session{SessionID: reply.SessionID, MCPURL: reply.MCP.URL}, nil
}

type accountsReply struct {
	Items []struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Alias   string `json:"alias"`
		Toolkit struct {
			Slug string `json:"slug"`
		} `json:"toolkit"`
		// Data is read for its display name only; the tokens next to it are never decoded.
		Data struct {
			DisplayName string `json:"displayName"`
		} `json:"data"`
		CreatedAt time.Time `json:"created_at"`
		// StatusReason and State are read for their shape only: State.Val's keys tell whether credentials exist, and its
		// values stay undecoded raw bytes that are never kept or logged.
		StatusReason string `json:"status_reason"`
		State        struct {
			Val map[string]json.RawMessage `json:"val"`
		} `json:"state"`
	} `json:"items"`
	NextCursor string `json:"next_cursor"`
}

// ListConnectedAccounts lists one page of the accounts connected under userID. Composio pages natively, so its own
// next_cursor is our cursor and our limit is its page size. Only the toolkit, status and creation time are kept:
// Composio's ids and auth configuration never leave this client.
func (c *RESTClient) ListConnectedAccounts(ctx context.Context, apiKey, userID string, params pagination.Params) (pagination.Page[composiomodel.Account], error) {
	start := time.Now()
	page, err := c.listAccounts(ctx, apiKey, userID, params)
	c.logCall(ctx, opListAccounts, start, err)
	return page, err
}

func (c *RESTClient) listAccounts(ctx context.Context, apiKey, userID string, params pagination.Params) (pagination.Page[composiomodel.Account], error) {
	query := url.Values{queryUserIDs: {userID}, queryLimit: {strconv.Itoa(params.Limit)}}
	if params.Cursor != "" {
		query.Set(queryCursor, params.Cursor)
	}
	body, err := c.do(ctx, http.MethodGet, connectedAccountPath, query.Encode(), apiKey, nil)
	if err != nil {
		return pagination.Page[composiomodel.Account]{}, err
	}
	var reply accountsReply
	if err := json.Unmarshal(body, &reply); err != nil {
		return pagination.Page[composiomodel.Account]{}, errors.ErrComposioUnavailable.WithDetails(map[string]any{composiomodel.DetailReason: reasonBadResponse})
	}
	accounts := make([]composiomodel.Account, 0, len(reply.Items))
	for _, item := range reply.Items {
		accounts = append(accounts, composiomodel.Account{ID: item.ID, Toolkit: item.Toolkit.Slug, Status: item.Status,
			Label: firstNonEmpty(item.Alias, item.Data.DisplayName), CreatedAt: item.CreatedAt,
			NeverAuthorized: neverAuthorized(item.StatusReason, item.State.Val)})
	}
	return pagination.Page[composiomodel.Account]{Items: accounts, NextCursor: reply.NextCursor}, nil
}

// do sends one request and returns the body of a 2xx answer. No response text reaches an error: Composio may echo the
// request, and the request carries the key.
func (c *RESTClient) do(ctx context.Context, method, path, query, apiKey string, payload []byte) ([]byte, error) {
	return c.doMapped(ctx, method, path, query, apiKey, payload, statusError)
}

// doMapped is do with the caller's mapping of a non-2xx status, for calls where one status has its own meaning.
func (c *RESTClient) doMapped(ctx context.Context, method, path, query, apiKey string, payload []byte, mapStatus func(int) error) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	target := *c.base
	target.Path, target.RawQuery = strings.TrimSuffix(c.base.Path, "/")+path, query
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build composio request: %w", err)
	}
	req.Header.Set(composiomodel.HeaderAPIKey, apiKey)
	req.Header.Set(httpx.HeaderAccept, httpx.MediaTypeJSON)
	if payload != nil {
		req.Header.Set(httpx.HeaderContentType, httpx.MediaTypeJSON)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, networkError(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= http.StatusMultipleChoices {
		return nil, mapStatus(res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil {
		return nil, errors.ErrComposioUnavailable
	}
	if len(body) > maxResponseBytes {
		return nil, errors.ErrComposioUnavailable.WithDetails(map[string]any{composiomodel.DetailReason: reasonBadResponse})
	}
	return body, nil
}

// networkError keeps a catalog error the SSRF guard already chose and maps everything else (dial, TLS, timeout, reset)
// to COMPOSIO_UNAVAILABLE; the transport error text can name the host, so it is not kept.
func networkError(err error) error {
	var app *errors.AppError
	if stderrors.As(err, &app) {
		return app
	}
	return errors.ErrComposioUnavailable
}

// statusError maps a non-2xx answer: the key or the request is refused (401/403/other 4xx, and a redirect, which is
// never followed) versus Composio being unable to serve now (5xx, 429).
func statusError(status int) error {
	switch {
	case status >= http.StatusMultipleChoices && status < http.StatusBadRequest:
		return errors.ErrComposioRejected.WithDetails(map[string]any{composiomodel.DetailReason: reasonRedirect})
	case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		return errors.ErrComposioUnavailable
	default:
		return errors.ErrComposioRejected
	}
}

// allowedMCPURL reports whether the MCP URL is a plain http(s) URL on an allowed origin (R11).
func (c *RESTClient) allowedMCPURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	origin, ok := originOf(raw)
	return ok && c.origins[origin]
}

// originOf is scheme://host[:port], lower-cased, of an absolute http(s) URL.
func originOf(raw string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || !outbound.IsSupportedScheme(parsed.Scheme) {
		return "", false
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host), true
}

// logCall writes one line per REST call: the operation, outcome and duration only (R17).
func (c *RESTClient) logCall(ctx context.Context, op string, start time.Time, err error) {
	if c.log == nil {
		return
	}
	attrs := []any{logOp, op, logging.FieldDurationMS, time.Since(start).Milliseconds()}
	if err != nil {
		c.log.WarnContext(ctx, logMessage, append(attrs, logStatus, statusFailure, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	c.log.InfoContext(ctx, logMessage, append(attrs, logStatus, statusOK)...)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// Composio words an abandoned link this way and keeps only the link fields in the account state. Both signs are needed:
// a wrong "never authorized" would let core delete a real account, a wrong "authorized" only leaves a dead one listed.
const notCompletedReason = "not completed"

var linkOnlyStateKeys = map[string]bool{"status": true, "redirecturl": true, "callback_url": true, "finalredirecturi": true}

func neverAuthorized(reason string, state map[string]json.RawMessage) bool {
	if !strings.Contains(strings.ToLower(reason), notCompletedReason) {
		return false
	}
	for key := range state {
		if !linkOnlyStateKeys[strings.ToLower(key)] {
			return false
		}
	}
	return true
}
