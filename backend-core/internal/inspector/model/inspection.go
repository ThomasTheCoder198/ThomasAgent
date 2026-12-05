package model

import (
	"github.com/google/uuid"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

// The values of InspectedStep.CostSource: the ledger's own sources, "mixed" when a step's calls disagree, and ""
// when the step has no ledger row.
const (
	CostSourceProvider   = string(usagemodel.CostSourceProvider)
	CostSourcePriceTable = string(usagemodel.CostSourcePriceTable)
	CostSourceUnknown    = string(usagemodel.CostSourceUnknown)
	CostSourceMixed      = "mixed"
	CostSourceNone       = ""
)

// Inspection is one run with its steps and the ledger rows joined to them by step number (R13).
type Inspection struct {
	Run convmodel.Run
	// ResumedByRunID is the continuation of this run when it parked on an approval and was resumed (M3a R1): the Inspector
	// follows the chain through it and Run.ResumedFromRunID, so a run is fully visible although the message shows the last.
	ResumedByRunID *uuid.UUID
	Steps          []InspectedStep
	// UnpricedCalls counts every unpriced ledger row of the run, also a row whose step was never recorded.
	UnpricedCalls int64
	// CostHidden is set for a caller without usage.read (RBAC D12): every amount is cleared here and the response
	// omits the costUsd keys. Tokens, durations and steps stay.
	CostHidden bool
}

// InspectedStep is a run step plus what its model calls cost. Detail stays metadata only (R7).
type InspectedStep struct {
	convmodel.RunStep
	// CostUSD sums the step's priced rows; nil when none is priced (never 0 for unknown).
	CostUSD    *float64
	CostSource string
	// Calls is the ledger rows on the step and Attempts the sum of their attempts.
	Calls, Attempts int
	// TraceURL is the Phoenix link of the step's ragx trace (R8); empty without CORE_PHOENIX_URL or a trace id.
	TraceURL string
}
