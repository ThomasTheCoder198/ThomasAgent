package model

import (
	"encoding/json"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

func FilterMessages(messages []convmodel.Message, visibility CitationVisibility) []convmodel.Message {
	result := make([]convmodel.Message, 0, len(messages))
	for _, message := range messages {
		var parts []uistream.Part
		_ = json.Unmarshal(message.Parts, &parts)
		safe := make([]uistream.Part, 0, len(parts))
		for _, part := range parts {
			if filtered, ok := FilterPart(part, visibility); ok {
				safe = append(safe, filtered)
			}
		}
		message.Parts, _ = json.Marshal(safe)
		var metadata struct {
			RunID string `json:"runId,omitempty"`
		}
		_ = json.Unmarshal(message.Metadata, &metadata)
		message.Metadata, _ = json.Marshal(metadata)
		result = append(result, message)
	}
	return result
}
