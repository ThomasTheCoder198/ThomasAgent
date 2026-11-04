package dto

import (
	"encoding/json"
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
	// Source, NeedsReview, Missing and Annotations describe MCP and Composio tools; an App tool leaves them out.
	Source      string          `json:"source,omitempty"`
	NeedsReview bool            `json:"needsReview,omitempty"`
	Missing     bool            `json:"missing,omitempty"`
	Annotations json.RawMessage `json:"annotations,omitempty"`
}

// externalFailureMode is what an MCP or Composio tool reports: a failed call never aborts the run (R9).
const externalFailureMode = "skip"

func NewToolResponse(v appmodel.ToolView) ToolResponse {
	out := ToolResponse{ID: v.ID, Name: v.Name, ModelName: v.ModelName, Policy: string(v.Policy), Public: v.Public, ManifestPublic: v.ManifestPublic}
	if v.Def != nil {
		out.Description, out.ReadOnly, out.Idempotent = v.Def.Description, v.Def.ReadOnly, v.Def.Idempotent
		out.TimeoutMS, out.FailureMode, out.InActiveVersion = v.Def.TimeoutMS, string(v.Def.FailureMode), true
	}
	if v.External != nil {
		fillExternal(&out, v)
	}
	return out
}

// fillExternal reports a tool a server lists. The hints are the server's claims; a tool the last sync did not list is
// not in the active definition, like a dropped App tool.
func fillExternal(out *ToolResponse, v appmodel.ToolView) {
	ext := v.External
	out.Source, out.Description, out.NeedsReview, out.Missing = string(ext.Kind), ext.Description, ext.NeedsReview, ext.Missing
	out.FailureMode, out.InActiveVersion, out.Annotations = externalFailureMode, !ext.Missing, ext.Annotations
	var hints struct {
		ReadOnly   bool `json:"readOnlyHint"`
		Idempotent bool `json:"idempotentHint"`
	}
	if len(ext.Annotations) > 0 && json.Unmarshal(ext.Annotations, &hints) == nil {
		out.ReadOnly, out.Idempotent = hints.ReadOnly, hints.Idempotent
	}
}

// AppDetailResponse also names the token audience (R10): the App configures it as the `aud` it accepts, and it is
// the app id.
type AppDetailResponse struct {
	App      AppResponse `json:"app"`
	Audience string      `json:"audience"`
	SourceID uuid.UUID   `json:"sourceId"`
}

func NewAppDetailResponse(detail appmodel.AppDetail) AppDetailResponse {
	return AppDetailResponse{App: NewAppResponse(detail.App), Audience: detail.ID.String(), SourceID: detail.SourceID}
}
func NewToolResponses(tools []appmodel.ToolView) []ToolResponse {
	result := make([]ToolResponse, 0, len(tools))
	for _, tool := range tools {
		result = append(result, NewToolResponse(tool))
	}
	return result
}
func NewAppVersionResponses(versions []appmodel.AppVersion, active *uuid.UUID) []AppVersionResponse {
	result := make([]AppVersionResponse, 0, len(versions))
	for _, version := range versions {
		result = append(result, AppVersionResponse{ID: version.ID, Version: version.Version, SHA256: version.SHA256, BaseURL: version.BaseURL, CreatedAt: version.CreatedAt, Active: active != nil && *active == version.ID})
	}
	return result
}

// UpdateToolRequest is the PATCH of one tool: a nil field is left as it is, and at least one must be set.
type UpdateToolRequest struct {
	Policy   *string `json:"policy"`
	Public   *bool   `json:"public"`
	Reviewed *bool   `json:"reviewed"`
}

func (r UpdateToolRequest) ToUpdate() appmodel.ToolUpdate {
	update := appmodel.ToolUpdate{Public: r.Public, Reviewed: r.Reviewed}
	if r.Policy != nil {
		policy := appmodel.Policy(*r.Policy)
		update.Policy = &policy
	}
	return update
}

// AgentToolSourcesRequest replaces the Apps enabled for an Agent. A missing sourceIds is refused: only an explicit
// empty list clears the Agent.
type AgentToolSourcesRequest struct {
	SourceIDs []uuid.UUID `json:"sourceIds"`
}

// AgentToolSourcesResponse names the enabled sources and how full the Agent's tool cap is.
type AgentToolSourcesResponse struct {
	SourceIDs []uuid.UUID `json:"sourceIds"`
	ToolCount int         `json:"toolCount"`
	MaxTools  int         `json:"maxTools"`
}

func NewAgentToolSourcesResponse(s appmodel.AgentSources) AgentToolSourcesResponse {
	return AgentToolSourcesResponse{SourceIDs: s.SourceIDs, ToolCount: s.ToolCount, MaxTools: s.MaxTools}
}

// ToolCallResponse is one audited call: metadata only, never the input or the output (R20).
type ToolCallResponse struct {
	ID         uuid.UUID  `json:"id"`
	At         time.Time  `json:"at"`
	Tool       string     `json:"tool"`
	Status     string     `json:"status"`
	ErrorCode  string     `json:"errorCode"`
	Source     string     `json:"source"`
	AppVersion string     `json:"appVersion"`
	ApprovalID string     `json:"approvalId"`
	Channel    string     `json:"channel"`
	DurationMS int64      `json:"durationMs"`
	RunID      *uuid.UUID `json:"runId"`
}

// NewToolCallResponses never returns nil: an empty page is [].
func NewToolCallResponses(rows []appmodel.ToolCallRow) []ToolCallResponse {
	out := make([]ToolCallResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, ToolCallResponse{
			ID: r.ID, At: r.At, Tool: r.Tool, Status: r.Status, ErrorCode: r.ErrorCode, Source: r.Source, AppVersion: r.AppVersion,
			ApprovalID: r.ApprovalID, Channel: r.Channel, DurationMS: r.DurationMS, RunID: r.RunID,
		})
	}
	return out
}
