package model

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Labels the owner gives an answer when adding it to the eval dataset (CHECK constraint of eval_candidates).
const (
	LabelGood        = "good"
	LabelBad         = "bad"
	LabelNeedsReview = "needs_review"
)

// ValidLabel reports whether label is one of the three the table accepts.
func ValidLabel(label string) bool {
	switch label {
	case LabelGood, LabelBad, LabelNeedsReview:
		return true
	default:
		return false
	}
}

// CandidateInput is everything a client may send: a label and a note. The content of the candidate is read from the
// stored conversation, never from the request.
type CandidateInput struct {
	Label string
	Note  string
}

// CandidateSource is one source-document part of the answer, as the Inspector UI shows it.
type CandidateSource struct {
	Title            string          `json:"title"`
	Filename         string          `json:"filename"`
	ProviderMetadata json.RawMessage `json:"providerMetadata,omitempty"`
}

// Candidate is a copy of one answered turn, tied to its conversation, waiting for the owner to label it.
// TenantID is text (organizations.id), not a uuid.
type Candidate struct {
	ID, UserID, RunID, ConversationID uuid.UUID
	TenantID                          string
	Question, Answer                  string
	History                           []HistoryTurn
	Sources                           []CandidateSource
	Label, Note                       string
	CreatedAt                         time.Time
	// Created is not stored: Add sets it so the controller can answer 201 for a new row and 200 for a repeat.
	Created bool
}

// CandidateCursor is the keyset position of a list page: the last row of the previous page.
type CandidateCursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// ExportLine is one line of the export-candidates file: a schema-v2 golden item the owner completes by hand
// (category, expectedAnswer, expected). The model's own answer is deliberately not copied, so a wrong answer can
// never become the expected one; the label and note travel in Note.
type ExportLine struct {
	ID             string        `json:"id"`
	Question       string        `json:"question"`
	History        []HistoryTurn `json:"history"`
	ExpectedAnswer string        `json:"expectedAnswer"`
	Expected       []Expected    `json:"expected"`
	Note           string        `json:"note"`
}

const (
	exportIDPrefix  = "c-"
	exportIDLength  = 8
	exportNoteLabel = "label="
	exportNoteJoin  = "; "
)

// NewExportLine builds the line for c; the id is c-<first 8 characters of the candidate uuid>.
func NewExportLine(c Candidate) ExportLine {
	history := c.History
	if history == nil {
		history = []HistoryTurn{}
	}
	note := exportNoteLabel + c.Label
	if c.Note != "" {
		note += exportNoteJoin + c.Note
	}
	return ExportLine{ID: exportIDPrefix + c.ID.String()[:exportIDLength], Question: c.Question, History: history, Expected: []Expected{}, Note: note}
}
