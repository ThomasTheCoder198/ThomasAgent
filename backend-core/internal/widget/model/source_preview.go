package model

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/google/uuid"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// SourcePreview is what the viewer shows for one cited source: ragx's blocks of the file and the ids of the blocks the
// answer cited, which the viewer highlights.
type SourcePreview struct {
	Preview  ragx.FilePreview
	BlockIDs []string
}

// SourceRef is where a stored source-document part points: written by core at run time, never by the client.
type SourceRef struct {
	KBID, FileID uuid.UUID
	BlockIDs     []string
}

// FindSource returns source n as the conversation stores it. Source numbers restart with every run, so the newest
// message that stored an S<n> wins, which is the one the visitor is looking at.
func FindSource(messages []convmodel.Message, n int) (SourceRef, bool) {
	wantID := chatmodel.SourceIDPrefix + strconv.Itoa(n)
	var (
		found    SourceRef
		foundAt  time.Time
		hasMatch bool
	)
	for i := range messages {
		var parts []uistream.Part
		if json.Unmarshal(messages[i].Parts, &parts) != nil {
			continue
		}
		for _, part := range parts {
			if part[partType] != partSource || part[fieldSourceID] != wantID {
				continue
			}
			if ref, ok := sourceRef(part); ok && (!hasMatch || messages[i].CreatedAt.After(foundAt)) {
				found, foundAt, hasMatch = ref, messages[i].CreatedAt, true
			}
		}
	}
	return found, hasMatch
}

func sourceRef(part uistream.Part) (SourceRef, bool) {
	metadata, _ := part[partMetadata].(map[string]any)
	locator, _ := metadata[chatmodel.MetadataNamespace].(map[string]any)
	kb, kbErr := uuid.Parse(stringField(locator, "kbId"))
	file, fileErr := uuid.Parse(stringField(locator, fieldFileID))
	if kbErr != nil || fileErr != nil {
		return SourceRef{}, false
	}
	ref := SourceRef{KBID: kb, FileID: file}
	ids, _ := locator[fieldBlockIDs].([]any)
	for _, id := range ids {
		if text, ok := id.(string); ok {
			ref.BlockIDs = append(ref.BlockIDs, text)
		}
	}
	return ref, true
}

func stringField(value map[string]any, field string) string {
	text, _ := value[field].(string)
	return text
}
