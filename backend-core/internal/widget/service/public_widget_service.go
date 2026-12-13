package service

import (
	"context"
	stderrors "errors"
	"io"
	"log/slog"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

const (
	// LimitSessionPerIP names the per-IP session budget (R8); it is also the `limit` label of core_widget_rate_limited_total.
	LimitSessionPerIP = "session_ip"
	limitWindowMinute = time.Minute
	// RetryAfterSecondsDetail is the 429 detail the controller turns into the Retry-After header.
	RetryAfterSecondsDetail = "retryAfterSeconds"

	// Outcomes of core_widget_sessions_total.
	SessionCreated  = "created"
	SessionResumed  = "resumed"
	SessionRejected = "rejected"

	logSessionMessage = "widget session"
	logFieldWidgetID  = "widget_id"
)

// PublicMetrics counts the public routes' events (R16); metrics.Metrics implements it.
type PublicMetrics interface {
	ObserveWidgetSession(outcome string)
	ObserveWidgetRateLimited(limit string)
}

// VisitorSelfEraser deletes the visitor the token names (R13, actor visitor); VisitorService implements it.
type VisitorSelfEraser interface {
	EraseSelf(ctx context.Context, widgetID uuid.UUID, visitorID string) error
}

// PublicWidgetService is the visitor-facing side of the widget registry. SetIdentity and EraseSelf act on the visitor a
// verified token names.
type PublicWidgetService interface {
	FrameWidget(ctx context.Context, key string) (model.Widget, error)
	Config(ctx context.Context, key string) (model.PublicConfig, error)
	CreateSession(ctx context.Context, in model.SessionInput) (model.Session, error)
	// Authenticate verifies the token and that its widget still owns key and is enabled (R6).
	Authenticate(ctx context.Context, key, token string) (model.VisitorClaims, error)
	SetIdentity(ctx context.Context, claims model.VisitorClaims, name, email string) error
	EraseSelf(ctx context.Context, claims model.VisitorClaims) error
}

type PublicWidgetServiceParams struct {
	DB       postgres.DBTX
	Tx       TxRunner
	Widgets  repository.WidgetRepo
	Visitors repository.VisitorRepo
	Agents   AgentReader
	Tokens   VisitorTokens
	Limiter  ratelimit.Limiter
	Eraser   VisitorSelfEraser
	Metrics  PublicMetrics
	Cfg      config.WidgetConfig
	Random   io.Reader
	Now      func() time.Time
	Log      *slog.Logger
}

type PublicWidgetServiceImpl struct{ PublicWidgetServiceParams }

func NewPublicWidgetService(p PublicWidgetServiceParams) PublicWidgetService {
	return &PublicWidgetServiceImpl{p}
}

// widget resolves a key to an enabled widget. Unknown key, disabled widget and deleted Agent look the same (R4).
func (s *PublicWidgetServiceImpl) widget(ctx context.Context, key string) (model.Widget, error) {
	if !model.IsPublicKey(key) {
		return model.Widget{}, errors.ErrWidgetNotFound
	}
	w, err := s.Widgets.GetByKey(ctx, s.DB, key)
	if err != nil {
		return model.Widget{}, errors.Normalize(err)
	}
	model.RecordRequestWidget(ctx, w.ID)
	if !w.Enabled {
		return model.Widget{}, errors.ErrWidgetNotFound
	}
	return w, nil
}

// FrameWidget shares the enabled/current-key lookup with the public API. The
// controller needs the stored allowlist to emit CSP even when the parent is refused.
func (s *PublicWidgetServiceImpl) FrameWidget(ctx context.Context, key string) (model.Widget, error) {
	return s.widget(ctx, key)
}

func (s *PublicWidgetServiceImpl) Config(ctx context.Context, key string) (model.PublicConfig, error) {
	w, err := s.widget(ctx, key)
	if err != nil {
		return model.PublicConfig{}, err
	}
	agent, err := s.Agents.Get(tenant.WithID(ctx, w.TenantID), w.AgentID)
	if stderrors.Is(err, errors.ErrAgentNotFound) {
		return model.PublicConfig{}, errors.ErrWidgetNotFound
	}
	if err != nil {
		return model.PublicConfig{}, errors.Normalize(err)
	}
	return model.PublicConfig{AgentName: agent.Name, Greeting: w.Greeting, AccentColor: w.AccentColor, Locale: w.Locale,
		IdentityForm: w.IdentityForm, CitationVisibility: w.CitationVisibility}, nil
}

func (s *PublicWidgetServiceImpl) CreateSession(ctx context.Context, in model.SessionInput) (model.Session, error) {
	session, w, err := s.createSession(ctx, in)
	outcome := SessionRejected
	if err == nil {
		outcome = SessionCreated
		if session.Credential == "" {
			outcome = SessionResumed
		}
	}
	s.Metrics.ObserveWidgetSession(outcome)
	if s.Log != nil && err == nil {
		s.Log.InfoContext(ctx, logSessionMessage, logFieldWidgetID, w.ID.String(), logging.FieldOutcome, outcome)
	}
	return session, err
}

func (s *PublicWidgetServiceImpl) createSession(ctx context.Context, in model.SessionInput) (model.Session, model.Widget, error) {
	// The budget is spent before the key is looked up, so probing unknown keys costs the caller's IP too.
	if err := s.limitSession(ctx, in.ClientIP); err != nil {
		return model.Session{}, model.Widget{}, err
	}
	w, err := s.widget(ctx, in.Key)
	if err != nil {
		return model.Session{}, model.Widget{}, err
	}
	origin, err := model.NormalizeOrigin(in.ParentOrigin, s.Cfg.DevHTTPHosts)
	if err != nil || !slices.Contains(w.AllowedOrigins, origin) {
		return model.Session{}, w, errors.ErrWidgetOriginNotAllowed
	}
	ctx = tenant.WithID(ctx, w.TenantID)
	visitor, credential, err := s.visitor(ctx, w, in)
	if err != nil {
		return model.Session{}, w, err
	}
	// A frame cached from before the page-session change sends none; it gets a fresh session and starts blank.
	sessionID := in.PageSessionID
	if sessionID == uuid.Nil {
		sessionID = uuid.New()
	}
	token, expires, err := s.Tokens.Issue(model.VisitorClaims{TenantID: w.TenantID, WidgetID: w.ID, AgentID: w.AgentID, VisitorID: visitor.ID, ParentOrigin: origin, SessionID: sessionID})
	if err != nil {
		return model.Session{}, w, err
	}
	return model.Session{VisitorID: visitor.ID, Credential: credential, Token: token, ExpiresAt: expires,
		RequiresIdentity: w.IdentityForm == model.IdentityRequired && !visitor.HasIdentity()}, w, nil
}

func (s *PublicWidgetServiceImpl) limitSession(ctx context.Context, ip string) error {
	return spendLimit(ctx, s.Limiter, s.Metrics, ratelimit.Limit{Name: LimitSessionPerIP, Max: s.Cfg.SessionPerIPPerMinute, Window: limitWindowMinute}, ip)
}

// spendLimit takes one hit of limit for identity, or refuses with RATE_LIMITED and how long to wait (R8). The refusal
// counts in core_widget_rate_limited_total by the limit's name.
func spendLimit(ctx context.Context, limiter ratelimit.Limiter, metrics PublicMetrics, limit ratelimit.Limit, identity string) error {
	decision, err := limiter.Allow(ctx, limit, identity)
	if err != nil {
		// An unavailable counter cannot grant a fresh budget. Use the whole window as the conservative retry delay.
		decision = ratelimit.Decision{RetryAfter: limit.Window}
	}
	if decision.Allowed {
		return nil
	}
	metrics.ObserveWidgetRateLimited(limit.Name)
	seconds := max(int64(math.Ceil(decision.RetryAfter.Seconds())), 1)
	return errors.ErrRateLimited.WithDetails(map[string]any{RetryAfterSecondsDetail: seconds})
}

// visitor resumes the visitor named by a matching id and credential, or creates one when neither was sent. One of the
// two alone, or a wrong pair, is VISITOR_TOKEN_INVALID: the frame then drops its stored pair and starts over (R5).
func (s *PublicWidgetServiceImpl) visitor(ctx context.Context, w model.Widget, in model.SessionInput) (model.Visitor, string, error) {
	if in.VisitorID == "" && in.Credential == "" {
		return s.createVisitor(ctx, w)
	}
	if !model.IsVisitorID(in.VisitorID) || in.Credential == "" {
		return model.Visitor{}, "", errors.ErrVisitorTokenInvalid
	}
	var resumed model.Visitor
	err := s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		// The row lock serializes a refresh with an erase of the same visitor.
		visitor, hash, err := s.Visitors.GetWithCredential(ctx, tx, w.ID, in.VisitorID, true)
		if stderrors.Is(err, errors.ErrVisitorNotFound) || (err == nil && !model.CredentialMatches(hash, in.Credential)) {
			return errors.ErrVisitorTokenInvalid
		}
		if err != nil {
			return err
		}
		resumed = visitor
		return s.Visitors.Touch(ctx, tx, w.ID, visitor.ID)
	})
	return resumed, "", errors.Normalize(err)
}

