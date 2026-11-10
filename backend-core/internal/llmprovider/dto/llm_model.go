package dto

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

type LLMModelRequest struct {
	ProviderID         uuid.UUID          `json:"providerId"`
	ModelRef           string             `json:"modelRef"`
	DisplayName        string             `json:"displayName"`
	Capabilities       []model.Capability `json:"capabilities"`
	ContextWindow      *int               `json:"contextWindow"`
	EmbeddingDims      *int               `json:"embeddingDims"`
	InputPricePerMTok  *float64           `json:"inputPricePerMTok"`
	OutputPricePerMTok *float64           `json:"outputPricePerMTok"`
}

func (request LLMModelRequest) ToInput() model.LLMModelInput { return model.LLMModelInput(request) }

type LLMModelResponse struct {
	ID                 uuid.UUID          `json:"id"`
	ProviderID         uuid.UUID          `json:"providerId"`
	ModelRef           string             `json:"modelRef"`
	DisplayName        string             `json:"displayName"`
	Capabilities       []model.Capability `json:"capabilities"`
	ContextWindow      *int               `json:"contextWindow,omitempty"`
	EmbeddingDims      *int               `json:"embeddingDims,omitempty"`
	InputPricePerMTok  *float64           `json:"inputPricePerMTok,omitempty"`
	OutputPricePerMTok *float64           `json:"outputPricePerMTok,omitempty"`
	Source             string             `json:"source"`
	CapabilitiesEdited bool               `json:"capabilitiesEdited"`
	// EditedFields names what the operator changed (kept by syncs); ProviderValues is what the provider last published.
	EditedFields   []string              `json:"editedFields"`
	ProviderValues *model.ProviderValues `json:"providerValues,omitempty"`
}

// ResetModelRequest names the edited fields to restore to the provider's value.
type ResetModelRequest struct {
	Fields []string `json:"fields"`
}

// UpdateModelRequest is the operator's partial edit: an absent field keeps the stored value, a null number clears it.
type UpdateModelRequest struct {
	DisplayName        *string                `json:"displayName"`
	Capabilities       []model.Capability     `json:"capabilities"`
	ContextWindow      optionalField[int]     `json:"contextWindow"`
	InputPricePerMTok  optionalField[float64] `json:"inputPricePerMTok"`
	OutputPricePerMTok optionalField[float64] `json:"outputPricePerMTok"`
}

func (r UpdateModelRequest) ToEdit() model.LLMModelEdit {
	return model.LLMModelEdit{
		DisplayName: r.DisplayName, Capabilities: r.Capabilities,
		ContextWindow: model.Optional[int](r.ContextWindow), InputPricePerMTok: model.Optional[float64](r.InputPricePerMTok),
		OutputPricePerMTok: model.Optional[float64](r.OutputPricePerMTok),
	}
}

// optionalField records that the key was present; encoding/json calls UnmarshalJSON only for keys in the body.
type optionalField[T any] model.Optional[T]

func (f *optionalField[T]) UnmarshalJSON(data []byte) error {
	f.Set = true
	if string(data) == "null" {
		f.Value = nil
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	f.Value = &value
	return nil
}

func NewLLMModelResponse(llmModel model.LLMModel) LLMModelResponse {
	return LLMModelResponse{ID: llmModel.ID, ProviderID: llmModel.ProviderID, ModelRef: llmModel.ModelRef, DisplayName: llmModel.DisplayName,
		Capabilities: llmModel.Capabilities, ContextWindow: llmModel.ContextWindow, EmbeddingDims: llmModel.EmbeddingDims,
		InputPricePerMTok: llmModel.InputPricePerMTok, OutputPricePerMTok: llmModel.OutputPricePerMTok, Source: llmModel.Source,
		CapabilitiesEdited: llmModel.CapabilitiesEdited, EditedFields: llmModel.EditedFields, ProviderValues: llmModel.ProviderValues}
}

func NewLLMModelResponses(llmModels []model.LLMModel) []LLMModelResponse {
	responses := make([]LLMModelResponse, 0, len(llmModels))
	for _, llmModel := range llmModels {
		responses = append(responses, NewLLMModelResponse(llmModel))
	}
	return responses
}
