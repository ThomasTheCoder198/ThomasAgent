package service

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// PathParamAgentID is the request path value that names the Agent a call is addressed to; the listener sets it
	// (r.SetPathValue) from its route before the verifier runs.
	PathParamAgentID = "agentId"

	failureLimitName = "mcp-auth-failures"
	// failureWindow is the fixed window of the per-address failure budget (the configured number is per minute).
	failureWindow = time.Minute
	// noExpiry is the expiration of a key without one; go-sdk wants every verified token to carry an expiration.
	noExpiry = 100 * 365 * 24 * time.Hour

	extraTenant = "tenant"
	extraAgent  = "agent"
	extraKey    = "key"

	// RetryAfterSecondsDetail is the RATE_LIMITED detail that tells a client when to try again.
	RetryAfterSecondsDetail = "retryAfterSeconds"
)

// Caller is the verified principal of an MCP call: the key and the Agent and org it belongs to, all taken from the
// stored key, never from the request.
type Caller struct {
	KeyID    uuid.UUID
	AgentID  uuid.UUID
	TenantID string
	Key      model.Key
}

// CallerFrom reads the Caller Verify put in info; handlers use it instead of reading Extra by string.
func CallerFrom(info *auth.TokenInfo) (Caller, bool) {
	if info == nil {
		return Caller{}, false
	}
	key, ok := info.Extra[extraKey].(model.Key)
	if !ok || key.ID == uuid.Nil {
		return Caller{}, false
	}
	tenantID, _ := info.Extra[extraTenant].(string)
	agentID, _ := info.Extra[extraAgent].(uuid.UUID)
	return Caller{KeyID: key.ID, AgentID: agentID, TenantID: tenantID, Key: key}, true
}

// invalidKeyError is the one error every authentication failure returns: the same text for an unknown, revoked,
// expired, foreign or malformed key, so the response cannot tell a client which it was.
type invalidKeyError struct{}

func (invalidKeyError) Error() string { return string(errors.CodeMCPKeyInvalid) }

// Unwrap lets go-sdk see ErrInvalidToken (401 + WWW-Authenticate) and callers see the catalog error.
func (invalidKeyError) Unwrap() []error {
	return []error{auth.ErrInvalidToken, errors.ErrMCPKeyInvalid}
}

// KeyAuthRepo is the part of repository.KeyRepo authentication needs (rule 2: declared by the consumer).
type KeyAuthRepo interface {
	GetByHash(ctx context.Context, db postgres.DBTX, hash []byte) (model.Key, error)
	TouchLastUsed(ctx context.Context, db postgres.DBTX, keyID uuid.UUID, olderThan time.Time) error
}

// FailureLimiter counts authentication failures per client address: Peek reads without counting, Allow counts.
// ratelimit.RedisLimiter implements it.
type FailureLimiter interface {
	Peek(ctx context.Context, limit ratelimit.Limit, identity string) (ratelimit.Decision, error)
	Allow(ctx context.Context, limit ratelimit.Limit, identity string) (ratelimit.Decision, error)
}

// MCPAuthService verifies the bearer secret of an MCP call.
type MCPAuthService interface {
	// Verify has go-sdk's auth.TokenVerifier signature. A refusal is an error that wraps auth.ErrInvalidToken, except a
	// client address over its failure budget (ErrRateLimited with retryAfterSeconds) and an infrastructure failure,
	// which fail closed with their own error.
	Verify(ctx context.Context, secret string, r *http.Request) (*auth.TokenInfo, error)
}

type MCPAuthServiceParams struct {
	DB       postgres.DBTX
	Keys     KeyAuthRepo
	Agents   AgentReader
	Failures FailureLimiter
	// ClientIP resolves the caller's address (httpx.ClientIPResolver.Resolve).
	ClientIP func(*http.Request) string
	Cfg      config.MCPServerConfig
	Log      *slog.Logger
	Now      func() time.Time
}

type MCPAuthServiceImpl struct{ MCPAuthServiceParams }

func NewMCPAuthService(params MCPAuthServiceParams) MCPAuthService {
	if params.Log == nil {
		params.Log = slog.Default()
	}
	return &MCPAuthServiceImpl{params}
}

func (s *MCPAuthServiceImpl) failureLimit() ratelimit.Limit {
	return ratelimit.Limit{Name: failureLimitName, Max: s.Cfg.AuthFailuresPerIPPerMinute, Window: failureWindow}
}

