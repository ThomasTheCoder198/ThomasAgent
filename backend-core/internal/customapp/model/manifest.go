package model

// FailureMode says what a failed App call does to the run (spec §13, R19).
type FailureMode string

const (
	FailureModeSkip  FailureMode = "skip"
	FailureModeAbort FailureMode = "abort"
)

// ToolDef is one manifest tool after defaults. The json tags are the Fingerprint's canonical form.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Route       string         `json:"route"`
	InputSchema map[string]any `json:"inputSchema"`
	TimeoutMS   int            `json:"timeoutMs"`
	FailureMode FailureMode    `json:"failureMode"`
	ReadOnly    bool           `json:"readOnly"`
	Idempotent  bool           `json:"idempotent"`
	Public      bool           `json:"public"`
}

// Manifest is a validated, defaulted App manifest. BaseURL is empty for a manifest without a service (ragx).
// The json tags are the stored form (app_versions.manifest, jsonb): camelCase like the contract, with BaseURL flat.
type Manifest struct {
	SchemaVersion int       `json:"schemaVersion"`
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Version       string    `json:"version"`
	Description   string    `json:"description"`
	BaseURL       string    `json:"baseUrl"`
	Tools         []ToolDef `json:"tools"`
}
