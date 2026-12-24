package model

import (
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

// Limits match the CHECK constraints of the agents table (migration 20261017000001).
const (
	NameMaxRunes         = 80
	DescriptionMaxRunes  = 280
	InstructionsMaxRunes = 8000

	FieldName           = "name"
	FieldDescription    = "description"
	FieldInstructions   = "instructions"
	FieldKBID           = "kbId"
	FieldModelOverrides = "modelOverrides"
	// FieldAttachmentPolicy is the JSON name of the policy in field errors.
	FieldAttachmentPolicy = "attachmentPolicy"
)

// AttachmentPolicy is how an Agent reads attached images (M5 R8). The values are the contract's enum (AgentInput in
// contracts/openapi/core.v1.yaml) and the CHECK of agents.attachment_policy (migration 20261122000002).
type AttachmentPolicy string

const (
	// AttachmentPolicyAuto sends an image natively when the chat model can see, else describes it.
	AttachmentPolicyAuto AttachmentPolicy = "auto"
	// AttachmentPolicyAlwaysExtract always describes images with the vision role, even for a model that can see.
	AttachmentPolicyAlwaysExtract AttachmentPolicy = "always_extract"
	// AttachmentPolicyNativeWhenSupported behaves like auto in M5; it names the owner's intent to prefer native input.
	AttachmentPolicyNativeWhenSupported AttachmentPolicy = "native_when_supported"
)

// IsValid reports whether the policy is one of the three stored values.
func (p AttachmentPolicy) IsValid() bool {
	switch p {
	case AttachmentPolicyAuto, AttachmentPolicyAlwaysExtract, AttachmentPolicyNativeWhenSupported:
		return true
	}
	return false
}

// overridableRoles are the roles an Agent may pin to its own model (ruling A2-10).
var overridableRoles = []llmmodel.Role{llmmodel.RoleChatDefault, llmmodel.RoleChatFast, llmmodel.RoleVision}

// Agent is one assistant of an org: instructions plus exactly one ragx Knowledge Base.
type Agent struct {
	ID             uuid.UUID
	Name           string
	Description    string
	Instructions   string
	KBID           uuid.UUID
	ModelOverrides map[llmmodel.Role]uuid.UUID
	// AttachmentPolicy is never empty on a stored Agent.
	AttachmentPolicy AttachmentPolicy
	KBName           string
	KBMissing        bool
	// EffectiveChatModel is the display name of the model a chat with this Agent uses now: its chat.default override,
	// else the org/platform chat.default role. Empty when none resolves. Read-side only, never stored (RBAC D11).
	EffectiveChatModel string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type AgentInput struct {
	Name           string
	Description    string
	Instructions   string
	KBID           uuid.UUID
	ModelOverrides map[llmmodel.Role]uuid.UUID
	// AttachmentPolicy "" means the default, auto.
	AttachmentPolicy AttachmentPolicy
}

// NewAgent is the Agent with these settings, before it is stored.
func (in AgentInput) NewAgent(id uuid.UUID) Agent {
	return Agent{ID: id, Name: in.Name, Description: in.Description, Instructions: in.Instructions, KBID: in.KBID,
		ModelOverrides: in.ModelOverrides, AttachmentPolicy: in.AttachmentPolicy}
}

// AgentPatch: a nil field is unchanged; in ModelOverrides a nil value removes that role's override.
type AgentPatch struct {
	Name             *string
	Description      *string
	Instructions     *string
	KBID             *uuid.UUID
	ModelOverrides   map[llmmodel.Role]*uuid.UUID
	AttachmentPolicy *AttachmentPolicy
}

func IsOverridable(role llmmodel.Role) bool { return slices.Contains(overridableRoles, role) }

// NormalizeInput trims the name and checks the stored limits without echoing values.
func NormalizeInput(in *AgentInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.AttachmentPolicy == "" {
		in.AttachmentPolicy = AttachmentPolicyAuto
	}
	switch {
	case in.Name == "":
		return errors.FieldError(FieldName, errors.FieldCodeRequired)
	case utf8.RuneCountInString(in.Name) > NameMaxRunes:
		return errors.FieldError(FieldName, errors.FieldCodeInvalid)
	case utf8.RuneCountInString(in.Description) > DescriptionMaxRunes:
		return errors.FieldError(FieldDescription, errors.FieldCodeInvalid)
	case utf8.RuneCountInString(in.Instructions) > InstructionsMaxRunes:
		return errors.FieldError(FieldInstructions, errors.FieldCodeInvalid)
	case in.KBID == uuid.Nil:
		return errors.FieldError(FieldKBID, errors.FieldCodeRequired)
	case !in.AttachmentPolicy.IsValid():
		return errors.FieldError(FieldAttachmentPolicy, errors.FieldCodeInvalid)
	}
	return nil
}

// Apply returns a patch as a complete input; nil override values remove their roles.
func (a Agent) Apply(patch AgentPatch) AgentInput {
	in := AgentInput{Name: a.Name, Description: a.Description, Instructions: a.Instructions, KBID: a.KBID,
		ModelOverrides: maps.Clone(a.ModelOverrides), AttachmentPolicy: a.AttachmentPolicy}
	if patch.AttachmentPolicy != nil {
		in.AttachmentPolicy = *patch.AttachmentPolicy
	}
	if in.ModelOverrides == nil {
		in.ModelOverrides = map[llmmodel.Role]uuid.UUID{}
	}
	if patch.Name != nil {
		in.Name = *patch.Name
	}
	if patch.Description != nil {
		in.Description = *patch.Description
	}
	if patch.Instructions != nil {
		in.Instructions = *patch.Instructions
	}
	if patch.KBID != nil {
		in.KBID = *patch.KBID
	}
	for role, id := range patch.ModelOverrides {
		if id == nil {
			delete(in.ModelOverrides, role)
		} else {
			in.ModelOverrides[role] = *id
		}
	}
	return in
}
