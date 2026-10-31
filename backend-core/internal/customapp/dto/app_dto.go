package dto

import (
	"time"

	"github.com/google/uuid"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
)

// UploadAppRequest carries the manifest as text (YAML or JSON): the server parses it, so the browser needs no parser.
type UploadAppRequest struct {
	Manifest string `json:"manifest"`
	Activate bool   `json:"activate"`
}

func (r UploadAppRequest) ToInput() appmodel.UploadInput {
	return appmodel.UploadInput{Manifest: []byte(r.Manifest), Activate: r.Activate}
}

type AppResponse struct {
	ID              uuid.UUID  `json:"id"`
	Slug            string     `json:"slug"`
	Name            string     `json:"name"`
	ActiveVersionID *uuid.UUID `json:"activeVersionId"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

func NewAppResponse(a appmodel.App) AppResponse {
	return AppResponse{ID: a.ID, Slug: a.Slug, Name: a.Name, ActiveVersionID: a.ActiveVersionID, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

// AppSummaryResponse is a list row: the app plus what the list shows of its active version.
type AppSummaryResponse struct {
	AppResponse
	SourceID      uuid.UUID `json:"sourceId"`
	ActiveVersion string    `json:"activeVersion"`
	ToolCount     int       `json:"toolCount"`
}

// NewAppSummaryResponses never returns nil: an empty list is [].
func NewAppSummaryResponses(summaries []appmodel.AppSummary) []AppSummaryResponse {
	out := make([]AppSummaryResponse, 0, len(summaries))
	for _, s := range summaries {
		out = append(out, AppSummaryResponse{AppResponse: NewAppResponse(s.App), SourceID: s.SourceID, ActiveVersion: s.ActiveVersion, ToolCount: s.ToolCount})
	}
	return out
}

type AppVersionResponse struct {
	ID        uuid.UUID `json:"id"`
	Version   string    `json:"version"`
	SHA256    string    `json:"sha256"`
	BaseURL   string    `json:"baseUrl"`
	CreatedAt time.Time `json:"createdAt"`
	Active    bool      `json:"active"`
}

type ToolResponse struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	ModelName   string    `json:"modelName"`
	Description string    `json:"description"`
	Policy      string    `json:"policy"`
	// Public is the operator's switch; ManifestPublic is the author's ceiling (R7).
	Public         bool   `json:"public"`
	ManifestPublic bool   `json:"manifestPublic"`
	ReadOnly       bool   `json:"readOnly"`
	Idempotent     bool   `json:"idempotent"`
	TimeoutMS      int    `json:"timeoutMs"`
	FailureMode    string `json:"failureMode"`
	// InActiveVersion is false for a tool the active version no longer declares: its row stays, it is never offered.
	InActiveVersion bool `json:"inActiveVersion"`
}

func NewToolResponse(v appmodel.ToolView) ToolResponse {
	out := ToolResponse{ID: v.ID, Name: v.Name, ModelName: v.ModelName, Policy: string(v.Policy), Public: v.Public, ManifestPublic: v.ManifestPublic}
	if v.Def != nil {
		out.Description, out.ReadOnly, out.Idempotent = v.Def.Description, v.Def.ReadOnly, v.Def.Idempotent
		out.TimeoutMS, out.FailureMode, out.InActiveVersion = v.Def.TimeoutMS, string(v.Def.FailureMode), true
	}
	return out
}

// AppDetailResponse also names the token audience (R10): the App configures it as the `aud` it accepts, and it is
// the app id.
type AppDetailResponse struct {
	App      AppResponse          `json:"app"`
	Versions []AppVersionResponse `json:"versions"`
	Tools    []ToolResponse       `json:"tools"`
	Audience string               `json:"audience"`
	SourceID uuid.UUID            `json:"sourceId"`
}

func NewAppDetailResponse(d appmodel.AppDetail) AppDetailResponse {
	versions := make([]AppVersionResponse, 0, len(d.Versions))
	for _, v := range d.Versions {
		versions = append(versions, AppVersionResponse{
			ID: v.ID, Version: v.Version, SHA256: v.SHA256, BaseURL: v.BaseURL, CreatedAt: v.CreatedAt,
			Active: d.ActiveVersionID != nil && *d.ActiveVersionID == v.ID,
		})
	}
	tools := make([]ToolResponse, 0, len(d.Tools))
	for _, t := range d.Tools {
		tools = append(tools, NewToolResponse(t))
	}
	return AppDetailResponse{App: NewAppResponse(d.App), Versions: versions, Tools: tools, Audience: d.ID.String(), SourceID: d.SourceID}
}
