package dto

import (
	"time"

	"github.com/google/uuid"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	appdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
)

// KeyRequest is PUT /composio/key; the value is write-only and never echoed.
type KeyRequest struct {
	Value string `json:"value"`
}

// ToolkitsRequest is PUT /composio. A missing list is refused; an empty one disables every toolkit.
type ToolkitsRequest struct {
	Toolkits []string `json:"toolkits"`
}

// SettingsResponse is GET /composio. It never carries the key: HasKey says whether one is stored. SourceID is absent
// until the org stores a key.
type SettingsResponse struct {
	Configured    bool       `json:"configured"`
	HasKey        bool       `json:"hasKey"`
	Toolkits      []string   `json:"toolkits"`
	Status        string     `json:"status"`
	LastErrorCode string     `json:"lastErrorCode"`
	SourceID      *uuid.UUID `json:"sourceId,omitempty"`
	// Tools is the stored meta-tool list in the shape the MCP server detail uses; an empty array before the first refresh.
	Tools []appdto.ToolResponse `json:"tools"`
}

func NewSettingsResponse(s composiomodel.Settings) SettingsResponse {
	toolkits := s.Toolkits
	if toolkits == nil {
		toolkits = []string{}
	}
	tools := make([]appdto.ToolResponse, 0, len(s.Tools))
	for _, tool := range s.Tools {
		tools = append(tools, appdto.NewToolResponse(tool))
	}
	return SettingsResponse{Configured: s.Configured, HasKey: s.HasKey, Toolkits: toolkits, Status: string(s.Status),
		LastErrorCode: s.LastErrorCode, SourceID: s.SourceID, Tools: tools}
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
