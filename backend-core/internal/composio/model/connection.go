package model

import (
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// UserIDPrefix starts the Composio user_id of an org (OD-3): the id is derived from the trusted tenant, never taken
// from a client parameter, so each org owns its connected accounts.
const UserIDPrefix = "thomas-org-"

// FieldToolkits names the request field a toolkit error points at.
const FieldToolkits = "toolkits"

// Status is the last known health of the connection's session.
type Status string

const (
	StatusUnknown     Status = "unknown"
	StatusOK          Status = "ok"
	StatusRejected    Status = "rejected"
	StatusUnavailable Status = "unavailable"
)

var toolkitPattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

// HeaderAPIKey carries the platform key, on REST calls and on the session's MCP endpoint.
const HeaderAPIKey = "x-api-key"

// Keys of the AppError details Composio failures carry; the MCP run caller logs the refused link's host and field.
const (
	DetailReason = "reason"
	DetailHost   = "host"
	DetailField  = "field"
)

// ValidToolkitSlug says whether a name has the shape of a toolkit slug, so it may be stored, shown and sent to the model.
func ValidToolkitSlug(name string) bool { return toolkitPattern.MatchString(name) }

// ReplaceToolkits enables a new toolkit list. The stored session was opened for the old one, so it is dropped together
// with what was known about its health.
func (c *Connection) ReplaceToolkits(toolkits []string) {
	c.Toolkits = toolkits
	c.SessionID, c.MCPURL = "", ""
	c.Status, c.LastErrorCode = StatusUnknown, ""
}

// UserID is the Composio user of an org.
func UserID(tenantID string) string { return UserIDPrefix + tenantID }

// Connection is the org's composio_connections row. The platform API key is never stored in this type.
type Connection struct {
	SourceID        uuid.UUID
	Toolkits        []string
	UserID          string
	SessionID       string
	MCPURL          string
	SessionToolkits []string
	Status          Status
	LastErrorCode   string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// HasSession reports whether the stored session serves the toolkits now wanted (R12): a toolkit change or an
// invalidated session (session_id NULL) needs a new one.
func (c Connection) HasSession() bool {
	return c.SessionID != "" && c.MCPURL != "" && slices.Equal(c.SessionToolkits, c.Toolkits)
}

// Session is what the run needs to reach the org's Composio MCP endpoint.
type Session struct {
	ID       string
	MCPURL   string
	Toolkits []string
}

// Settings is the org's Composio state as the Tools page shows it; the key is never part of it.
type Settings struct {
	// Configured reports whether the platform API key is present.
	Configured    bool
	HasKey        bool
	Toolkits      []string
	Status        Status
	LastErrorCode string
	SourceID      *uuid.UUID
	// MaxToolkits is the cap on the org's enabled toolkits, so the page can say "N of M enabled".
	MaxToolkits int
	// Tools are the meta tools the last refresh stored, by name, as the operator's tool list shows them; empty before the
	// first refresh. Their model names are Composio's own (R3).
	Tools []appmodel.ToolView
}

// Account is one connected account of the org's Composio user, as Composio lists it.
type Account struct {
	// ID is Composio's account id; it stays inside core (the disconnect needs it, no client ever sees it).
	ID        string
	Toolkit   string
	Status    string
	Label     string
	CreatedAt time.Time
	// NeverAuthorized marks a sign-in that ended without credentials (Composio turns an abandoned link into EXPIRED).
	// It is not a lapsed account and is never offered for re-auth.
	NeverAuthorized bool
}

// NewSettings builds the Settings of a stored connection.
func NewSettings(c Connection, configured bool) Settings {
	source := c.SourceID
	return Settings{Configured: configured, HasKey: configured, Toolkits: c.Toolkits, Status: c.Status,
		LastErrorCode: c.LastErrorCode, SourceID: &source}
}

// EmptySettings supplies empty org state; the service adds platform configuration.
func EmptySettings() Settings { return Settings{Toolkits: []string{}, Status: StatusUnknown} }

// NormalizeToolkits validates a toolkit list (each `^[a-z0-9_]{1,64}$`, at most max) and drops repeats, keeping order.
func NormalizeToolkits(in []string, max int) ([]string, error) {
	if in == nil {
		return nil, errors.FieldError(FieldToolkits, errors.FieldCodeRequired)
	}
	if len(in) > max {
		return nil, errors.FieldError(FieldToolkits, errors.FieldCodeInvalid)
	}
	out := make([]string, 0, len(in))
	for _, slug := range in {
		if !toolkitPattern.MatchString(slug) {
			return nil, errors.FieldError(FieldToolkits, errors.FieldCodeInvalid)
		}
		if !slices.Contains(out, slug) {
			out = append(out, slug)
		}
	}
	return out, nil
}
