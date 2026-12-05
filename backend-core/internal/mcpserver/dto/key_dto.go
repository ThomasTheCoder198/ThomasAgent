// Package dto holds the JSON request and response types of the MCP key API.
package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/costmask"
)

// KeyRequest is the body of POST /agents/{agentId}/mcp-keys. A missing or null limit means the platform default (rate)
// or none (cap, expiry).
type KeyRequest struct {
	Name          string     `json:"name"`
	RatePerMinute *int       `json:"ratePerMinute"`
	DailyCapUSD   *float64   `json:"dailyCapUsd"`
	ExpiresAt     *time.Time `json:"expiresAt"`
}

func (r KeyRequest) ToInput() model.KeyInput {
	return model.KeyInput{Name: r.Name, RatePerMinute: r.RatePerMinute, DailyCapUSD: r.DailyCapUSD, ExpiresAt: r.ExpiresAt}
}

// KeyPatchRequest is the body of PATCH /agents/{agentId}/mcp-keys/{keyId}: a field that is absent is kept, a null
// limit is cleared.
type KeyPatchRequest struct {
	Name          *string                   `json:"name"`
	RatePerMinute model.Optional[int]       `json:"ratePerMinute"`
	DailyCapUSD   model.Optional[float64]   `json:"dailyCapUsd"`
	ExpiresAt     model.Optional[time.Time] `json:"expiresAt"`
}

func (r KeyPatchRequest) ToPatch() model.KeyPatch {
	return model.KeyPatch{Name: r.Name, RatePerMinute: r.RatePerMinute, DailyCapUSD: r.DailyCapUSD, ExpiresAt: r.ExpiresAt}
}

// KeyResponse is McpKey. It has no secret and no hash field, so no code path can serialise one.
type KeyResponse struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	KeyPrefix     string     `json:"keyPrefix"`
	Status        string     `json:"status"`
	RatePerMinute *int       `json:"ratePerMinute"`
	DailyCapUSD   *float64   `json:"dailyCapUsd"`
	ExpiresAt     *time.Time `json:"expiresAt"`
	LastUsedAt    *time.Time `json:"lastUsedAt"`
	CallsToday    int        `json:"callsToday"`
	// SpendTodayUSD is what the key consumed today: omitted for a member without usage.read (RBAC D12). DailyCapUSD is a
	// setting and stays visible.
	SpendTodayUSD costmask.Cost `json:"spendTodayUsd,omitzero"`
	CreatedAt     time.Time     `json:"createdAt"`
}

func NewKeyResponse(v model.KeyView, seeMoney bool) KeyResponse {
	k := v.Key
	return KeyResponse{ID: k.ID, Name: k.Name, KeyPrefix: k.Prefix, Status: string(v.Status), RatePerMinute: k.RatePerMinute,
		DailyCapUSD: k.DailyCapUSD, ExpiresAt: k.ExpiresAt, LastUsedAt: k.LastUsedAt, CallsToday: v.CallsToday,
		SpendTodayUSD: costmask.Amount(v.SpendTodayUSD, seeMoney), CreatedAt: k.CreatedAt}
}

// KeyCreatedResponse is McpKeyCreated, the only response that carries a secret.
type KeyCreatedResponse struct {
	Key         KeyResponse `json:"key"`
	Secret      string      `json:"secret"`
	EndpointURL string      `json:"endpointUrl"`
}

func NewKeyCreatedResponse(v model.KeyView, secret, endpointURL string, seeMoney bool) KeyCreatedResponse {
	return KeyCreatedResponse{Key: NewKeyResponse(v, seeMoney), Secret: secret, EndpointURL: endpointURL}
}

// KeyListResponse is McpKeyList; the page cursor travels in meta.page.
type KeyListResponse struct {
	Items         []KeyResponse `json:"items"`
	EndpointURL   string        `json:"endpointUrl"`
	ServerEnabled bool          `json:"serverEnabled"`
}

func NewKeyListResponse(items []model.KeyView, endpointURL string, serverEnabled, seeMoney bool) KeyListResponse {
	out := make([]KeyResponse, 0, len(items))
	for _, v := range items {
		out = append(out, NewKeyResponse(v, seeMoney))
	}
	return KeyListResponse{Items: out, EndpointURL: endpointURL, ServerEnabled: serverEnabled}
}
