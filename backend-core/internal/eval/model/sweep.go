package model

// The Jev sweep (spike 4b): what the router and the citation check would do at each threshold, measured on the
// golden set. It is its own report kind: it is never compared by `ragx eval compare`.
const (
	SweepSchema = "m6-sweep/1"
	SweepKind   = "jev-sweep"
	// JudgeSupportedAt is the judge score from which one (claim, evidence) pair counts as supported.
	JudgeSupportedAt = 0.5
	citationFlag03   = 0.3
	citationFlag04   = 0.4
	citationFlag05   = 0.5
	citationFlag06   = 0.6
	citationFlag07   = 0.7
)

// CitationFlagGrid is the CORE_CHAT_CITATION_FLAG_BELOW values the agreement is counted at (brief 6.1-6).
func CitationFlagGrid() []float64 {
	return []float64{citationFlag03, citationFlag04, citationFlag05, citationFlag06, citationFlag07}
}

// RoutePoint is the router at one threshold. A fast route is taken when Jev is calibrated, confident at the
// threshold and says smalltalk or out_of_scope; it is correct for A1 and A4 items and a KB misroute for any other.
type RoutePoint struct {
	Threshold   float64 `json:"threshold"`
	FastTaken   int     `json:"fastTaken"`
	FastCorrect int     `json:"fastCorrect"`
	Precision   float64 `json:"precision"`
	A1A4Recall  float64 `json:"a1a4Recall"`
	KBMisrouted int     `json:"kbMisrouted"`
}

// CitationPoint is the citation check at one CORE_CHAT_CITATION_FLAG_BELOW: Jev flags a pair when its support
// probability is under FlagBelow; the judge's verdict is the reference.
type CitationPoint struct {
	FlagBelow      float64 `json:"flagBelow"`
	Flagged        int     `json:"flagged"`
	Agreement      float64 `json:"agreement"`
	FalseFlagRate  float64 `json:"falseFlagRate"`
	MissedFlagRate float64 `json:"missedFlagRate"`
}

type CitationAgreement struct {
	Pairs     int             `json:"pairs"`
	Supported int             `json:"supported"`
	Points    []CitationPoint `json:"points"`
}

// SweepResult: Route is empty when the sweep was refused; Latency is Jev's route call, per call.
type SweepResult struct {
	Items     int               `json:"items"`
	Route     []RoutePoint      `json:"route"`
	LatencyMs Latency           `json:"latencyMs"`
	Citation  CitationAgreement `json:"citation"`
}

// SweepReport is the file `core eval jev-sweep` writes; it carries ids and numbers only, never question text.
type SweepReport struct {
	Schema      string      `json:"schema"`
	Kind        string      `json:"kind"`
	GeneratedAt string      `json:"generatedAt"`
	SetSha256   string      `json:"setSha256"`
	Result      SweepResult `json:"result"`
}
