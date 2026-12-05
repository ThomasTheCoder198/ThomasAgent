package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/costmask"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

// WidgetRequest is the body of PUT /agents/{agentId}/widget. A missing retentionDays means the configured default on
// create and the stored value on update; a missing or null cap means no cap.
type WidgetRequest struct {
	Enabled            bool     `json:"enabled"`
	AllowedOrigins     []string `json:"allowedOrigins"`
	CitationVisibility string   `json:"citationVisibility"`
	IdentityForm       string   `json:"identityForm"`
	Greeting           string   `json:"greeting"`
	AccentColor        *string  `json:"accentColor"`
	Locale             string   `json:"locale"`
	DailyUSD           *float64 `json:"dailyUsd"`
	VisitorDailyUSD    *float64 `json:"visitorDailyUsd"`
	RetentionDays      *int     `json:"retentionDays"`
}

func (r WidgetRequest) ToInput() model.WidgetInput {
	return model.WidgetInput{Enabled: r.Enabled, AllowedOrigins: r.AllowedOrigins,
		CitationVisibility: model.CitationVisibility(r.CitationVisibility), IdentityForm: model.IdentityForm(r.IdentityForm),
		Greeting: r.Greeting, Locale: r.Locale, AccentColor: r.AccentColor, DailyUSD: r.DailyUSD, VisitorDailyUSD: r.VisitorDailyUSD,
		RetentionDays: r.RetentionDays}
}

type WidgetResponse struct {
	ID                 uuid.UUID `json:"id"`
	AgentID            uuid.UUID `json:"agentId"`
	PublicKey          string    `json:"publicKey"`
	Enabled            bool      `json:"enabled"`
	AllowedOrigins     []string  `json:"allowedOrigins"`
	CitationVisibility string    `json:"citationVisibility"`
	IdentityForm       string    `json:"identityForm"`
	Greeting           string    `json:"greeting"`
	AccentColor        *string   `json:"accentColor"`
	Locale             string    `json:"locale"`
	DailyUSD           *float64  `json:"dailyUsd"`
	VisitorDailyUSD    *float64  `json:"visitorDailyUsd"`
	RetentionDays      int       `json:"retentionDays"`
	EmbedSnippet       string    `json:"embedSnippet"`
	// TodaySpendUSD is what the widget consumed today: omitted for a member without usage.read (RBAC D12). DailyUSD and
	// VisitorDailyUSD are settings and stay visible.
	TodaySpendUSD costmask.Cost `json:"todaySpendUsd,omitzero"`
	CreatedAt     time.Time     `json:"createdAt"`
	UpdatedAt     time.Time     `json:"updatedAt"`
}

func NewWidgetResponse(view model.WidgetView, seeMoney bool) WidgetResponse {
	w := view.Widget
	origins := w.AllowedOrigins
	if origins == nil {
		origins = []string{} // an empty allowlist is [], never null
	}
	return WidgetResponse{ID: w.ID, AgentID: w.AgentID, PublicKey: w.PublicKey, Enabled: w.Enabled, AllowedOrigins: origins,
		CitationVisibility: string(w.CitationVisibility), IdentityForm: string(w.IdentityForm), Greeting: w.Greeting,
		AccentColor: w.AccentColor, Locale: w.Locale, DailyUSD: w.DailyUSD, VisitorDailyUSD: w.VisitorDailyUSD,
		RetentionDays: w.RetentionDays, EmbedSnippet: view.EmbedSnippet, TodaySpendUSD: costmask.Amount(view.TodaySpendUSD, seeMoney),
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}
}

// DeleteWidgetResponse tells the operator what the delete took with it.
type DeleteWidgetResponse struct {
	RemovedConversations int `json:"removedConversations"`
}
