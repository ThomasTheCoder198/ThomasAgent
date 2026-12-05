package model

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/base62"
)

const (
	// VisitorIDPrefix and VisitorIDRandomLength give the visitor id format `vis_` + 22 base62 characters (R2).
	VisitorIDPrefix       = "vis_"
	VisitorIDRandomLength = 22
	// CredentialBytes is the size of the secret a frame keeps in its own origin's localStorage (R5).
	CredentialBytes = 32

	// IdentityNameMaxRunes and IdentityEmailMaxRunes bound the optional identity form (RFC 5321: 254 for an address).
	IdentityNameMaxRunes  = 100
	IdentityEmailMaxRunes = 254
	FieldName             = "name"
	FieldEmail            = "email"
)

// NewVisitorID draws an id from random (crypto/rand in production).
func NewVisitorID(random io.Reader) (string, error) {
	suffix, err := base62.Random(random, VisitorIDRandomLength)
	if err != nil {
		return "", fmt.Errorf("read random bytes for a visitor id: %w", err)
	}
	return VisitorIDPrefix + suffix, nil
}

// IsVisitorID reports whether s has the id format; it does not say a visitor owns it.
func IsVisitorID(s string) bool {
	random, ok := strings.CutPrefix(s, VisitorIDPrefix)
	if !ok || len(random) != VisitorIDRandomLength {
		return false
	}
	return base62.Is(random)
}

// NewCredential draws the visitor's secret as unpadded base64url.
func NewCredential(random io.Reader) (string, error) {
	raw := make([]byte, CredentialBytes)
	if _, err := io.ReadFull(random, raw); err != nil {
		return "", fmt.Errorf("read random bytes for a visitor credential: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// HashCredential is what the database keeps: the credential is high-entropy, so a plain SHA-256 is enough.
func HashCredential(credential string) []byte {
	sum := sha256.Sum256([]byte(credential))
	return sum[:]
}

// CredentialMatches compares in constant time.
func CredentialMatches(storedHash []byte, credential string) bool {
	return subtle.ConstantTimeCompare(storedHash, HashCredential(credential)) == 1
}

// NormalizeIdentity trims the visitor's name and email and checks them; only the email's syntax is checked (R5).
func NormalizeIdentity(name, email string) (string, string, error) {
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	var bad [][2]string
	if name == "" || utf8.RuneCountInString(name) > IdentityNameMaxRunes {
		bad = append(bad, [2]string{FieldName, errors.FieldCodeInvalid})
	}
	if !validEmail(email) {
		bad = append(bad, [2]string{FieldEmail, errors.FieldCodeInvalid})
	}
	if len(bad) > 0 {
		return "", "", errors.FieldErrors(bad...)
	}
	return name, email, nil
}

// validEmail accepts a bare addr-spec: a display name or a list parses too, so the parsed address must be the input.
func validEmail(email string) bool {
	if email == "" || utf8.RuneCountInString(email) > IdentityEmailMaxRunes {
		return false
	}
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email
}

// HasIdentity reports whether the visitor gave both name and email.
func (v Visitor) HasIdentity() bool { return v.Name != nil && v.Email != nil }

// VisitorClaims is what a verified visitor token says (R6); the chat run takes widget, agent and visitor from here,
// never from a request body.
type VisitorClaims struct {
	TenantID     string
	WidgetID     uuid.UUID
	AgentID      uuid.UUID
	VisitorID    string
	ParentOrigin string
	// SessionID is the page session (claim `sid`); conversations are bound to it.
	SessionID uuid.UUID
}

// PublicConfig is the visitor-visible subset of a widget plus the Agent's display name.
type PublicConfig struct {
	AgentName          string
	Greeting           string
	AccentColor        *string
	Locale             string
	IdentityForm       IdentityForm
	CitationVisibility CitationVisibility
}

// SessionInput is a visitor's request to start or resume a session; ClientIP is resolved by the controller.
type SessionInput struct {
	Key          string
	ClientIP     string
	ParentOrigin string
	VisitorID    string
	Credential   string
	// PageSessionID is the frame's per-load id; uuid.Nil (absent) makes core mint a fresh one.
	PageSessionID uuid.UUID
}

// Session is the answer: Credential is set only for a visitor created by this call.
type Session struct {
	VisitorID        string
	Credential       string
	Token            string
	ExpiresAt        time.Time
	RequiresIdentity bool
}
