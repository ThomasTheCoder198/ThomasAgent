package model

import (
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// Source is one `source-document` part of the stream, joined with the block text of the `kb_search` result it
// cites, so the quote rule can look inside the evidence the model really saw.
type Source struct {
	ID         string
	FileName   string
	PageStart  int
	PageEnd    int
	BlockTexts []string
	// BlockLabels are the `[n.k]` labels of BlockTexts, one each: the form the model cites a block with.
	BlockLabels []string
}

// CitationFlag is one `data-citations` flag: a claim whose cited source did not support it.
type CitationFlag struct {
	SourceID    string
	Claim       string
	Probability float64
}

// Turn is what one chat request produced, read as a black box from the stream and the Run Inspector.
type Turn struct {
	RunID  uuid.UUID
	Answer string
	// Regenerated is the text of the `data-citation-regenerated` part (M6 6.2-3), empty when the run sent none. Answer
	// stays the flagged text the run streamed.
	Regenerated  string
	Sources      []Source
	Flags        []CitationFlag
	Route        string
	Confidence   float64
	DurationMs   int64
	FinishReason string
	// ToolErrorCodes are the catalog codes of the turn's tool-output-error parts: a turn can finish with an answer
	// although a kb_search inside it failed, and then it was answered on less evidence (R-8q).
	ToolErrorCodes []errors.Code
}

// Pair is one cited claim and the source text it cites, for citation precision.
type Pair struct {
	Claim    string
	Evidence string
}
