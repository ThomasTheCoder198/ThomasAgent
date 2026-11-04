package model

import (
	"time"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// Origin says whose Redis holds a source's dead letters.
type Origin string

const (
	OriginCore Origin = "core"
	OriginRagx Origin = "ragx"

	sourceSeparator = ":"
)

// Source is one dead-letter queue the Jobs API lists. Name is the id clients use in paths and bodies:
// "<origin>:<stream>".
type Source struct {
	Name   string
	Origin Origin
	Stream string
	// Replayable is false for core's chat.runs: W5 never re-executes a run, so a replay would be dropped (R9).
	Replayable bool
}

func newSource(origin Origin, stream string, replayable bool) Source {
	return Source{Name: string(origin) + sourceSeparator + stream, Origin: origin, Stream: stream, Replayable: replayable}
}

// Sources lists the dead-letter queues in display order.
func Sources() []Source {
	return []Source{
		newSource(OriginCore, convmodel.StreamChatRuns, false),
		newSource(OriginRagx, ragx.StreamIngestRequested, true),
		newSource(OriginRagx, ragx.StreamKBPurgeRequested, true),
	}
}

// ParseSource finds a source by its name; an unknown name is not a source.
func ParseSource(name string) (Source, bool) {
	for _, source := range Sources() {
		if source.Name == name {
			return source, true
		}
	}
	return Source{}, false
}

// RagxSourceName is the name of the ragx source of stream.
func RagxSourceName(stream string) string { return string(OriginRagx) + sourceSeparator + stream }

// SourceStatus tells whether a source could be read.
type SourceStatus string

const (
	SourceStatusOK          SourceStatus = "ok"
	SourceStatusUnavailable SourceStatus = "unavailable"
)

// Ids are the identifiers a dead letter's payload carries. The payload itself never leaves the service.
type Ids struct {
	FileID         string
	KBID           string
	RunID          string
	ConversationID string
}

// DeadLetter is one failed job. ErrorCode is a catalog code, never the stored cause text.
type DeadLetter struct {
	Source     string
	Stream     string
	EntryID    string
	FailedAt   time.Time
	ErrorCode  string
	Deliveries int64
	RequestID  string
	IDs        Ids
	Replayable bool
}

// SourceList is what one source answered. An unavailable source has no entries and, when known, the request id to
// look it up by.
type SourceList struct {
	Source    string
	Status    SourceStatus
	RequestID string
	Entries   []DeadLetter
	// NextCursor pages this source on its own; empty on the last page.
	NextCursor string
}

// ReplaySelection names what to replay: every entry of the org in the source, or exactly EntryIDs.
type ReplaySelection struct {
	All      bool
	EntryIDs []string
}

// IngestSummary is the org's file ingest health, as ragx reports it.
type IngestSummary struct {
	ByStatus        map[string]int
	OldestPendingAt *time.Time
}
