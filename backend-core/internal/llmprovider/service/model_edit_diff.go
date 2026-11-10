package service

import (
	"slices"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

// changedFields lists the fields an edit really changes: saving a form with an untouched value is not an operator edit.
func changedFields(current model.LLMModel, edit model.LLMModelEdit) []string {
	checks := []struct {
		field   string
		changed bool
	}{
		{model.FieldDisplayName, textChanged(edit.DisplayName, current.DisplayName)},
		{model.FieldCapabilities, capabilitiesChanged(edit.Capabilities, current.Capabilities)},
		{model.FieldContextWindow, optionalChanged(edit.ContextWindow, current.ContextWindow)},
		{model.FieldInputPricePerMTok, optionalChanged(edit.InputPricePerMTok, current.InputPricePerMTok)},
		{model.FieldOutputPricePerMTok, optionalChanged(edit.OutputPricePerMTok, current.OutputPricePerMTok)},
	}
	var changed []string
	for _, check := range checks {
		if check.changed {
			changed = append(changed, check.field)
		}
	}
	return changed
}

func textChanged(next *string, current string) bool { return next != nil && *next != current }

func capabilitiesChanged(next, current []model.Capability) bool {
	return next != nil && !slices.Equal(slices.Sorted(slices.Values(next)), slices.Sorted(slices.Values(current)))
}

func optionalChanged[T comparable](next model.Optional[T], current *T) bool {
	if !next.Set {
		return false
	}
	if next.Value == nil || current == nil {
		return next.Value != current
	}
	return *next.Value != *current
}
