package model

import (
	"encoding/json"

	"github.com/firebase/genkit/go/ai"
	"github.com/google/uuid"
)

// ParkedRunVersion is the layout of runs.pending_approval; a continuation refuses a version it does not know.
const ParkedRunVersion = 1

// ParkedRun is the state of a run that waits for the owner's approval (runs.pending_approval, M3a R1). It holds what
// the continuation needs to go on with the same loop: the model's messages of this run (the last one asked for the
// tools), the responses the `auto` calls already produced, and the counters the chain shares.
type ParkedRun struct {
	Version int `json:"version"`
	// Messages are the messages this run produced, ending with the model message that holds the tool requests. The
	// prompt and the history are rebuilt from the conversation, so they are not stored.
	Messages []*ai.Message `json:"messages"`
	// PartialResponses has one slot per tool request of the last model message, in request order. A nil slot is a call
	// that waits for the owner: the continuation fills it with the tool's response or the denial.
	PartialResponses []*ai.Part `json:"partialResponses"`
	// Sources is the run-wide source numbering as the run left it (opaque to this package), and NextSource the source
	// counter: the number of the last source handed out, so the next new one is NextSource+1.
	Sources    json.RawMessage `json:"sources,omitempty"`
	NextSource int             `json:"nextSource"`
	// StepsUsed and ChainCostUSD carry the chain's step count and priced cost, so MaxSteps and the run cap bound the
	// whole chain and not each run (R6).
	StepsUsed    int     `json:"stepsUsed"`
	ChainCostUSD float64 `json:"chainCostUsd"`
	// OriginRunID is the run that first asked: its id keeps the App's Idempotency-Key the same across the park (R12).
	OriginRunID uuid.UUID `json:"originRunId"`
}
