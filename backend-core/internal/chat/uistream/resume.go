package uistream

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// ResumeMessageBuilder starts a MessageBuilder from the parts a parked run stored, so a continuation goes on writing
// the same assistant message (M3a R1). Finished text and reasoning stay as they are: nothing appends to them. Tool and
// data parts are indexed again, so the events of the continuation find the station (and the usage part) they belong to.
// Numbers are kept exactly as stored.
func ResumeMessageBuilder(stored json.RawMessage) (*MessageBuilder, error) {
	var parts []map[string]any
	decoder := json.NewDecoder(bytes.NewReader(stored))
	decoder.UseNumber()
	if err := decoder.Decode(&parts); err != nil {
		return nil, fmt.Errorf("decode stored parts: %w", err)
	}
	b := NewMessageBuilder()
	b.parts = parts
	for i, part := range parts {
		kind, _ := part[keyType].(string)
		switch {
		case kind == partDynamicTool:
			callID, _ := part[keyToolCallID].(string)
			b.byTool[callID] = i
			b.encoder.tools[callID] = storedToolMetadata(part)
		case strings.HasPrefix(kind, dataPrefix):
			id, _ := part[keyID].(string)
			b.byData[kind+dataKeySeparator+id] = i
		}
	}
	return b, nil
}

const (
	// dataPrefix starts the type of every AI SDK data part.
	dataPrefix = "data-"
	// metaKeyLine and metaKeySource are the keys of a tool part's toolMetadata.
	metaKeyLine   = "line"
	metaKeySource = "source"
)

// storedToolMetadata reads the line and source the parked run gave the station; an unreadable value leaves them empty.
func storedToolMetadata(part map[string]any) toolMetadata {
	meta, ok := part[keyToolMetadata].(map[string]any)
	if !ok {
		return toolMetadata{}
	}
	line, _ := meta[metaKeyLine].(string)
	source, _ := meta[metaKeySource].(string)
	return toolMetadata{Line: line, Source: source}
}
