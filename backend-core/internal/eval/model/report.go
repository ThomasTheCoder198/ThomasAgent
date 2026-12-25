package model

import "encoding/json"

// The report envelope of the index ("Report envelope"); the e2e runner writes kind "e2e".
const (
	ReportSchema            = "m6-report/1"
	ReportKindE2E           = "e2e"
	ReportKindRetrieval     = "retrieval"
	ReportKindIncompleteE2E = "e2e-incomplete"
	CostSourceLedger        = "ledger"

	MetricRecall5         = "recall@5"
	MetricRecall8         = "recall@8"
	MetricMRR             = "mrr"
	MetricLocatorAccuracy = "locatorAccuracy"
	MetricNoEvidenceRate  = "noEvidenceRate"
	MetricFaithfulness    = "faithfulness"
	MetricCitationPrec    = "citationPrecision"
	MetricAnswerRelevance = "answerRelevance"
	MetricAnswerCorrect   = "answerCorrectness"
	MetricRouterFastPrec  = "routerFastPrecision"

	OutcomeScored        = "scored"
	OutcomeSkippedBudget = "skipped_budget"
	OutcomeSkippedNotRun = "skipped_not_run"
	// OutcomeSkippedDegraded is an item whose final turn still had a retryable tool error after its retries (R-8q).
	OutcomeSkippedDegraded = "skipped_degraded"
	OutcomeError           = "error"

	SliceKindCategory = "category"
	SliceKindLang     = "lang"
	SliceKindFormat   = "format"
	SliceKindSubtype  = "subtype"
	SliceKindStyle    = "style"
	sliceSeparator    = ":"
)

// SliceKey is the report's key of one slice, `kind:value`.
func SliceKey(kind, value string) string { return kind + sliceSeparator + value }

// JudgeMetrics are the four judged metrics, one judge call each per repeat.
var JudgeMetrics = []string{MetricFaithfulness, MetricCitationPrec, MetricAnswerRelevance, MetricAnswerCorrect}

// ItemScore is one item's score of a metric.
type ItemScore struct {
	ID    string  `json:"id"`
	Score float64 `json:"score"`
}

// Metric is one entry of `metrics`. Value is null when no item applies. Set-level metrics carry no perItem.
// PerItem is the mean of an item's judge repeats; Runs[r] is the mean of repeat r over the same ids (an applicable item
// that was not judged counts 0 in every run); Value is the mean of Runs, so it equals the mean of PerItem.
type Metric struct {
	Value    *float64    `json:"value"`
	N        int         `json:"n"`
	Runs     []float64   `json:"runs,omitempty"`
	PerItem  []ItemScore `json:"perItem,omitempty"`
	SetLevel bool        `json:"setLevel,omitempty"`
}

// SliceMetric is the display value of one metric on one slice.
type SliceMetric struct {
	Value *float64 `json:"value"`
	N     int      `json:"n"`
}

// Counts: Items in the set, Scored by the runner, SkippedFollowUp is always 0 for e2e (A3 runs live), SkippedDegraded
// the items left out because their answer was built on a failed tool call (R-8q).
type Counts struct {
	Items           int `json:"items"`
	Scored          int `json:"scored"`
	SkippedFollowUp int `json:"skippedFollowUp"`
	SkippedDegraded int `json:"skippedDegraded"`
}

// Priced counts the priced calls by source (R22).
type Priced struct {
	Provider int `json:"provider"`
	Price    int `json:"price"`
}

// Cost: PerRunUSD is the scored runs' ledger sum divided by the scored count; judge rows and warm-up runs are
// reported apart so they never enter it (R7).
type Cost struct {
	PerRunUSD     float64 `json:"perRunUsd"`
	UnpricedCalls int     `json:"unpricedCalls"`
	Priced        Priced  `json:"priced"`
	JudgeCostUSD  float64 `json:"judgeCostUsd"`
	WarmupCostUSD float64 `json:"warmupCostUsd"`
	// RetryCostUSD is what the chats of retried (failed) attempts cost; like warm-up it is not part of PerRunUSD.
	RetryCostUSD float64 `json:"retryCostUsd"`
	CachedShare  float64 `json:"cachedShare"`
}

type Latency struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
}

// ItemOutcome is the per-item record of the report: what happened and, for a scored item, how.
type ItemOutcome struct {
	ID      string         `json:"id"`
	Outcome map[string]any `json:"outcome"`
}

// Report is the e2e report. Incomplete is set when a budget limit ended the loop; SkippedIDs lists the items that
// were not scored then, and the report must never look like a normal one.
type Report struct {
	Schema      string                            `json:"schema"`
	Kind        string                            `json:"kind"`
	Label       string                            `json:"label"`
	GeneratedAt string                            `json:"generatedAt"`
	SetSha256   string                            `json:"setSha256"`
	Toggles     map[string]string                 `json:"toggles"`
	CostSource  string                            `json:"costSource"`
	Incomplete  bool                              `json:"incomplete"`
	SkippedIDs  []string                          `json:"skipped"`
	Counts      Counts                            `json:"counts"`
	Metrics     map[string]Metric                 `json:"metrics"`
	Slices      map[string]map[string]SliceMetric `json:"slices"`
	SliceIDs    map[string][]string               `json:"sliceIds"`
	Measures    json.RawMessage                   `json:"measures,omitempty"`
	Cost        Cost                              `json:"cost"`
	LatencyMs   Latency                           `json:"latencyMs"`
	Items       []ItemOutcome                     `json:"items"`
}

// RunInput is one `core eval run`. AgentID is the Agent the questions go to; Measures is the paired retrieval
// report's measures block, copied as it is (index R19).
type RunInput struct {
	Items          []Item
	Repeats        int
	Label          string
	SetSha256      string
	AgentID        string
	OrgID          string
	Toggles        map[string]string
	BaselineRunUSD float64
	Measures       json.RawMessage
	// ScoreRegenerated judges the regenerated answer (M6 6.2-3) of an item whose run sent one, instead of the flagged
	// answer; retrieval metrics and the report's other fields keep reading the answer as streamed.
	ScoreRegenerated bool
	// CitationPairsOut collects cited pairs from scored A2/A6 turns for an opt-in, local sweep input.
	CitationPairsOut *[]Pair
}

// JudgeKeyPrefix starts every judge ledger call key; a run's judge spend is read back by it.
const JudgeKeyPrefix = "eval-judge:"
