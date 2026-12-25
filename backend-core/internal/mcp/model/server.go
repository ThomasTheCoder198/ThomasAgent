package model

import (
	stderrors "errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

// AuthKind says how core authenticates to an MCP server (R10).
type AuthKind string

const (
	AuthNone   AuthKind = "none"
	AuthHeader AuthKind = "header"
	AuthOAuth  AuthKind = "oauth"
)

// Status is the last known health of a server; it is reset to unknown when the endpoint or credentials change.
type Status string

const (
	StatusUnknown      Status = "unknown"
	StatusOK           Status = "ok"
	StatusUnreachable  Status = "unreachable"
	StatusAuthRequired Status = "auth_required"
	StatusError        Status = "error"
)

// Limits match the CHECK constraints of mcp_servers (migration 20261102000001) and the contract.
const (
	NameMaxRunes       = 80
	HeaderNameMaxBytes = 64
	// SecretMaxBytes bounds a header secret value (contract MCPServerSecret.value maxLength).
	SecretMaxBytes = 4096

	FieldValue = "value"

	FieldSlug       = "slug"
	FieldName       = "name"
	FieldURL        = "url"
	FieldTransport  = "transport"
	FieldAuthKind   = "authKind"
	FieldHeaderName = "headerName"
)

var (
	slugPattern       = regexp.MustCompile(`^[a-z][a-z0-9]{1,19}$`)
	headerNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

	// deniedHeaders are lower-case: a header the transport or the MCP session owns must not carry the secret (R10).
	deniedHeaders = map[string]bool{
		"host": true, "cookie": true, "content-length": true, "transfer-encoding": true, "connection": true, "mcp-session-id": true,
	}
)

// Server is one MCP server of an org. SourceID is its tool_sources row, the id Agents enable. The secret value never
// leaves the vault: HasSecret is all the API shows.
type Server struct {
	ID            uuid.UUID
	SourceID      uuid.UUID
	Slug          string
	Name          string
	URL           string
	Transport     mcpx.Transport
	AuthKind      AuthKind
	HeaderName    string
	SecretID      *uuid.UUID
	HasSecret     bool
	Status        Status
	LastErrorCode string
	LastCheckedAt *time.Time
	ToolCount     int
	// OAuthClientID is the public client id core uses with an OAuth server's authorization server; empty until
	// registration or the operator provides one. Its secret, if any, stays in the vault.
	OAuthClientID string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ServerInput is the body of POST /mcp-servers.
type ServerInput struct {
	Slug       string
	Name       string
	URL        string
	Transport  mcpx.Transport
	AuthKind   AuthKind
	HeaderName string
}

// ServerPatch: a nil field is unchanged. ClearSecret deletes the stored secret; the URL changing alone never does.
type ServerPatch struct {
	Name        *string
	URL         *string
	Transport   *mcpx.Transport
	AuthKind    *AuthKind
	HeaderName  *string
	ClearSecret bool
}

// Empty reports a patch that changes nothing.
func (p ServerPatch) Empty() bool {
	return p.Name == nil && p.URL == nil && p.Transport == nil && p.AuthKind == nil && p.HeaderName == nil && !p.ClearSecret
}

func validTransport(t mcpx.Transport) bool {
	return t == mcpx.TransportStreamableHTTP || t == mcpx.TransportSSE
}

func validAuthKind(k AuthKind) bool { return k == AuthNone || k == AuthHeader || k == AuthOAuth }

// ValidateHeaderName applies the R10 rules: token characters only, bounded, and never a header the transport owns.
func ValidateHeaderName(name string) error {
	if !headerNamePattern.MatchString(name) || len(name) > HeaderNameMaxBytes || deniedHeaders[strings.ToLower(name)] {
		return errors.FieldError(FieldHeaderName, errors.FieldCodeInvalid)
	}
	return nil
}

func validateName(name string) error {
	if name == "" {
		return errors.FieldError(FieldName, errors.FieldCodeRequired)
	}
	if utf8.RuneCountInString(name) > NameMaxRunes {
		return errors.FieldError(FieldName, errors.FieldCodeInvalid)
	}
	return nil
}

// IsServerDown is R8: a server that cannot be reached (connect or initialize failure, 5xx, timeout) or refuses the
// credentials (401, 403) is left out of the rest of the run. A tool's own isError, a bad response and a Stop do not.
func IsServerDown(err error) bool {
	return stderrors.Is(err, errors.ErrMCPUnavailable) || stderrors.Is(err, errors.ErrMCPAuthRequired) ||
		stderrors.Is(err, errors.ErrComposioUnavailable) || stderrors.Is(err, errors.ErrComposioRejected)
}

// ValidateURLShape checks that raw is an absolute http(s) URL with a host. The SSRF policy (https, allowlist, address
// ranges) is the service's, because it needs the configured allowlist.
func ValidateURLShape(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || !parsed.IsAbs() || parsed.Hostname() == "" || !outbound.IsSupportedScheme(parsed.Scheme) {
		return errors.FieldError(FieldURL, errors.FieldCodeInvalid)
	}
	return nil
}

// validateAuth checks the auth kind together with its header name: the table allows a header name exactly when the
// kind is header, so a patch is validated as the merged state, never as the patch alone.
func validateAuth(kind AuthKind, headerName string) error {
	if !validAuthKind(kind) {
		return errors.FieldError(FieldAuthKind, errors.FieldCodeInvalid)
	}
	if kind != AuthHeader {
		if headerName != "" {
			return errors.FieldError(FieldHeaderName, errors.FieldCodeInvalid)
		}
		return nil
	}
	if headerName == "" {
		return errors.FieldError(FieldHeaderName, errors.FieldCodeRequired)
	}
	return ValidateHeaderName(headerName)
}

// NormalizeInput trims the name and validates every field except the URL's destination policy.
func NormalizeInput(in *ServerInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if !slugPattern.MatchString(in.Slug) {
		return errors.FieldError(FieldSlug, errors.FieldCodeInvalid)
	}
	if err := validateName(in.Name); err != nil {
		return err
	}
	if err := ValidateURLShape(in.URL); err != nil {
		return err
	}
	if !validTransport(in.Transport) {
		return errors.FieldError(FieldTransport, errors.FieldCodeInvalid)
	}
	return validateAuth(in.AuthKind, in.HeaderName)
}

// Apply returns the server after the patch and whether the endpoint or credentials changed, which resets its status.
// A header name only makes sense for the header kind, so moving to another kind drops it.
func (s Server) Apply(p ServerPatch) (merged Server, endpointChanged bool, err error) {
	merged, endpointChanged = s.applyFields(p)
	if err = merged.validatePatched(p.URL != nil); err != nil {
		return Server{}, false, err
	}
	if endpointChanged {
		merged.Status, merged.LastErrorCode = StatusUnknown, ""
	}
	return merged, endpointChanged, nil
}

// assign sets *dst from a sent field and reports whether that changed it.
func assign[T comparable](dst *T, sent *T) bool {
	if sent == nil || *sent == *dst {
		return false
	}
	*dst = *sent
	return true
}

func (s Server) applyFields(p ServerPatch) (merged Server, endpointChanged bool) {
	merged = s
	if p.Name != nil {
		merged.Name = strings.TrimSpace(*p.Name)
	}
	endpointChanged = assign(&merged.URL, p.URL)
	endpointChanged = assign(&merged.Transport, p.Transport) || endpointChanged
	if assign(&merged.AuthKind, p.AuthKind) {
		endpointChanged = true
		if merged.AuthKind != AuthHeader {
			merged.HeaderName = ""
		}
	}
	if p.HeaderName != nil {
		// A name sent for a non-header kind is kept so validateAuth refuses it.
		endpointChanged = endpointChanged || (merged.AuthKind == AuthHeader && *p.HeaderName != merged.HeaderName)
		merged.HeaderName = *p.HeaderName
	}
	return merged, endpointChanged
}

func (s Server) validatePatched(urlSent bool) error {
	if err := validateName(s.Name); err != nil {
		return err
	}
	if urlSent {
		if err := ValidateURLShape(s.URL); err != nil {
			return err
		}
	}
	if !validTransport(s.Transport) {
		return errors.FieldError(FieldTransport, errors.FieldCodeInvalid)
	}
	return validateAuth(s.AuthKind, s.HeaderName)
}

// ValidateSecretValue accepts a non-empty header value of at most SecretMaxBytes. Control bytes other than tab are
// refused because the value becomes an HTTP header and a line break would let it inject further headers.
func ValidateSecretValue(value string) error {
	if value == "" {
		return errors.FieldError(FieldValue, errors.FieldCodeRequired)
	}
	if len(value) > SecretMaxBytes {
		return errors.FieldError(FieldValue, errors.FieldCodeInvalid)
	}
	for i := 0; i < len(value); i++ {
		if c := value[i]; (c < ' ' && c != '	') || c == 0x7f {
			return errors.FieldError(FieldValue, errors.FieldCodeInvalid)
		}
	}
	return nil
}
