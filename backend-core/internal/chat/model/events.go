// Package model holds the chat run's types: the request, the events a run emits and the citation shapes the UI
// reads. Events are the only contract between the run service and the stream encoder (index R5).
package model

import (
	"encoding/json"

	"github.com/google/uuid"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

// LineKB and SourceKB label KB tool stations (frontend components/lines.ts and run-view.ts). LineApp labels the
// stations of Custom App tools; the source of such a station is the App's own name. LineMCP labels MCP tool stations;
// their source is the server's name. LineComposio labels the Composio meta tools; their source is "Composio".
const (
	LineKB       = convmodel.LineKB
	LineApp      = "app"
	LineMCP      = "mcp"
	LineComposio = "composio"
	SourceKB     = "Knowledge Base"
)

type Event interface{ isEvent() }

type Start struct {
	MessageID string
	RunID     uuid.UUID
}

type ReasoningStart struct{ ID string }

type ReasoningDelta struct{ ID, Delta string }

type ReasoningEnd struct {
	ID         string
	DurationMS int64
}

// ToolInputAvailable becomes both tool-input-start and tool-input-available, as the mock emits them.
type ToolInputAvailable struct {
	CallID, Tool string
	Input        json.RawMessage
	Line, Source string
}

// ToolOutputAvailable carries the UI summary (B2-2), not what the model saw.
type ToolOutputAvailable struct {
	CallID     string
	Output     json.RawMessage
	DurationMS int64
}

type ToolOutputError struct {
	CallID, ErrorText string
	DurationMS        int64
}

// ToolApprovalRequest asks the owner to decide a parked `ask` call: it becomes the tool-approval-request chunk the
// browser answers with addToolApprovalResponse (M3a R1).
type ToolApprovalRequest struct{ CallID, ApprovalID string }

// ToolApprovalResponse opens a continuation's answer for one parked call: the owner's decision, as the continuation
// run replays it. CallID, Line and Source never reach the wire (the chunk carries the approval id only); they let the
// encoder and the stored message find the call's tool part and its metadata. Reason is never `always-allow` here: the
// policy change shows on the Tools page.
type ToolApprovalResponse struct {
	CallID, ApprovalID string
	Approved           bool
	Reason             string
	Line, Source       string
}

// ToolOutputDenied closes the tool part of a call the owner denied; the tool never ran.
type ToolOutputDenied struct{ CallID string }

// Status is a data-status line. Label is localized text shown verbatim; Key is the machine name of the few statuses the
// UI recognises (a dropped MCP server), empty otherwise.
type Status struct {
	Label string
	Key   StatusKey
}

type SourceDocument struct {
	SourceID, Title, FileName string
	Locator                   CitationLocator
}

type TextStart struct{ ID string }

type TextDelta struct{ ID, Delta string }

type TextEnd struct{ ID string }

type CitationFlags struct{ Flags []CitationFlag }

// CitationRegenerated is the answer the run wrote again after flagging its citations (M6 6.2-3, R10). It is an extra
// part: the flagged answer's own text is never edited. FlagsAfter is the flag count of the new text; when the re-check
// could not run it equals FlagsBefore, because nothing is known to have improved.
type CitationRegenerated struct {
	Text                    string
	FlagsBefore, FlagsAfter int
}

type Compaction struct{ SummarizedTurns int }

type Steer struct{ Text string }

type Usage struct{ RunUsage }

// Error is sent after the stream has started; failures before it are plain HTTP errors (R5).
type Error struct{ Code, Message string }

// Finish ends a run that was not a failure. Cancelled marks a user Stop, which the stream shows like an answer but
// the worker's logs and metrics must tell apart; Parked marks a run that waits for the owner's approval of an `ask`
// tool, which the stream also shows as a plain finish.
type Finish struct {
	Cancelled bool `json:",omitempty"`
	Parked    bool `json:",omitempty"`
}

func (Start) isEvent()                {}
func (ReasoningStart) isEvent()       {}
func (ReasoningDelta) isEvent()       {}
func (ReasoningEnd) isEvent()         {}
func (ToolInputAvailable) isEvent()   {}
func (ToolOutputAvailable) isEvent()  {}
func (ToolOutputError) isEvent()      {}
func (ToolApprovalRequest) isEvent()  {}
func (ToolApprovalResponse) isEvent() {}
func (ToolOutputDenied) isEvent()     {}
func (Status) isEvent()               {}
func (SourceDocument) isEvent()       {}
func (TextStart) isEvent()            {}
func (TextDelta) isEvent()            {}
func (TextEnd) isEvent()              {}
func (CitationFlags) isEvent()        {}
func (CitationRegenerated) isEvent()  {}
func (Compaction) isEvent()           {}
func (Steer) isEvent()                {}
func (Usage) isEvent()                {}
func (Error) isEvent()                {}
func (Finish) isEvent()               {}

// SourceIDPrefix starts every source id of an answer (S1, S2, …); MetadataNamespace is the key of core's own part
// metadata in a UIMessage. Readers of stored and streamed answers use the same two.
const (
	SourceIDPrefix    = "S"
	MetadataNamespace = "thomas"
)
