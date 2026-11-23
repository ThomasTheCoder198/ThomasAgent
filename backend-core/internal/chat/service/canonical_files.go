package service

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	attachmentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	partTypeFile = "file"
	partKeyType  = "type"
	partKeyURL   = "url"
	partKeyMedia = "mediaType"
	partKeyName  = "filename"
)

// withCanonicalFiles replaces what the browser said about each attachment (its name and media type) with what core
// stored at presign, in the request's file list and in the file parts that are about to be persisted. The vision gate,
// validation and the stored message must never rest on client metadata (a PNG sent as text/plain would skip the gate).
func withCanonicalFiles(message model.UserMessage, canonical []model.FilePart) (model.UserMessage, error) {
	if len(canonical) != len(message.Files) {
		return message, errors.ErrInternalError.WithCause(errors.ErrAttachmentGateMismatch)
	}
	byID := make(map[uuid.UUID]model.FilePart, len(canonical))
	for _, file := range canonical {
		byID[file.AttachmentID] = file
	}
	var parts []map[string]any
	if err := json.Unmarshal(message.Parts, &parts); err != nil {
		return message, errors.ErrInternalError.WithCause(err)
	}
	for _, part := range parts {
		if part[partKeyType] != partTypeFile {
			continue
		}
		reference, _ := part[partKeyURL].(string)
		id, err := uuid.Parse(strings.TrimPrefix(reference, attachmentmodel.URLScheme))
		if err != nil {
			continue
		}
		if file, ok := byID[id]; ok {
			part[partKeyMedia], part[partKeyName] = file.MediaType, file.Name
		}
	}
	stored, err := json.Marshal(parts)
	if err != nil {
		return message, errors.ErrInternalError.WithCause(err)
	}
	message.Parts, message.Files = stored, canonical
	return message, nil
}
