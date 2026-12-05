package dto

import (
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

// PublicConfigResponse is the visitor-visible subset of a widget: no id, origins, caps or retention.
type PublicConfigResponse struct {
	AgentName          string                   `json:"agentName"`
	Greeting           string                   `json:"greeting"`
	AccentColor        *string                  `json:"accentColor"`
	Locale             string                   `json:"locale"`
	IdentityForm       model.IdentityForm       `json:"identityForm"`
	CitationVisibility model.CitationVisibility `json:"citationVisibility"`
}

func NewPublicConfigResponse(c model.PublicConfig) PublicConfigResponse {
	return PublicConfigResponse{AgentName: c.AgentName, Greeting: c.Greeting, AccentColor: c.AccentColor, Locale: c.Locale,
		IdentityForm: c.IdentityForm, CitationVisibility: c.CitationVisibility}
}

// SessionRequest starts or resumes a visitor session; ParentOrigin is checked against the allowlist.
type SessionRequest struct {
	ParentOrigin string `json:"parentOrigin"`
	VisitorID    string `json:"visitorId"`
	Credential   string `json:"credential"`
	// PageSessionID is optional; a frame cached from before the page-session change omits it.
	PageSessionID string `json:"pageSessionId"`
}

// SessionResponse carries the credential only for a visitor created by the call.
type SessionResponse struct {
	VisitorID        string    `json:"visitorId"`
	Credential       string    `json:"credential,omitempty"`
	Token            string    `json:"token"`
	ExpiresAt        time.Time `json:"expiresAt"`
	RequiresIdentity bool      `json:"requiresIdentity"`
}

func NewSessionResponse(s model.Session) SessionResponse {
	return SessionResponse{VisitorID: s.VisitorID, Credential: s.Credential, Token: s.Token, ExpiresAt: s.ExpiresAt, RequiresIdentity: s.RequiresIdentity}
}

// IdentityRequest is the visitor's optional name and email. The visitor is the token's, never named in the body.
type IdentityRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}
