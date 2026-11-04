package dto

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/model"
)

const (
	fieldSource   = "source"
	fieldEntryIDs = "entryIds"
)

// jsonNull is how a client says "every entry": entryIds is required, and null is its one non-list value.
var jsonNull = []byte("null")

// DeadLetterIds are the identifiers a failed job names; the payload itself is never returned.
type DeadLetterIds struct {
	FileID         string `json:"fileId,omitempty"`
	KBID           string `json:"kbId,omitempty"`
	RunID          string `json:"runId,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
}

// DeadLetter is one failed job of a source (contract DeadLetter).
type DeadLetter struct {
	Source     string        `json:"source"`
	Stream     string        `json:"stream"`
	EntryID    string        `json:"entryId"`
	FailedAt   time.Time     `json:"failedAt"`
	ErrorCode  string        `json:"errorCode"`
	Deliveries int64         `json:"deliveries"`
	RequestID  string        `json:"requestId"`
	IDs        DeadLetterIds `json:"ids"`
	Replayable bool          `json:"replayable"`
}

// DeadLetterSourceList is what one source answered (contract DeadLetterSourceList). An unavailable source has no
// entries and, when known, the request id to find its failure by.
type DeadLetterSourceList struct {
	Source     string       `json:"source"`
	Status     string       `json:"status"`
	RequestID  string       `json:"requestId,omitempty"`
	Entries    []DeadLetter `json:"entries"`
	NextCursor *string      `json:"nextCursor"`
}

func NewDeadLetterSourceLists(lists []model.SourceList) []DeadLetterSourceList {
	out := make([]DeadLetterSourceList, 0, len(lists))
	for _, list := range lists {
		entries := make([]DeadLetter, 0, len(list.Entries))
		for _, entry := range list.Entries {
			entries = append(entries, DeadLetter{
				Source: entry.Source, Stream: entry.Stream, EntryID: entry.EntryID, FailedAt: entry.FailedAt, ErrorCode: entry.ErrorCode,
				Deliveries: entry.Deliveries, RequestID: entry.RequestID, Replayable: entry.Replayable,
				IDs: DeadLetterIds{FileID: entry.IDs.FileID, KBID: entry.IDs.KBID, RunID: entry.IDs.RunID, ConversationID: entry.IDs.ConversationID},
			})
		}
		var next *string
		if list.NextCursor != "" {
			next = &list.NextCursor
		}
		out = append(out, DeadLetterSourceList{Source: list.Source, Status: string(list.Status), RequestID: list.RequestID, Entries: entries, NextCursor: next})
	}
	return out
}

// ReplayRequest is the body of the replay route (contract DeadLetterReplay). entryIds is required: null replays every
// entry of the org in the source, a list replays exactly those. The raw value tells a missing key from null.
type ReplayRequest struct {
	Source   string          `json:"source"`
	EntryIDs json.RawMessage `json:"entryIds"`
}

// ToSelection reads the request into the source and what to replay.
func (request ReplayRequest) ToSelection() (string, model.ReplaySelection, error) {
	if request.Source == "" {
		return "", model.ReplaySelection{}, errors.FieldError(fieldSource, errors.FieldCodeRequired)
	}
	raw := bytes.TrimSpace(request.EntryIDs)
	if len(raw) == 0 {
		return "", model.ReplaySelection{}, errors.FieldError(fieldEntryIDs, errors.FieldCodeRequired)
	}
	if bytes.Equal(raw, jsonNull) {
		return request.Source, model.ReplaySelection{All: true}, nil
	}
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return "", model.ReplaySelection{}, errors.FieldError(fieldEntryIDs, errors.FieldCodeInvalid)
	}
	return request.Source, model.ReplaySelection{EntryIDs: ids}, nil
}

// ReplayResponse is the result of a replay: how many entries went back to their stream.
type ReplayResponse struct {
	Replayed int `json:"replayed"`
}

// IngestSummaryResponse is the org's file ingest health (contract IngestSummary); byStatus is {} when nothing is counted.
type IngestSummaryResponse struct {
	ByStatus        map[string]int `json:"byStatus"`
	OldestPendingAt *time.Time     `json:"oldestPendingAt"`
}

func NewIngestSummaryResponse(summary model.IngestSummary) IngestSummaryResponse {
	byStatus := summary.ByStatus
	if byStatus == nil {
		byStatus = map[string]int{}
	}
	return IngestSummaryResponse{ByStatus: byStatus, OldestPendingAt: summary.OldestPendingAt}
}