func (s *MCPAuthServiceImpl) Verify(ctx context.Context, secret string, r *http.Request) (*auth.TokenInfo, error) {
	ip := s.ClientIP(r)
	// A blocked address is refused before any lookup, so guessing keys costs it the budget and nothing else.
	decision, err := s.Failures.Peek(ctx, s.failureLimit(), ip)
	if err != nil {
		return nil, err
	}
	if !decision.Allowed {
		return nil, rateLimited(decision.RetryAfter)
	}
	key, err := s.lookup(ctx, secret, r)
	if err != nil {
		if stderrors.Is(err, auth.ErrInvalidToken) {
			s.countFailure(ctx, ip)
		}
		return nil, err
	}
	s.touch(ctx, key)
	expiration := s.Now().Add(noExpiry)
	if key.ExpiresAt != nil {
		expiration = *key.ExpiresAt
	}
	return TokenInfoFor(key, expiration), nil
}

// TokenInfoFor is the verified-token form of a key; CallerFrom reads it back. Verify returns it, and a test double of
// MCPAuthService can build the same shape.
func TokenInfoFor(key model.Key, expiration time.Time) *auth.TokenInfo {
	return &auth.TokenInfo{UserID: key.ID.String(), Expiration: expiration, Extra: map[string]any{
		extraTenant: key.TenantID, extraAgent: key.AgentID, extraKey: key,
	}}
}

// lookup runs the checks in order and returns invalidKeyError for every refusal; a failure of the store or of the
// Agent lookup is returned as is (the caller answers 500, not a misleading 401).
func (s *MCPAuthServiceImpl) lookup(ctx context.Context, secret string, r *http.Request) (model.Key, error) {
	if !model.IsSecretFormat(secret) {
		return model.Key{}, invalidKeyError{}
	}
	agentID, err := uuid.Parse(r.PathValue(PathParamAgentID))
	if err != nil {
		return model.Key{}, invalidKeyError{}
	}
	key, err := s.Keys.GetByHash(ctx, s.DB, model.HashSecret(secret))
	switch {
	case stderrors.Is(err, errors.ErrMCPKeyNotFound):
		return model.Key{}, invalidKeyError{}
	case err != nil:
		return model.Key{}, errors.Normalize(err)
	}
	if key.Status(s.Now()) != model.KeyActive || key.AgentID != agentID || key.TenantID == tenant.PlatformID {
		return model.Key{}, invalidKeyError{}
	}
	// The key row cascades with its Agent, but revocation is checked per request and so is the Agent: a deleted or
	// moved Agent must end the next call, never reach a run.
	if _, err := s.Agents.Get(tenant.WithID(ctx, key.TenantID), key.AgentID); err != nil {
		if stderrors.Is(err, errors.ErrAgentNotFound) {
			return model.Key{}, invalidKeyError{}
		}
		return model.Key{}, errors.Normalize(err)
	}
	return key, nil
}

func (s *MCPAuthServiceImpl) countFailure(ctx context.Context, ip string) {
	// The caller already gets a 401; a limiter outage here only means this failure is not counted, and the next
	// request's Peek fails closed.
	if _, err := s.Failures.Allow(ctx, s.failureLimit(), ip); err != nil {
		s.Log.WarnContext(ctx, "mcp auth failure counter unavailable", "error", err)
	}
}

// touch records last_used_at at most once per LastUsedResolution; a failure never fails the call.
func (s *MCPAuthServiceImpl) touch(ctx context.Context, key model.Key) {
	now, resolution := s.Now(), s.Cfg.LastUsedResolution
	if key.LastUsedAt != nil && now.Sub(*key.LastUsedAt) < resolution {
		return
	}
	if err := s.Keys.TouchLastUsed(ctx, s.DB, key.ID, now.Add(-resolution)); err != nil {
		s.Log.WarnContext(ctx, "mcp key last_used_at update failed", model.LogFieldKeyID, key.ID.String(), logging.FieldError, err)
	}
}

func rateLimited(retryAfter time.Duration) error {
	seconds := max(int64((retryAfter+time.Second-1)/time.Second), 1)
	return errors.ErrRateLimited.WithDetails(map[string]any{RetryAfterSecondsDetail: seconds})
}
