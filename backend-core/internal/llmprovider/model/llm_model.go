package model

import "github.com/google/uuid"

// Where a model row came from; sync never overwrites a manual row. CapabilitiesEdited marks an operator's
// capability edit, which sync keeps (O8).
const (
	ModelSourceManual = "manual"
	ModelSourceSync   = "sync"
)

// LLMModel is one model a provider serves, added by hand or by catalog sync.
type LLMModel struct {
	ID                 uuid.UUID
	ProviderID         uuid.UUID
	ModelRef           string
	DisplayName        string
	Capabilities       []Capability
	ContextWindow      *int
	EmbeddingDims      *int
	InputPricePerMTok  *float64
	OutputPricePerMTok *float64
	Source             string
	CapabilitiesEdited bool
}

type LLMModelInput struct {
	ProviderID         uuid.UUID
	ModelRef           string
	DisplayName        string
	Capabilities       []Capability
	ContextWindow      *int
	EmbeddingDims      *int
	InputPricePerMTok  *float64
	OutputPricePerMTok *float64
}

// FitsRole reports whether the model has every capability of at least one set the role accepts.
func (m LLMModel) FitsRole(role Role) bool {
	has := make(map[Capability]bool, len(m.Capabilities))
	for _, capability := range m.Capabilities {
		has[capability] = true
	}
	for _, required := range RequirementsForRole(role) {
		fits := true
		for _, capability := range required {
			fits = fits && has[capability]
		}
		if fits {
			return true
		}
	}
	return false
}

// Optional tells an absent field (keep the stored value) from an explicit null (clear it).
type Optional[T any] struct {
	Set   bool
	Value *T
}

// LLMModelEdit is the operator's edit of a stored model; nil or unset fields keep their value. The model ref and
// provider never change.
type LLMModelEdit struct {
	DisplayName        *string
	Capabilities       []Capability
	ContextWindow      Optional[int]
	InputPricePerMTok  Optional[float64]
	OutputPricePerMTok Optional[float64]
}

// IsEmpty reports an edit that names nothing.
func (e LLMModelEdit) IsEmpty() bool {
	return e.DisplayName == nil && e.Capabilities == nil && !e.ContextWindow.Set && !e.InputPricePerMTok.Set && !e.OutputPricePerMTok.Set
}
