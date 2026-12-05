package service

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

const (
	// VisitorTokenType is the JWT `typ` header: a token minted for another purpose with the same key is refused (R6).
	VisitorTokenType = "thomas-visitor+jwt"
	headerType       = "typ"
)

// VisitorTokens mints and checks the short-lived bearer token of a visitor session (R6). The claim names are `oid`
// (tenant), `wid`, `aid`, `vid` and `po` (the checked parent origin; not `org`, which reads like the org id).
type VisitorTokens interface {
	Issue(claims model.VisitorClaims) (token string, expiresAt time.Time, err error)
	Verify(token string) (model.VisitorClaims, error)
}

type visitorClaimsJWT struct {
	jwt.RegisteredClaims
	TenantID     string `json:"oid"`
	WidgetID     string `json:"wid"`
	AgentID      string `json:"aid"`
	VisitorID    string `json:"vid"`
	ParentOrigin string `json:"po"`
	SessionID    string `json:"sid"`
}

type visitorTokens struct {
	key    []byte
	issuer string
	ttl    time.Duration
	now    func() time.Time
	jti    func() string
	parser *jwt.Parser
}

// NewVisitorTokens signs with CORE_WIDGET_TOKEN_KEY. now and newJTI are injected for tests. A key shorter than the
// configured minimum cannot issue: config validation already refuses it when the widget is enabled.
func NewVisitorTokens(cfg config.WidgetConfig, now func() time.Time, newJTI func() string) VisitorTokens {
	return &visitorTokens{
		key: []byte(cfg.TokenKey), issuer: cfg.TokenIssuer, ttl: cfg.TokenTTL, now: now, jti: newJTI,
		// Leeway is zero by design: the 15 minute lifetime is the whole grace.
		parser: jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(cfg.TokenIssuer),
			jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithLeeway(0), jwt.WithTimeFunc(now)),
	}
}

func (t *visitorTokens) Issue(c model.VisitorClaims) (string, time.Time, error) {
	if len(t.key) < config.MinimumSecretLength {
		return "", time.Time{}, errors.ErrInternalError.WithCause(fmt.Errorf("the widget token key is shorter than %d bytes", config.MinimumSecretLength))
	}
	issued := t.now().UTC()
	expires := issued.Add(t.ttl)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, visitorClaimsJWT{
		RegisteredClaims: jwt.RegisteredClaims{Issuer: t.issuer, IssuedAt: jwt.NewNumericDate(issued), ExpiresAt: jwt.NewNumericDate(expires), ID: t.jti()},
		TenantID:         c.TenantID, WidgetID: c.WidgetID.String(), AgentID: c.AgentID.String(), VisitorID: c.VisitorID, ParentOrigin: c.ParentOrigin, SessionID: c.SessionID.String(),
	})
	token.Header[headerType] = VisitorTokenType
	signed, err := token.SignedString(t.key)
	if err != nil {
		return "", time.Time{}, errors.ErrInternalError.WithCause(fmt.Errorf("sign visitor token: %w", err))
	}
	return signed, expires, nil
}

// Verify answers VISITOR_TOKEN_INVALID for every failure; the cause is kept for the log but never reaches the client.
func (t *visitorTokens) Verify(raw string) (model.VisitorClaims, error) {
	if len(t.key) < config.MinimumSecretLength {
		return model.VisitorClaims{}, errors.ErrVisitorTokenInvalid
	}
	var claims visitorClaimsJWT
	token, err := t.parser.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return t.key, nil })
	if err != nil {
		return model.VisitorClaims{}, errors.ErrVisitorTokenInvalid.WithCause(err)
	}
	if token.Header[headerType] != VisitorTokenType {
		return model.VisitorClaims{}, errors.ErrVisitorTokenInvalid
	}
	return claims.model()
}

// model checks the signed values are well formed; a nil sid is refused, since uuid.Nil means "no session scope".
func (c visitorClaimsJWT) model() (model.VisitorClaims, error) {
	widgetID, widgetErr := uuid.Parse(c.WidgetID)
	agentID, agentErr := uuid.Parse(c.AgentID)
	sessionID, sessionErr := uuid.Parse(c.SessionID)
	if widgetErr != nil || agentErr != nil || sessionErr != nil || sessionID == uuid.Nil || c.TenantID == "" || c.VisitorID == "" || c.ParentOrigin == "" {
		return model.VisitorClaims{}, errors.ErrVisitorTokenInvalid
	}
	return model.VisitorClaims{TenantID: c.TenantID, WidgetID: widgetID, AgentID: agentID, VisitorID: c.VisitorID, ParentOrigin: c.ParentOrigin, SessionID: sessionID}, nil
}
