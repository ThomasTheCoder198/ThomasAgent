package model

import (
	"time"

	"github.com/google/uuid"
)

// App is an org's Custom App. SourceID is its tool_sources row, the id Agents enable (R17).
type App struct {
	ID              uuid.UUID
	Slug            string
	Name            string
	ActiveVersionID *uuid.UUID
	SourceID        uuid.UUID
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// AppVersion is one immutable uploaded manifest (R15). Lists of versions leave Manifest empty.
type AppVersion struct {
	ID        uuid.UUID
	AppID     uuid.UUID
	Version   string
	SHA256    string
	BaseURL   string
	Manifest  Manifest
	CreatedAt time.Time
}

// Tool is the operator's row for one manifest tool; it survives versions so its policy is remembered (R16).
type Tool struct {
	ID          uuid.UUID
	SourceID    uuid.UUID
	Name        string
	Policy      Policy
	Public      bool
	Fingerprint string
	// Kind is the source kind of the tool_sources row that owns the tool; App tools never need review or go missing.
	Kind SourceKind
	// NeedsReview is set by a sync that found the server changed the tool's definition (R6); the tool is not offered
	// until the operator confirms it.
	NeedsReview bool
	// Missing marks an MCP/Composio tool the last sync no longer listed: the row (and the operator's choices) stay.
	Missing bool
}

// AppSummary is a list row.
type AppSummary struct {
	App
	ActiveVersion string
	ToolCount     int
}

// ToolView is a Tool joined with its definition in the active version.
type ToolView struct {
	Tool
	// Def is nil when the tool is absent from the active version: the row stays, but it is never offered.
	Def            *ToolDef
	ModelName      string
	ManifestPublic bool
	// External is the stored definition of an MCP or Composio tool, which has no manifest Def.
	External *ExternalToolRow
}

// AppDetail is an App with its versions (newest first) and tools.
type AppDetail struct {
	App
	Versions []AppVersion
	Tools    []ToolView
}

// ActiveVersion is the version the App runs, or the zero value when none is active.
func (d AppDetail) ActiveVersion() AppVersion {
	if d.ActiveVersionID == nil {
		return AppVersion{}
	}
	for _, v := range d.Versions {
		if v.ID == *d.ActiveVersionID {
			return v
		}
	}
	return AppVersion{}
}

// UploadInput is a manifest as written (YAML or JSON text); Activate asks to run it even when it is not the first.
type UploadInput struct {
	Manifest []byte
	Activate bool
}

// UploadResult says whether the upload stored a new version (Created) or repeated an existing one.
type UploadResult struct {
	App     AppDetail
	Version AppVersion
	Created bool
}