func (s *PublicWidgetServiceImpl) createVisitor(ctx context.Context, w model.Widget) (model.Visitor, string, error) {
	id, err := model.NewVisitorID(s.Random)
	if err != nil {
		return model.Visitor{}, "", errors.ErrInternalError.WithCause(err)
	}
	credential, err := model.NewCredential(s.Random)
	if err != nil {
		return model.Visitor{}, "", errors.ErrInternalError.WithCause(err)
	}
	visitor, err := s.Visitors.Insert(ctx, s.DB, model.Visitor{ID: id, TenantID: w.TenantID, WidgetID: w.ID}, model.HashCredential(credential))
	return visitor, credential, errors.Normalize(err)
}

func (s *PublicWidgetServiceImpl) Authenticate(ctx context.Context, key, token string) (model.VisitorClaims, error) {
	claims, err := s.Tokens.Verify(token)
	if err != nil {
		return model.VisitorClaims{}, err
	}
	w, err := s.Widgets.GetByKey(ctx, s.DB, key)
	if stderrors.Is(err, errors.ErrWidgetNotFound) {
		return model.VisitorClaims{}, errors.ErrVisitorTokenInvalid
	}
	if err != nil {
		return model.VisitorClaims{}, errors.Normalize(err)
	}
	model.RecordRequestWidget(ctx, w.ID)
	if !w.Enabled || w.ID != claims.WidgetID || w.AgentID != claims.AgentID || w.TenantID != claims.TenantID {
		return model.VisitorClaims{}, errors.ErrVisitorTokenInvalid
	}
	return claims, nil
}

func (s *PublicWidgetServiceImpl) SetIdentity(ctx context.Context, c model.VisitorClaims, name, email string) error {
	name, email, err := model.NormalizeIdentity(name, email)
	if err != nil {
		return err
	}
	return errors.Normalize(s.Visitors.SetIdentity(tenant.WithID(ctx, c.TenantID), s.DB, c.WidgetID, c.VisitorID, name, email))
}

func (s *PublicWidgetServiceImpl) EraseSelf(ctx context.Context, c model.VisitorClaims) error {
	return errors.Normalize(s.Eraser.EraseSelf(tenant.WithID(ctx, c.TenantID), c.WidgetID, c.VisitorID))
}
