package dto

import (
	"time"

	"github.com/google/uuid"

	appdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// CreateServerRequest is POST /mcp-servers.
type CreateServerRequest struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Transport  string `json:"transport"`
	AuthKind   string `json:"authKind"`
	HeaderName string `json:"headerName"`
}

func (r CreateServerRequest) ToInput() mcpmodel.ServerInput {
	return mcpmodel.ServerInput{Slug: r.Slug, Name: r.Name, URL: r.URL, Transport: mcpx.Transport(r.Transport),
		AuthKind: mcpmodel.AuthKind(r.AuthKind), HeaderName: r.HeaderName}
}

// PatchServerRequest is PATCH /mcp-servers/{id}; an absent field is unchanged. ClearSecret deletes the stored secret.
type PatchServerRequest struct {
	Name        *string `json:"name"`
	URL         *string `json:"url"`
	Transport   *string `json:"transport"`
	AuthKind    *string `json:"authKind"`
	HeaderName  *string `json:"headerName"`
	ClearSecret bool    `json:"clearSecret"`
	// OAuthClientID and OAuthClientSecret set the client of an OAuth server without dynamic registration; the secret is
	// write-only and never echoed.
	OAuthClientID     *string `json:"oauthClientId"`
	OAuthClientSecret *string `json:"oauthClientSecret"`
}

// ToOAuthPatch is the OAuth part of the PATCH, handled by the OAuth service.
func (r PatchServerRequest) ToOAuthPatch() mcpmodel.OAuthClientPatch {
	return mcpmodel.OAuthClientPatch{ClientID: r.OAuthClientID, ClientSecret: r.OAuthClientSecret}
}

// HasServerFields reports whether the PATCH changes anything but the OAuth client.
func (r PatchServerRequest) HasServerFields() bool { return !r.ToPatch().Empty() }

func (r PatchServerRequest) ToPatch() mcpmodel.ServerPatch {
	patch := mcpmodel.ServerPatch{Name: r.Name, URL: r.URL, HeaderName: r.HeaderName, ClearSecret: r.ClearSecret}
	if r.Transport != nil {
		transport := mcpx.Transport(*r.Transport)
		patch.Transport = &transport
	}
	if r.AuthKind != nil {
		kind := mcpmodel.AuthKind(*r.AuthKind)
		patch.AuthKind = &kind
	}
	return patch
}

// SecretRequest is PUT /mcp-servers/{id}/secret; the value is write-only and never echoed.
type SecretRequest struct {
	Value string `json:"value"`
}

// ServerResponse never carries the secret: HasSecret says whether one is stored. Tools is set on the single read only.
type ServerResponse struct {
	ID         uuid.UUID `json:"id"`
	SourceID   uuid.UUID `json:"sourceId"`
	Slug       string    `json:"slug"`
	Name       string    `json:"name"`
	URL        string    `json:"url"`
	Transport  string    `json:"transport"`
	AuthKind   string    `json:"authKind"`
	HeaderName string    `json:"headerName,omitempty"`
	HasSecret  bool      `json:"hasSecret"`
	// OAuthClientID is present for an OAuth server that has a client id; it is public, unlike the secret.
	OAuthClientID string  `json:"oauthClientId,omitempty"`
	Status        string  `json:"status"`
	LastErrorCode string  `json:"lastErrorCode"`
	LastCheckedAt *string `json:"lastCheckedAt"`
	ToolCount     int     `json:"toolCount"`
	// Tools is the stored tool list, empty until the first refresh; absent in lists.
	Tools     *[]appdto.ToolResponse `json:"tools,omitempty"`
	CreatedAt string                 `json:"createdAt"`
	UpdatedAt string                 `json:"updatedAt"`
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func NewServerResponse(s mcpmodel.Server) ServerResponse {
	out := ServerResponse{ID: s.ID, SourceID: s.SourceID, Slug: s.Slug, Name: s.Name, URL: s.URL, Transport: string(s.Transport),
		AuthKind: string(s.AuthKind), HasSecret: s.HasSecret, Status: string(s.Status), LastErrorCode: s.LastErrorCode,
		ToolCount: s.ToolCount, CreatedAt: formatTime(s.CreatedAt), UpdatedAt: formatTime(s.UpdatedAt)}
	if s.AuthKind == mcpmodel.AuthHeader {
		out.HeaderName = s.HeaderName
	}
	if s.AuthKind == mcpmodel.AuthOAuth {
		out.OAuthClientID = s.OAuthClientID
	}
	if s.LastCheckedAt != nil {
		checked := formatTime(*s.LastCheckedAt)
		out.LastCheckedAt = &checked
	}
	return out
}

// NewServerDetailResponse is the single read and the refresh result: the server plus its tools list.
func NewServerDetailResponse(d mcpmodel.ServerDetail) ServerResponse {
	out := NewServerResponse(d.Server)
	tools := make([]appdto.ToolResponse, 0, len(d.Tools))
	for _, tool := range d.Tools {
		tools = append(tools, appdto.NewToolResponse(tool))
	}
	out.Tools = &tools
	return out
}

// TestResponse is the outcome of POST /mcp-servers/{id}/test.
type TestResponse struct {
	OK        bool   `json:"ok"`
	ToolCount int    `json:"toolCount"`
	ErrorCode string `json:"errorCode,omitempty"`
}

func NewTestResponse(r mcpmodel.TestResult) TestResponse {
	return TestResponse{OK: r.OK, ToolCount: r.ToolCount, ErrorCode: r.ErrorCode}
}

// NewServerResponses never returns null for an empty list.
func NewServerResponses(servers []mcpmodel.Server) []ServerResponse {
	out := make([]ServerResponse, 0, len(servers))
	for _, s := range servers {
		out = append(out, NewServerResponse(s))
	}
	return out
}
