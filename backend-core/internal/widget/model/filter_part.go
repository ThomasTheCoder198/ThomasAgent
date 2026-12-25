package model

import (
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	partType     = "type"
	partState    = "state"
	partMetadata = "providerMetadata"
)

const (
	partStart               = "start"
	partFinish              = "finish"
	partText                = "text"
	partTextStart           = "text-start"
	partTextDelta           = "text-delta"
	partTextEnd             = "text-end"
	partStatus              = "data-status"
	partSource              = "source-document"
	partTool                = "dynamic-tool"
	partToolInputStart      = "tool-input-start"
	partToolInputAvailable  = "tool-input-available"
	partToolOutputAvailable = "tool-output-available"
	partToolOutputError     = "tool-output-error"
	partToolOutputDenied    = "tool-output-denied"
	partError               = "error"
	fieldMessageID          = "messageId"
	fieldMessageMetadata    = "messageMetadata"
	fieldRunID              = "runId"
	fieldID                 = "id"
	fieldDelta              = "delta"
	fieldData               = "data"
	fieldLabel              = "label"
	fieldKey                = "key"
	fieldTransient          = "transient"
	fieldErrorText          = "errorText"
	fieldSourceID           = "sourceId"
	fieldMediaType          = "mediaType"
	fieldTitle              = "title"
	fieldFilename           = "filename"
	fieldCitationNumber     = "n"
	fieldFileName           = "fileName"
	fieldSection            = "section"
	fieldPageStart          = "pageStart"
	fieldPageEnd            = "pageEnd"
	fieldSnippet            = "snippet"
	fieldFileID             = "fileId"
	fieldBlockIDs           = "blockIds"
	fieldToolCallID         = "toolCallId"
	fieldToolName           = "toolName"
	stateApprovalRequested  = "approval-requested"
	stateApprovalResponded  = "approval-responded"
	stateInputStreaming     = "input-streaming"
	stateInputAvailable     = "input-available"
	stateOutputAvailable    = "output-available"
	stateOutputError        = "output-error"
	stateOutputDenied       = "output-denied"
)

// FilterPart constructs an allowlisted projection so new provider fields stay private by default.
// The same projection accepts encoder chunks and the builder's stored parts.
func FilterPart(part uistream.Part, visibility CitationVisibility) (uistream.Part, bool) {
	kind, _ := part[partType].(string)
	var safe uistream.Part
	switch kind {
	case partStart:
		safe = selectFields(part, partType, fieldMessageID)
		if metadata, ok := part[fieldMessageMetadata].(map[string]any); ok {
			safe[fieldMessageMetadata] = selectFields(metadata, fieldRunID)
		}
	case partFinish:
		safe = selectFields(part, partType)
	case partText, partTextStart, partTextDelta, partTextEnd:
		safe = selectFields(part, partType, partText, fieldID, fieldDelta, partState)
	case partStatus:
		safe = selectFields(part, partType, fieldID)
		if data, ok := part[fieldData].(map[string]any); ok {
			safe[fieldData] = selectFields(data, fieldLabel, fieldKey)
		}
		safe[fieldTransient] = true
	case partSource:
		safe = filterSource(part, visibility)
	case partTool, partToolInputStart, partToolInputAvailable, partToolOutputAvailable, partToolOutputError, partToolOutputDenied:
		return filterTool(part, kind)
	case partError:
		text, _ := part[fieldErrorText].(string)
		code := errors.CodeFromErrorText(text)
		safe = uistream.Part{partType: kind, fieldErrorText: string(code)}
	default:
		return nil, false
	}
	return safe, true
}

func selectFields(value map[string]any, fields ...string) uistream.Part {
	safe := make(uistream.Part)
	for _, field := range fields {
		if item, ok := value[field]; ok {
			safe[field] = item
		}
	}
	return safe
}

func toolState(kind string) string {
	switch kind {
	case partToolInputStart:
		return stateInputStreaming
	case partToolInputAvailable:
		return stateInputAvailable
	case partToolOutputAvailable:
		return stateOutputAvailable
	case partToolOutputError:
		return stateOutputError
	default:
		return stateOutputDenied
	}
}

func filterSource(part uistream.Part, visibility CitationVisibility) uistream.Part {
	safe := selectFields(part, partType, fieldSourceID, fieldMediaType, fieldTitle, fieldFilename)
	metadata, ok := part[partMetadata].(map[string]any)
	if !ok {
		return safe
	}
	locator, ok := metadata[chatmodel.MetadataNamespace].(map[string]any)
	if !ok {
		return safe
	}
	fields := []string{fieldCitationNumber, fieldTitle, fieldFileName, fieldSection, fieldPageStart, fieldPageEnd, fieldSnippet}
	if visibility == CitationViewer {
		fields = append(fields, fieldFileID, fieldBlockIDs)
	}
	safe[partMetadata] = map[string]any{chatmodel.MetadataNamespace: selectFields(locator, fields...)}
	return safe
}

func filterTool(part uistream.Part, kind string) (uistream.Part, bool) {
	if part[partState] == stateApprovalRequested || part[partState] == stateApprovalResponded {
		return nil, false
	}
	safe := selectFields(part, partType, fieldToolCallID, fieldToolName, partState)
	if kind != partTool {
		safe[partState] = toolState(kind)
	}
	return safe, true
}
