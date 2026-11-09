package model

import (
	"encoding/json"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
)

// FilterFrame is the live twin of FilterMessages: it projects one encoded stream chunk through the same FilterPart, so
// the visitor sees the same parts while the run streams and from history. A frame that is not a JSON object (the
// [DONE] sentinel included) or whose part FilterPart refuses is dropped; the caller sends its own terminator.
func FilterFrame(frame []byte, visibility CitationVisibility) ([]byte, bool) {
	var part uistream.Part
	if err := json.Unmarshal(frame, &part); err != nil {
		return nil, false
	}
	safe, ok := FilterPart(part, visibility)
	if !ok {
		return nil, false
	}
	out, err := json.Marshal(safe)
	return out, err == nil
}
