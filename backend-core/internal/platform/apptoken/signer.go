package apptoken

import (
	"crypto/ed25519"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type Scope string

const toolScopePrefix = "tool:"

// ToolScope is shared by ragx and Custom Apps; only ragx tool calls carry a KB claim.
// The prefix is ragx's TOOL_SCOPE_PREFIX; change both together.
func ToolScope(name string) Scope { return Scope(toolScopePrefix + name) }

const (
	ScopeOrgProvision Scope = "org:provision"
	ScopeKBRead       Scope = "kb:read"
	ScopeKBWrite      Scope = "kb:write"
	// ScopeJobsAdmin covers ragx's /v1/jobs/* routes (dead letters, ingest summary); the token carries no kb claim.
	ScopeJobsAdmin Scope = "jobs:admin"
	// The attachment scopes always travel with the cv claim and never with kb, except ragx's copy-to-kb, which signs
	// ScopeKBWrite with both.
	ScopeAttachmentRead   Scope = "attachment:read"
	ScopeAttachmentWrite  Scope = "attachment:write"
	ScopeAttachmentSearch Scope = "tool:attachment_search"

	TokenType   = "thomas-app+jwt"
	headerType  = "typ"
	headerKeyID = "kid"
)

// Channels a token can carry in `ch`. The widget and mcp channels are public: `vid` is their only identity (the visitor
// id, or the MCP key id as a UUID string).
const (
	ChannelApp    = "app"
	ChannelWidget = "widget"
	ChannelMCP    = "mcp"
)

// Claims are what a caller decides; issuer, times and jti come from the signer.
type Claims struct {
	OrgID           string
	KnowledgeBaseID string
	Scope           Scope
	RequestID       string
	// Audience is a Custom App's id; empty means the configured audience (ragx).
	Audience string
	// Channel is "", ChannelApp, ChannelWidget or ChannelMCP.
	Channel string
	// AgentID is empty or the Agent's UUID.
	AgentID string
	// VisitorID is set exactly when Channel is ChannelWidget or ChannelMCP.
	VisitorID string
	// ConversationID is empty or the conversation's UUID (claim cv). Core sets it from the route or the run, never from
	// a model or a body value.
	ConversationID string
}

// optionalValid reports whether the optional claims are consistent; Issue checks the required ones.
func (c Claims) optionalValid() bool {
	switch c.Channel {
	case "", ChannelApp, ChannelWidget, ChannelMCP:
	default:
		return false
	}
	if (c.VisitorID != "") != (c.Channel == ChannelWidget || c.Channel == ChannelMCP) {
		return false
	}
	if c.AgentID != "" {
		// uuid.Parse also accepts braces, "urn:uuid:" and dash-less forms; the token carries the canonical one only.
		parsed, err := uuid.Parse(c.AgentID)
		if err != nil || parsed.String() != strings.ToLower(c.AgentID) {
			return false
		}
	}
	return canonicalUUIDOrEmpty(c.ConversationID)
}

// canonicalUUIDOrEmpty accepts "" or the lower-case canonical form: uuid.Parse also accepts braces, "urn:uuid:" and
// dash-less forms, and the token carries the canonical one only.
func canonicalUUIDOrEmpty(value string) bool {
	if value == "" {
		return true
	}
	parsed, err := uuid.Parse(value)
	return err == nil && parsed.String() == value
}

// payload keeps the field order of contracts/app-token.json and a single-string aud (jwt.ClaimStrings would
// serialize an array by default), so the encoded payload is byte-identical to the shared vector.
type payload struct {
	Cv  string `json:"cv,omitempty"`
	Iss string `json:"iss"`
	Aud string `json:"aud"`
	Oid string `json:"oid"`
	Kb  string `json:"kb,omitempty"`
	Ch  string `json:"ch,omitempty"`
	Aid string `json:"aid,omitempty"`
	Vid string `json:"vid,omitempty"`
	Scp string `json:"scp"`
	Rid string `json:"rid"`
	Jti string `json:"jti"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

func (p payload) GetExpirationTime() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(time.Unix(p.Exp, 0)), nil
}
func (p payload) GetIssuedAt() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(time.Unix(p.Iat, 0)), nil
}
func (p payload) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }
func (p payload) GetIssuer() (string, error)              { return p.Iss, nil }
func (p payload) GetSubject() (string, error)             { return "", nil }
func (p payload) GetAudience() (jwt.ClaimStrings, error)  { return jwt.ClaimStrings{p.Aud}, nil }

type Signer struct {
	key       ed25519.PrivateKey
	cfg       config.AppConfig
	now       func() time.Time
	newJTI    func() string
	published []PublicKey
}

// NewAppTokenSigner keeps its signature. The previous public keys in cfg are parsed here only to be published; an
// invalid value is the caller's startup error (ParsePreviousPublicKeys), so it publishes none instead of a partial list.
func NewAppTokenSigner(key ed25519.PrivateKey, cfg config.AppConfig, now func() time.Time, newJTI func() string) *Signer {
	previous, _ := ParsePreviousPublicKeys(cfg.PreviousPublicKeys)
	current, _ := key.Public().(ed25519.PublicKey)
	published := make([]PublicKey, 0, len(previous)+1)
	published = append(published, PublicKey{ID: cfg.SigningKeyID, Key: current})
	seen := map[string]bool{cfg.SigningKeyID: true}
	for _, candidate := range previous {
		// The first entry of a kid wins, so the current key is never replaced by a stale entry of the same kid.
		if !seen[candidate.ID] {
			seen[candidate.ID] = true
			published = append(published, candidate)
		}
	}
	return &Signer{key: key, cfg: cfg, now: now, newJTI: newJTI, published: published}
}

// PublicKeys lists the keys a verifier needs: the current one first, then the previous ones in config order. The
// result is a copy; the JWKS and the Tools page read it.
func (s *Signer) PublicKeys() []PublicKey {
	keys := make([]PublicKey, len(s.published))
	for i, published := range s.published {
		keys[i] = PublicKey{ID: published.ID, Key: append(ed25519.PublicKey(nil), published.Key...)}
	}
	return keys
}

// Issued is one signed token and its jti; the jti is logged, the token never is.
type Issued struct {
	Token string
	ID    string
}

func (s *Signer) Sign(c Claims) (string, error) {
	issued, err := s.Issue(c)
	return issued.Token, err
}

// Issue signs c and returns the jti it put in the token, so the caller can log the call without the token.
func (s *Signer) Issue(c Claims) (Issued, error) {
	if c.OrgID == "" || c.OrgID == tenant.PlatformID || c.Scope == "" || !requestid.IsValid(c.RequestID) || !c.optionalValid() {
		return Issued{}, errors.ErrInternalError.WithCause(errors.ErrAppTokenClaimsInvalid)
	}
	issued := s.now().Unix()
	jti := s.newJTI()
	audience := s.cfg.TokenAudience
	if c.Audience != "" {
		audience = c.Audience
	}
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, payload{
		Cv: c.ConversationID, Iss: s.cfg.TokenIssuer, Aud: audience, Oid: c.OrgID, Kb: c.KnowledgeBaseID,
		Ch: c.Channel, Aid: c.AgentID, Vid: c.VisitorID, Scp: string(c.Scope),
		Rid: c.RequestID, Jti: jti, Iat: issued, Exp: issued + int64(s.cfg.TokenTTL/time.Second),
	})
	token.Header[headerType] = TokenType
	token.Header[headerKeyID] = s.cfg.SigningKeyID
	signed, err := token.SignedString(s.key)
	if err != nil {
		return Issued{}, errors.ErrInternalError.WithCause(fmt.Errorf("sign app token: %w", err))
	}
	return Issued{Token: signed, ID: jti}, nil
}
