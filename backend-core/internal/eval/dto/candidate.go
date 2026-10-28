package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

// AddCandidateRequest is all a client may send: the question, history, answer and sources are read from the stored
// conversation, so unknown fields (a client-supplied answer) are rejected by the decoder.
type AddCandidateRequest struct {
	Label string `json:"label"`
	Note  string `json:"note"`
}

func (r AddCandidateRequest) Input() model.CandidateInput {
	return model.CandidateInput{Label: r.Label, Note: r.Note}
}

// CandidateResponse answers POST …/eval-candidate.
type CandidateResponse struct {
	ID        uuid.UUID `json:"id"`
	RunID     uuid.UUID `json:"runId"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"createdAt"`
}

func NewCandidateResponse(c model.Candidate) CandidateResponse {
	return CandidateResponse{ID: c.ID, RunID: c.RunID, Label: c.Label, CreatedAt: c.CreatedAt}
}

// CandidateItemResponse is one row of GET …/eval-candidates.
type CandidateItemResponse struct {
	ID             uuid.UUID `json:"id"`
	RunID          uuid.UUID `json:"runId"`
	ConversationID uuid.UUID `json:"conversationId"`
	Question       string    `json:"question"`
	Answer         string    `json:"answer"`
	Label          string    `json:"label"`
	Note           string    `json:"note"`
	CreatedAt      time.Time `json:"createdAt"`
}

func NewCandidateItemResponses(list []model.Candidate) []CandidateItemResponse {
	out := make([]CandidateItemResponse, 0, len(list))
	for _, c := range list {
		out = append(out, CandidateItemResponse{ID: c.ID, RunID: c.RunID, ConversationID: c.ConversationID, Question: c.Question,
			Answer: c.Answer, Label: c.Label, Note: c.Note, CreatedAt: c.CreatedAt})
	}
	return out
}
