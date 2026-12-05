package dto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/costmask"
)

// emptyDetail is what a step from before M4 shows: the object, never null.
var emptyDetail = json.RawMessage(`{}`)

// RunInspection is the response of the Run Inspector route (contract RunInspection).
type RunInspection struct {
	Run           InspectedRun    `json:"run"`
	Steps         []InspectedStep `json:"steps"`
	UnpricedCalls int64           `json:"unpricedCalls"`
}

type InspectedRun struct {
	ID                 uuid.UUID `json:"id"`
	ConversationID     uuid.UUID `json:"conversationId"`
	AssistantMessageID string    `json:"assistantMessageId"`
	Status             string    `json:"status"`
	Route              string    `json:"route"`
	ModelRef           string    `json:"modelRef"`
	ErrorCode          string    `json:"errorCode"`
	InputTokens        int64     `json:"inputTokens"`
	OutputTokens       int64     `json:"outputTokens"`
	// Cost marshals null for an unpriced run; a caller without usage.read gets no key (omitzero, RBAC D12).
	Cost       costmask.Cost `json:"costUsd,omitzero"`
	StartedAt  time.Time     `json:"startedAt"`
	FinishedAt *time.Time    `json:"finishedAt"`
	RequestID  string        `json:"requestId"`
	// ResumedFromRunID and ResumedByRunID link the runs of one approval chain (M3a R1); null when the run is not part of one.
	ResumedFromRunID *uuid.UUID `json:"resumedFromRunId"`
	ResumedByRunID   *uuid.UUID `json:"resumedByRunId"`
}

type InspectedStep struct {
	Step         int       `json:"step"`
	Kind         string    `json:"kind"`
	Name         string    `json:"name"`
	Outcome      string    `json:"outcome"`
	ErrorCode    string    `json:"errorCode"`
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	DurationMS   int64     `json:"durationMs"`
	StartedAt    time.Time `json:"startedAt"`
	// Detail is the stored metadata, passed through as it is (R7).
	Detail     json.RawMessage `json:"detail"`
	Cost       costmask.Cost   `json:"costUsd,omitzero"`
	CostSource string          `json:"costSource"`
	Calls      int             `json:"calls"`
	Attempts   int             `json:"attempts"`
	TraceURL   string          `json:"traceUrl"`
}

func NewRunInspection(inspection model.Inspection) RunInspection {
	seeMoney := !inspection.CostHidden
	steps := make([]InspectedStep, 0, len(inspection.Steps))
	for _, step := range inspection.Steps {
		steps = append(steps, newInspectedStep(step, seeMoney))
	}
	return RunInspection{Run: newInspectedRun(inspection.Run, inspection.ResumedByRunID, seeMoney), Steps: steps, UnpricedCalls: inspection.UnpricedCalls}
}

func newInspectedRun(run convmodel.Run, resumedBy *uuid.UUID, seeMoney bool) InspectedRun {
	return InspectedRun{ID: run.ID, ConversationID: run.ConversationID, AssistantMessageID: run.AssistantMessageID, Status: string(run.Status),
		Route: run.Route, ModelRef: run.ModelRef, ErrorCode: run.ErrorCode, InputTokens: run.InputTokens, OutputTokens: run.OutputTokens,
		Cost: costmask.Mask(run.CostUSD, seeMoney), StartedAt: run.StartedAt, FinishedAt: run.FinishedAt, RequestID: run.RequestID,
		ResumedFromRunID: run.ResumedFromRunID, ResumedByRunID: resumedBy}
}

func newInspectedStep(step model.InspectedStep, seeMoney bool) InspectedStep {
	detail := step.Detail
	if len(detail) == 0 {
		detail = emptyDetail
	}
	return InspectedStep{Step: step.Step, Kind: string(step.Kind), Name: step.Name, Outcome: string(step.Outcome), ErrorCode: step.ErrorCode,
		InputTokens: step.InputTokens, OutputTokens: step.OutputTokens, DurationMS: step.DurationMS, StartedAt: step.StartedAt, Detail: detail,
		Cost: costmask.Mask(step.CostUSD, seeMoney), CostSource: step.CostSource, Calls: step.Calls, Attempts: step.Attempts, TraceURL: step.TraceURL}
}
