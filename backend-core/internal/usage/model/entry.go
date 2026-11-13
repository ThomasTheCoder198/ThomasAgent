package model

import (
	"time"

	"github.com/google/uuid"
)

// CostSource says where an Entry's cost came from (R3).
type CostSource string

const (
	CostSourceProvider   CostSource = "provider"
	CostSourcePriceTable CostSource = "price_table"
	CostSourceUnknown    CostSource = "unknown"
)

// The two outcomes the llm_usage CHECK constraint allows.
const (
	OutcomeSuccess = "success"
	OutcomeError   = "error"
)

// Entry is one LLM call on the ledger. CostUSD is nil when the cost is unknown: a missing price is never stored as 0.
type Entry struct {
	CallKey         string
	TenantID        string
	RunID           *uuid.UUID
	ConversationID  *uuid.UUID
	Step            int
	Provider        string
	ModelRef        string
	Role            string
	ProviderID      *uuid.UUID
	InputTokens     int64
	OutputTokens    int64
	CachedTokens    int64
	ReasoningTokens int64
	Attempts        int
	CostUSD         *float64
	CostSource      CostSource
	Outcome         string
	ErrorCode       string
	DurationMS      int64
	TTFTMS          int64
	RequestID       string
	CreatedAt       time.Time
	// WidgetID and VisitorID mark the calls of a widget run (R14). The ledger has no foreign key to the visitor, so an
	// erase or purge never deletes a cost row; the insert stores a NULL visitor when the visitor is already gone.
	WidgetID  *uuid.UUID
	VisitorID string
	// MCPKeyID marks the calls of an MCP run. Like the widget, the ledger has no foreign key to the key, so deleting
	// a key or purging its conversations never deletes a cost row.
	MCPKeyID *uuid.UUID
}
