package dto

import (
	"time"

	"github.com/google/uuid"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
)

// ToolkitsRequest is PUT /composio. A missing list is refused; an empty one disables every toolkit.
type ToolkitsRequest struct {
	Toolkits []string `json:"toolkits"`
}

// SettingsResponse is GET /composio. It never carries the key: Configured and HasKey report platform key presence. SourceID is absent
// until the org saves toolkits.
type SettingsResponse struct {
	Configured    bool       `json:"configured"`
	HasKey        bool       `json:"hasKey"`
	Toolkits      []string   `json:"toolkits"`
	Status        string     `json:"status"`
	LastErrorCode string     `json:"lastErrorCode"`
	SourceID      *uuid.UUID `json:"sourceId,omitempty"`
	MaxToolkits   int        `json:"maxToolkits"`
	// The stored meta-tools are a paged sub-resource (GET /composio/tools), not part of this response.
}

func NewSettingsResponse(s composiomodel.Settings) SettingsResponse {
	toolkits := s.Toolkits
	if toolkits == nil {
		toolkits = []string{}
	}
	return SettingsResponse{Configured: s.Configured, HasKey: s.HasKey, Toolkits: toolkits, Status: string(s.Status),
		LastErrorCode: s.LastErrorCode, SourceID: s.SourceID, MaxToolkits: s.MaxToolkits}
}

// AccountResponse is one connected account: the toolkit, its status and when it was created, nothing Composio-internal.
type AccountResponse struct {
	Toolkit   string    `json:"toolkit"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

func NewAccountResponses(accounts []composiomodel.Account) []AccountResponse {
	out := make([]AccountResponse, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, AccountResponse{Toolkit: a.Toolkit, Status: a.Status, CreatedAt: a.CreatedAt})
	}
	return out
}

// ToolkitResponse is one catalog entry with the org's state of it. The slug is an opaque id, never typed by a user;
// no Composio account id, URL secret or token is part of it.
type ToolkitResponse struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	LogoURL      string   `json:"logoUrl,omitempty"`
	Description  string   `json:"description"`
	Categories   []string `json:"categories"`
	AuthType     string   `json:"authType"`
	State        string   `json:"state"`
	AccountLabel string   `json:"accountLabel,omitempty"`
}

func NewToolkitResponses(views []composiomodel.ToolkitView) []ToolkitResponse {
	out := make([]ToolkitResponse, 0, len(views))
	for _, v := range views {
		categories := v.Categories
		if categories == nil {
			categories = []string{}
		}
		out = append(out, ToolkitResponse{Slug: v.Slug, Name: v.Name, LogoURL: v.LogoURL, Description: v.Description,
			Categories: categories, AuthType: string(v.AuthType), State: string(v.State), AccountLabel: v.AccountLabel})
	}
	return out
}

// ToolkitStatusResponse is GET /composio/toolkits/{slug}: the live state the UI polls while the user authorizes.
type ToolkitStatusResponse struct {
	State        string `json:"state"`
	AccountLabel string `json:"accountLabel,omitempty"`
}

func NewToolkitStatusResponse(s composiomodel.ToolkitStatus) ToolkitStatusResponse {
	return ToolkitStatusResponse{State: string(s.State), AccountLabel: s.AccountLabel}
}

// ConnectResponse is POST /composio/toolkits/{slug}/connect. Url and ExpiresAt are present when the user must open a
// link; a toolkit that needs no account answers with State "enabled" alone.
type ConnectResponse struct {
	URL       string     `json:"url,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	State     string     `json:"state,omitempty"`
}

func NewConnectResponse(link composiomodel.ConnectLink) ConnectResponse {
	response := ConnectResponse{State: string(link.State)}
	if link.URL != "" {
		response.URL = link.URL
		expires := link.ExpiresAt
		response.ExpiresAt = &expires
	}
	return response
}
