package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	logEvent      = "app call"
	fieldMethod   = "method"
	fieldStatus   = "status"
	fieldAttempt  = "attempt"
	fieldJTI      = "jti"
	fieldOutcome  = "outcome"
	userAgentName = "thomas-core"
	// idempotencyKeySeparator joins the originating run id and the tool call id before hashing (R12).
	idempotencyKeySeparator = ":"

	detailReason = "reason"
	detailStatus = "status"

	reasonURL                    = "url"
	reasonRedirect               = "redirect"
	reasonTimeout                = "timeout"
	reasonCanceled               = "canceled"
	reasonTransport              = "transport"
	reasonHTTPStatus             = "http_status"
	reasonRetryAfterBeyondWindow = "retry_after_exceeds_deadline"
)

// TokenIssuer is satisfied by *apptoken.Signer; it also returns the jti, which is logged instead of the token.
type TokenIssuer interface {
	Issue(apptoken.Claims) (apptoken.Issued, error)
}

// ToolLogger writes the tool.call line of a call; *calllog.Logger implements it.
type ToolLogger interface {
	Tool(ctx context.Context, call calllog.ToolCall)
}

// AppCall is one tool call. OrgID is checked against the context tenant, never used in its place (rule 11).
type AppCall struct {
	App     appmodel.OfferedAppTool
	Input   json.RawMessage
	OrgID   string
	AgentID uuid.UUID
	Channel chatmodel.Channel
	// VisitorID is the token claim `vid`: the widget visitor, or the MCP key id on the mcp channel.
	VisitorID string
	// IdempotencyKey is sent unchanged on every attempt: see IdempotencyKey.
	IdempotencyKey string
}

// AppResult splits an App's answer: the model reads ModelOutput, the UI part shows UIOutput (R18).
type AppResult struct {
	ModelOutput json.RawMessage
	UIOutput    json.RawMessage
	Attempts    int
	Status      int
}

// Option adjusts an AppClient; tests use it to fake time.
type Option func(*AppClient)

// WithClock replaces the time source (duration of the call), the jitter and the backoff wait. The request deadline
// always comes from the context's real clock.
func WithClock(now func() time.Time, random func() float64, sleep func(context.Context, time.Duration) error) Option {
	return func(c *AppClient) { c.now, c.rand, c.sleep = now, random, sleep }
}

// AppClient performs one App tool call: sign, POST, retry by the safety rules of R12, and split the answer.
type AppClient struct {
	http    *http.Client
	signer  TokenIssuer
	cfg     config.CustomAppConfig
	log     *slog.Logger
	toolLog ToolLogger
	now     func() time.Time
	rand    func() float64
	sleep   func(context.Context, time.Duration) error
}

