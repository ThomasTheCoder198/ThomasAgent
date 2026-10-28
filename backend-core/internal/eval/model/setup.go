package model

import "github.com/google/uuid"

// SetupState is the resume state per resource and per document (brief "Setup").
type SetupState string

const (
	SetupAbsent  SetupState = "absent"
	SetupCreated SetupState = "created"
	SetupReady   SetupState = "ready"
	SetupFailed  SetupState = "failed"
)

// The stable lookup keys of the eval resources (R8): found by name on a rerun, never recreated.
const (
	OrgName         = "m6-eval"
	KBNamePrefix    = "m6-eval-kb-"
	AgentNamePrefix = "m6-eval-agent-"
)

// Document is one manifest entry to upload. A file is identified by the sha256 of its bytes, never by name.
type Document struct {
	File   string
	SHA256 string
	Pages  int
	Path   string
}

// SetupInput: Variant names the KB and the Agent (`baseline`, `6.3-2-after`, ...). ExternalParsing is the org's
// setting when setup has to create it; an existing org keeps its own.
type SetupInput struct {
	Variant         string
	Documents       []Document
	ExternalParsing bool
}

// KB is a ragx Knowledge Base as setup needs it: found by name.
type KB struct {
	ID   uuid.UUID
	Name string
}

// KBFile is a file of a KB: found by the sha256 of its bytes, never by name. Status is ragx's KbFileStatus.
type KBFile struct {
	ID     uuid.UUID
	Name   string
	SHA256 string
	Status string
}

// ragx file statuses setup tells apart: searchable ones are ready (ragx's SEARCHABLE_STATUSES), failed is final and
// every other status is still in the ingest pipeline.
const (
	FileStatusReady    = "ready"
	FileStatusDegraded = "degraded"
	FileStatusFailed   = "failed"
)

// Ready reports whether the file can be searched.
func (f KBFile) Ready() bool { return f.Status == FileStatusReady || f.Status == FileStatusDegraded }

// SetupResult: IDs of what setup found or created, and the files that never became ready.
type SetupResult struct {
	OrgID        string
	KBID         string
	AgentID      string
	FailedSHA256 []string
}

// SetupSnapshot is docs/golden/setup-state.json: re-derivable from the services by the stable keys.
type SetupSnapshot struct {
	Org   SetupState            `json:"org"`
	KB    map[string]SetupState `json:"kb"`
	Agent map[string]SetupState `json:"agent"`
	Docs  map[string]SetupState `json:"docs"`
}
