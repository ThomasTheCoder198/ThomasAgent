package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

type CreateAgentRequest struct {
	Name           string               `json:"name"`
	Description    string               `json:"description"`
	Instructions   string               `json:"instructions"`
	KBID           uuid.UUID            `json:"kbId"`
	ModelOverrides map[string]uuid.UUID `json:"modelOverrides"`
	// AttachmentPolicy is optional; empty means auto.
	AttachmentPolicy string `json:"attachmentPolicy"`
}

func (r CreateAgentRequest) ToInput() model.AgentInput {
	overrides := make(map[llmmodel.Role]uuid.UUID, len(r.ModelOverrides))
	for role, id := range r.ModelOverrides {
		overrides[llmmodel.Role(role)] = id
	}
	return model.AgentInput{Name: r.Name, Description: r.Description, Instructions: r.Instructions, KBID: r.KBID, ModelOverrides: overrides,
		AttachmentPolicy: model.AttachmentPolicy(r.AttachmentPolicy)}
}

// UpdateAgentRequest: absent fields are unchanged; a null modelOverrides value removes that role's override.
type UpdateAgentRequest struct {
	Name             *string               `json:"name"`
	Description      *string               `json:"description"`
	Instructions     *string               `json:"instructions"`
	KBID             *uuid.UUID            `json:"kbId"`
	ModelOverrides   map[string]*uuid.UUID `json:"modelOverrides"`
	AttachmentPolicy *string               `json:"attachmentPolicy"`
}

func (r UpdateAgentRequest) ToPatch() model.AgentPatch {
	patch := model.AgentPatch{Name: r.Name, Description: r.Description, Instructions: r.Instructions, KBID: r.KBID}
	if r.AttachmentPolicy != nil {
		policy := model.AttachmentPolicy(*r.AttachmentPolicy)
		patch.AttachmentPolicy = &policy
	}
	if r.ModelOverrides != nil {
		patch.ModelOverrides = make(map[llmmodel.Role]*uuid.UUID, len(r.ModelOverrides))
		for role, id := range r.ModelOverrides {
			patch.ModelOverrides[llmmodel.Role(role)] = id
		}
	}
	return patch
}

type AgentResponse struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	Instructions string    `json:"instructions"`
	KBID         uuid.UUID `json:"kbId"`
	KBName       string    `json:"kbName"`
	KBMissing    bool      `json:"kbMissing"`
	// ModelOverrides is an admin-only field (RBAC D11): a member always gets {}.
	ModelOverrides map[string]uuid.UUID `json:"modelOverrides"`
	// EffectiveChatModel names the model a chat uses now, for everyone; null when none resolves.
	EffectiveChatModel *EffectiveChatModelResponse `json:"effectiveChatModel"`
	AttachmentPolicy   string                      `json:"attachmentPolicy"`
	CreatedAt          time.Time                   `json:"createdAt"`
	UpdatedAt          time.Time                   `json:"updatedAt"`
}

// EffectiveChatModelResponse is only the display name: no id, price, provider or key reaches a member.
type EffectiveChatModelResponse struct {
	DisplayName string `json:"displayName"`
}

// NewAgentResponse builds the response. showOverrides is false for an org member: they see no per-role model ids, so
// modelOverrides is empty for them.
func NewAgentResponse(a model.Agent, showOverrides bool) AgentResponse {
	overrides := make(map[string]uuid.UUID, len(a.ModelOverrides))
	if showOverrides {
		for role, id := range a.ModelOverrides {
			overrides[string(role)] = id
		}
	}
	var effective *EffectiveChatModelResponse
	if a.EffectiveChatModel != "" {
		effective = &EffectiveChatModelResponse{DisplayName: a.EffectiveChatModel}
	}
	return AgentResponse{ID: a.ID, Name: a.Name, Description: a.Description, Instructions: a.Instructions, KBID: a.KBID,
		KBName: a.KBName, KBMissing: a.KBMissing, ModelOverrides: overrides, EffectiveChatModel: effective,
		AttachmentPolicy: string(a.AttachmentPolicy), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

// NewAgentResponses never returns nil: an empty list is [].
func NewAgentResponses(agents []model.Agent, showOverrides bool) []AgentResponse {
	out := make([]AgentResponse, 0, len(agents))
	for _, a := range agents {
		out = append(out, NewAgentResponse(a, showOverrides))
	}
	return out
}