// NewAppClient takes an http.Client built like cmd/core's newAppHTTPClient: the guarded transport inside Instrument,
// no client timeout (each call's deadline comes from its context) and the guard's redirect refusal.
func NewAppClient(cfg config.CustomAppConfig, httpClient *http.Client, signer TokenIssuer, log *slog.Logger, toolLog ToolLogger, opts ...Option) *AppClient {
	defaults := retry.NewPolicy(config.RetryConfig{})
	c := &AppClient{http: httpClient, signer: signer, cfg: cfg, log: log, toolLog: toolLog, now: time.Now, rand: defaults.Rand, sleep: defaults.Sleep}
	if c.log == nil {
		c.log = slog.New(slog.DiscardHandler)
	}
	if c.toolLog == nil {
		c.toolLog = discardToolLog{}
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

type discardToolLog struct{}

func (discardToolLog) Tool(context.Context, calllog.ToolCall) {}

// GuardConfig is the SSRF policy of App calls. Timeout is the longest a tool may run: it bounds the response headers
// and idle connections, while the connect timeout belongs to the dialer cmd/core passes and every request is bounded by
// its own context deadline.
func GuardConfig(cfg config.CustomAppConfig) outbound.GuardConfig {
	return outbound.GuardConfig{
		Timeout: cfg.MaxTimeout, PrivateAllowlist: cfg.PrivateAllowlist,
		Rejected: errors.ErrAppDestinationRejected, Unavailable: errors.ErrAppUnavailable, TimedOut: errors.ErrDependencyTimeout,
	}
}

// IdempotencyKey is the Idempotency-Key of every attempt of one tool call (R12). The originating run is the parked run
// for an approved call, so the key survives the park.
func IdempotencyKey(originRunID uuid.UUID, toolCallID string) string {
	sum := sha256.Sum256([]byte(originRunID.String() + idempotencyKeySeparator + toolCallID))
	return hex.EncodeToString(sum[:])
}

// request is what stays the same across the attempts of one call.
type request struct {
	orgID, requestID string
	target           *url.URL
}

// callRun records what the log line needs; it is written by the attempt loop only.
type callRun struct {
	attempts int
	status   int
	jti      string
}

// Call returns a catalog error for every failure; no error carries the URL, a header, the token or a body.
func (c *AppClient) Call(ctx context.Context, call AppCall) (AppResult, error) {
	prepared, err := c.prepare(ctx, call)
	if err != nil {
		return AppResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, c.effectiveTimeout(call.App.Tool))
	defer cancel()
	run := &callRun{}
	started := c.now()
	result, err := c.attempts(callCtx, call, prepared, run)
	c.finish(ctx, call, run, c.now().Sub(started), err)
	if err != nil {
		return AppResult{}, err
	}
	result.Attempts = run.attempts
	return result, nil
}

func (c *AppClient) prepare(ctx context.Context, call AppCall) (request, error) {
	orgID, err := tenant.ID(ctx)
	if err != nil {
		return request{}, err
	}
	rid := requestid.FromContext(ctx)
	if !requestid.IsValid(rid) || !httpx.ValidIdempotencyKey(call.IdempotencyKey) || (call.OrgID != "" && call.OrgID != orgID) {
		return request{}, errors.ErrInternalError.WithCause(errors.ErrAppCallInvalid)
	}
	target, err := url.Parse(strings.TrimRight(call.App.BaseURL, "/") + call.App.Tool.Route)
	if err != nil {
		return request{}, errors.ErrAppDestinationRejected.WithDetails(map[string]any{detailReason: reasonURL})
	}
	return request{orgID: orgID, requestID: rid, target: target}, nil
}

// effectiveTimeout is the tool's own timeout, never above the configured ceiling.
func (c *AppClient) effectiveTimeout(def appmodel.ToolDef) time.Duration {
	timeout := time.Duration(def.TimeoutMS) * time.Millisecond
	if timeout <= 0 || timeout > c.cfg.MaxTimeout {
		return c.cfg.MaxTimeout
	}
	return timeout
}

// finish is the boundary: it logs the call once, whatever the outcome.
func (c *AppClient) finish(ctx context.Context, call AppCall, run *callRun, elapsed time.Duration, err error) {
	outcome, level, code := metrics.OutcomeSuccess, slog.LevelInfo, ""
	if err != nil {
		outcome, level, code = metrics.OutcomeError, slog.LevelWarn, string(errors.ToAppError(err).Code)
	}
	attrs := []slog.Attr{
		slog.String(fieldMethod, http.MethodPost), slog.Int(fieldStatus, run.status),
		slog.Int64(logging.FieldDurationMS, elapsed.Milliseconds()), slog.Int(fieldAttempt, run.attempts),
		slog.String(fieldJTI, run.jti), slog.String(fieldOutcome, outcome),
	}
	if code != "" {
		attrs = append(attrs, slog.String(logging.FieldErrorCode, code))
	}
	c.log.LogAttrs(ctx, level, logEvent, attrs...)
	c.toolLog.Tool(ctx, calllog.ToolCall{App: call.App.AppSlug, Tool: call.App.Tool.Name, Duration: elapsed, ErrorCode: code})
}

// newBody is a fresh reader per attempt with GetBody cleared by the caller: net/http then cannot rewind and resend a
// POST on a dropped keep-alive connection, so AppClient is the only retry layer (R12).
func newBody(input json.RawMessage) *bytes.Reader { return bytes.NewReader(input) }
