package config

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

type RetryConfig struct {
	MaxAttempts int           `env:"MAX_ATTEMPTS"`
	BaseDelay   time.Duration `env:"BASE_DELAY"`
	MaxDelay    time.Duration `env:"MAX_DELAY"`
}

type OrganizationDeleteConfig struct {
	BatchSize int           `env:"BATCH_SIZE"`
	Retention time.Duration `env:"RETENTION"`
	Interval  time.Duration `env:"INTERVAL"`
	Timeout   time.Duration `env:"TIMEOUT"`
}

type BreakerConfig struct {
	FailureThreshold uint32        `env:"FAILURE_THRESHOLD"`
	OpenTimeout      time.Duration `env:"OPEN_TIMEOUT"`
	HalfOpenMaxCalls uint32        `env:"HALF_OPEN_MAX_CALLS"`
}

type ConsumerConfig struct {
	MaxDeliveries     int           `env:"MAX_DELIVERIES"`
	VisibilityTimeout time.Duration `env:"VISIBILITY_TIMEOUT"`
	BlockTimeout      time.Duration `env:"BLOCK_TIMEOUT"`
	BatchSize         int64         `env:"BATCH_SIZE"`
}

type OutboxRelayConfig struct {
	BatchSize    int           `env:"BATCH_SIZE"`
	PollInterval time.Duration `env:"POLL_INTERVAL"`
	// StreamMaxLen caps the entries each outbox stream keeps once acknowledged (XADD MAXLEN ~).
	StreamMaxLen int64 `env:"STREAM_MAX_LEN"`
}

type WorkerConfig struct {
	Addr            string        `env:"ADDR"`
	DrainTimeout    time.Duration `env:"DRAIN_TIMEOUT"`
	ChatConcurrency int           `env:"CHAT_CONCURRENCY"`
}

func (c WorkerConfig) validate() []error {
	var errs []error
	if c.Addr == "" {
		errs = append(errs, errors.New("CORE_WORKER_ADDR must be set"))
	}
	if c.DrainTimeout <= 0 {
		errs = append(errs, errors.New("CORE_WORKER_DRAIN_TIMEOUT must be > 0"))
	}
	if c.ChatConcurrency < 1 {
		errs = append(errs, errors.New("CORE_WORKER_CHAT_CONCURRENCY must be >= 1"))
	}
	return errs
}

// ChatConfig tunes the chat run that executes in the worker (amendment W). 2b-4 adds the loop's own CORE_CHAT_* keys here.
type ChatConfig struct {
	RunDeadline          time.Duration `env:"RUN_DEADLINE"`
	FinishTimeout        time.Duration `env:"FINISH_TIMEOUT"`
	JobVisibilityTimeout time.Duration `env:"JOB_VISIBILITY_TIMEOUT"`
	RunLease             time.Duration `env:"RUN_LEASE"`
	RunHeartbeatTimeout  time.Duration `env:"RUN_HEARTBEAT_TIMEOUT"`
	RunStreamMaxEvents   int           `env:"RUN_STREAM_MAX_EVENTS"`
	RunStreamMaxBytes    int64         `env:"RUN_STREAM_MAX_BYTES"`
	RunStreamGrace       time.Duration `env:"RUN_STREAM_GRACE"`
	RelayStatusCheck     time.Duration `env:"RELAY_STATUS_CHECK"`
	// HousekeepingTimeout bounds one compaction summary page or title call; a slower one is skipped, never failing the run.
	HousekeepingTimeout time.Duration `env:"HOUSEKEEPING_TIMEOUT"`

	// The run loop's own tunables (plan M2b, index Global Constraints).
	MaxSteps            int     `env:"MAX_STEPS"`
	HistoryTurns        int     `env:"HISTORY_TURNS"`
	CompactionRatio     float64 `env:"COMPACTION_RATIO"`
	CompactionKeepTurns int     `env:"COMPACTION_KEEP_TURNS"`
	// CompactionMaxPages bounds the summary calls of one compaction; each page is HistoryTurns turns (B2-5).
	CompactionMaxPages int     `env:"COMPACTION_MAX_PAGES"`
	RouterThreshold    float64 `env:"ROUTER_THRESHOLD"`
	// RouterThresholdSmalltalk and RouterThresholdOutOfScope override RouterThreshold for one fast route; 0 = unset (M6 6.2-1).
	RouterThresholdSmalltalk  float64 `env:"ROUTER_THRESHOLD_SMALLTALK"`
	RouterThresholdOutOfScope float64 `env:"ROUTER_THRESHOLD_OUT_OF_SCOPE"`
	RouterEnabled             bool    `env:"ROUTER_ENABLED"`
	CitationCheckEnabled      bool    `env:"CITATION_CHECK_ENABLED"`
	CitationFlagBelow         float64 `env:"CITATION_FLAG_BELOW"`
	CitationMaxPairs          int     `env:"CITATION_MAX_PAIRS"`
	// CitationEvidenceMaxRunes bounds the blocks of a source cited as [n], like a KB block is bounded; a block named [n.k] is
	// always sent whole. 0 sends everything whole.
	CitationEvidenceMaxRunes int `env:"CITATION_EVIDENCE_MAX_RUNES"`
	ToolOutputMaxChars       int `env:"TOOL_OUTPUT_MAX_CHARS"`
	TitleMaxRunes            int `env:"TITLE_MAX_RUNES"`
	MessageMaxRunes          int `env:"MESSAGE_MAX_RUNES"`
	SteerMaxPending          int `env:"STEER_MAX_PENDING"`
	SteerMaxRunes            int `env:"STEER_MAX_RUNES"`
	DefaultContextWindow     int `env:"DEFAULT_CONTEXT_WINDOW"`
	MaxParallelTools         int `env:"MAX_PARALLEL_TOOLS"`
	// MaxTools caps the tools one Agent offers the model: the KB tools plus every enabled App tool (M3a R17).
	MaxTools               int `env:"MAX_TOOLS"`
	MaxToolCallsPerStep    int `env:"MAX_TOOL_CALLS_PER_STEP"`
	MaxOutputTokens        int `env:"MAX_OUTPUT_TOKENS"`
	TitleMaxOutputTokens   int `env:"TITLE_MAX_OUTPUT_TOKENS"`
	SummaryMaxOutputTokens int `env:"SUMMARY_MAX_OUTPUT_TOKENS"`
	// FollowUpRewriteEnabled lets chat.fast turn a context-dependent follow-up into a standalone search hint (M6 6.2-2);
	// off until the measure is accepted. FollowUpMaxOutputTokens caps that one call.
	FollowUpRewriteEnabled  bool `env:"FOLLOWUP_REWRITE_ENABLED"`
	FollowUpMaxOutputTokens int  `env:"FOLLOWUP_MAX_OUTPUT_TOKENS"`
	// CitationRegenerateEnabled lets a run that flagged its own citations write the answer once more as an extra
	// message part (M6 6.2-3, R10); off until the measure is accepted. CitationRegenerateMax bounds those rewrites per run.
	CitationRegenerateEnabled bool `env:"CITATION_REGENERATE_ENABLED"`
	CitationRegenerateMax     int  `env:"CITATION_REGENERATE_MAX"`
}

// The two routes the pre-router can answer without tools; the chat service uses these names for its own route set.
const (
	RouteSmalltalk  = "smalltalk"
	RouteOutOfScope = "out_of_scope"
)

// RouterThresholdFor is the confidence a decider verdict for route needs to take the fast path: the route's own
// threshold when it is set (> 0), else the global RouterThreshold.
func (c ChatConfig) RouterThresholdFor(route string) float64 {
	var own float64
	switch route {
	case RouteSmalltalk:
		own = c.RouterThresholdSmalltalk
	case RouteOutOfScope:
		own = c.RouterThresholdOutOfScope
	}
	if own > 0 {
		return own
	}
	return c.RouterThreshold
}

// HeartbeatDivisor makes the heartbeat fire three times per lease, so one missed beat does not lose the run.
const HeartbeatDivisor = 3

func (c ChatConfig) validate() []error {
	var errs []error
	if c.HousekeepingTimeout <= 0 {
		errs = append(errs, errors.New("CORE_CHAT_HOUSEKEEPING_TIMEOUT must be > 0"))
	}
	if c.RunDeadline <= 0 || c.FinishTimeout <= 0 {
		errs = append(errs, errors.New("CORE_CHAT_RUN_DEADLINE and CORE_CHAT_FINISH_TIMEOUT must be > 0"))
	}
	if c.JobVisibilityTimeout <= 0 || c.JobVisibilityTimeout <= c.RunDeadline+c.FinishTimeout {
		errs = append(errs, errors.New("CORE_CHAT_JOB_VISIBILITY_TIMEOUT must be > CORE_CHAT_RUN_DEADLINE + CORE_CHAT_FINISH_TIMEOUT"))
	}
	errs = append(errs, c.validateLeaseAndStream()...)
	return append(errs, c.validateLoop()...)
}

func (c ChatConfig) validateLoop() []error {
	var errs []error
	positives := []int{c.MaxSteps, c.HistoryTurns, c.CompactionKeepTurns, c.CompactionMaxPages, c.CitationMaxPairs, c.ToolOutputMaxChars,
		c.TitleMaxRunes, c.MessageMaxRunes, c.SteerMaxPending, c.SteerMaxRunes, c.DefaultContextWindow,
		c.MaxParallelTools, c.MaxTools, c.MaxToolCallsPerStep, c.MaxOutputTokens, c.TitleMaxOutputTokens, c.SummaryMaxOutputTokens,
		c.FollowUpMaxOutputTokens, c.CitationRegenerateMax}
	if slices.Min(positives) < 1 {
		errs = append(errs, errors.New("CORE_CHAT_* counts and sizes must be >= 1"))
	}
	if c.CompactionRatio <= 0 || c.CompactionRatio > 1 {
		errs = append(errs, errors.New("CORE_CHAT_COMPACTION_RATIO must be in (0, 1]"))
	}
	return append(errs, c.validateThresholds()...)
}

// validateThresholds checks the router and citation probabilities; each must be in [0, 1].
func (c ChatConfig) validateThresholds() []error {
	var errs []error
	if c.RouterThreshold < 0 || c.RouterThreshold > 1 {
		errs = append(errs, errors.New("CORE_CHAT_ROUTER_THRESHOLD must be in [0, 1]"))
	}
	if c.RouterThresholdSmalltalk < 0 || c.RouterThresholdSmalltalk > 1 {
		errs = append(errs, errors.New("CORE_CHAT_ROUTER_THRESHOLD_SMALLTALK must be in [0, 1]"))
	}
	if c.RouterThresholdOutOfScope < 0 || c.RouterThresholdOutOfScope > 1 {
		errs = append(errs, errors.New("CORE_CHAT_ROUTER_THRESHOLD_OUT_OF_SCOPE must be in [0, 1]"))
	}
	if c.CitationFlagBelow < 0 || c.CitationFlagBelow > 1 {
		errs = append(errs, errors.New("CORE_CHAT_CITATION_FLAG_BELOW must be in [0, 1]"))
	}
	return errs
}

func (c ChatConfig) validateLeaseAndStream() []error {
	var errs []error
	if c.RunLease <= 0 || c.RunHeartbeatTimeout <= 0 {
		errs = append(errs, errors.New("CORE_CHAT_RUN_LEASE and CORE_CHAT_RUN_HEARTBEAT_TIMEOUT must be > 0"))
	} else if c.RunHeartbeatTimeout >= c.RunLease/HeartbeatDivisor {
		errs = append(errs, errors.New("CORE_CHAT_RUN_HEARTBEAT_TIMEOUT must be shorter than a third of CORE_CHAT_RUN_LEASE"))
	}
	if c.RunStreamMaxEvents < 1 || c.RunStreamMaxBytes < 1 {
		errs = append(errs, errors.New("CORE_CHAT_RUN_STREAM_MAX_EVENTS and CORE_CHAT_RUN_STREAM_MAX_BYTES must be >= 1"))
	}
	if c.RunStreamGrace <= 0 || c.RelayStatusCheck <= 0 {
		errs = append(errs, errors.New("CORE_CHAT_RUN_STREAM_GRACE and CORE_CHAT_RELAY_STATUS_CHECK must be > 0"))
	}
	return errs
}

// BudgetConfig seeds the cost caps (D4): they apply until the operator saves limits in Settings. MaxUSD bounds every
// cap and override that is set later. OrgDailyUSD and OrgRunUSD (M6 6.2-5) seed every org that has not saved limits of
// its own; 0 leaves "no org cap", so only the platform caps apply.
type BudgetConfig struct {
	DailyUSD    float64 `env:"DAILY_USD"`
	RunUSD      float64 `env:"RUN_USD"`
	MaxUSD      float64 `env:"MAX_USD"`
	OrgDailyUSD float64 `env:"ORG_DAILY_USD"`
	OrgRunUSD   float64 `env:"ORG_RUN_USD"`
}

func (c BudgetConfig) validate() []error {
	var errs []error
	if c.MaxUSD <= 0 {
		errs = append(errs, errors.New("CORE_BUDGET_MAX_USD must be > 0"))
	}
	if c.DailyUSD <= 0 || c.DailyUSD > c.MaxUSD {
		errs = append(errs, errors.New("CORE_BUDGET_DAILY_USD must be > 0 and <= CORE_BUDGET_MAX_USD"))
	}
	if c.RunUSD <= 0 || c.RunUSD > c.MaxUSD {
		errs = append(errs, errors.New("CORE_BUDGET_RUN_USD must be > 0 and <= CORE_BUDGET_MAX_USD"))
	}
	if c.OrgDailyUSD < 0 || c.OrgDailyUSD > c.MaxUSD {
		errs = append(errs, errors.New("CORE_BUDGET_ORG_DAILY_USD must be >= 0 and <= CORE_BUDGET_MAX_USD (0 = no org cap)"))
	}
	if c.OrgRunUSD < 0 || c.OrgRunUSD > c.MaxUSD {
		errs = append(errs, errors.New("CORE_BUDGET_ORG_RUN_USD must be >= 0 and <= CORE_BUDGET_MAX_USD (0 = no org cap)"))
	}
	return errs
}

// EvalConfig bounds `core eval` (M6 R7, R8). The judge model id is deliberately not validated here: serve and worker
// start without it, and only the eval subcommands refuse an empty, unknown, decision or role-under-test judge.
// Email and Password are the eval user's login; they come from the environment only and are never logged.
type EvalConfig struct {
	JudgeModelID      string  `env:"JUDGE_MODEL_ID"`
	MaxRunUSD         float64 `env:"MAX_RUN_USD"`
	MaxSetupUSD       float64 `env:"MAX_SETUP_USD"`
	JudgeInputTokens  int     `env:"JUDGE_INPUT_TOKENS"`
	JudgeOutputTokens int     `env:"JUDGE_OUTPUT_TOKENS"`
	IngestUSDPerPage  float64 `env:"INGEST_USD_PER_PAGE"`
	// CandidateMaxRunes trims every text field of an eval candidate copied from a conversation (6.1-7).
	CandidateMaxRunes int `env:"CANDIDATE_MAX_RUNES"`
	// Concurrency is how many items the runner scores at once (chat + judge). Every M6 run uses the same value, so
	// latency is read as "under eval load"; it may not exceed what the worker runs at once (CORE_WORKER_CHAT_CONCURRENCY).
	Concurrency int `env:"CONCURRENCY"`
	// ItemRetries is how many times an item whose chat ended in a retryable provider code is asked again (fresh
	// conversation, backoff with jitter between ItemRetryBaseDelay and ItemRetryMaxDelay) before it is skipped.
	ItemRetries        int           `env:"ITEM_RETRIES"`
	ItemRetryBaseDelay time.Duration `env:"ITEM_RETRY_BASE_DELAY"`
	ItemRetryMaxDelay  time.Duration `env:"ITEM_RETRY_MAX_DELAY"`
	// BaseURL is the core API the runner drives as a black box (a running `serve`).
	BaseURL  string `env:"BASE_URL"`
	Email    string `env:"EMAIL"`
	Password string `env:"PASSWORD"`
}

func (c EvalConfig) validate(budgetMaxUSD float64, workerChatConcurrency int) []error {
	var errs []error
	if c.MaxRunUSD <= 0 || c.MaxRunUSD > budgetMaxUSD {
		errs = append(errs, errors.New("CORE_EVAL_MAX_RUN_USD must be > 0 and <= CORE_BUDGET_MAX_USD"))
	}
	if c.MaxSetupUSD <= 0 || c.MaxSetupUSD > budgetMaxUSD {
		errs = append(errs, errors.New("CORE_EVAL_MAX_SETUP_USD must be > 0 and <= CORE_BUDGET_MAX_USD"))
	}
	errs = append(errs, c.validateRunner(workerChatConcurrency)...)
	return append(errs, c.validateJudgeAndURL()...)
}

func (c EvalConfig) validateRunner(workerChatConcurrency int) []error {
	var errs []error
	if c.Concurrency < 1 || c.Concurrency > workerChatConcurrency {
		errs = append(errs, errors.New("CORE_EVAL_CONCURRENCY must be >= 1 and <= CORE_WORKER_CHAT_CONCURRENCY"))
	}
	if c.ItemRetries < 0 {
		errs = append(errs, errors.New("CORE_EVAL_ITEM_RETRIES must be >= 0"))
	}
	if c.ItemRetryBaseDelay <= 0 {
		errs = append(errs, errors.New("CORE_EVAL_ITEM_RETRY_BASE_DELAY must be > 0"))
	}
	if c.ItemRetryMaxDelay < c.ItemRetryBaseDelay {
		errs = append(errs, errors.New("CORE_EVAL_ITEM_RETRY_MAX_DELAY must be >= CORE_EVAL_ITEM_RETRY_BASE_DELAY"))
	}
	return errs
}

func (c EvalConfig) validateJudgeAndURL() []error {
	var errs []error
	if c.JudgeInputTokens < 1 {
		errs = append(errs, errors.New("CORE_EVAL_JUDGE_INPUT_TOKENS must be >= 1"))
	}
	if c.JudgeOutputTokens < 1 {
		errs = append(errs, errors.New("CORE_EVAL_JUDGE_OUTPUT_TOKENS must be >= 1"))
	}
	if c.CandidateMaxRunes < 1 {
		errs = append(errs, errors.New("CORE_EVAL_CANDIDATE_MAX_RUNES must be >= 1"))
	}
	if c.IngestUSDPerPage < 0 {
		errs = append(errs, errors.New("CORE_EVAL_INGEST_USD_PER_PAGE must be >= 0"))
	}
	if parsed, err := url.Parse(c.BaseURL); err != nil || (parsed.Scheme != schemeHTTP && parsed.Scheme != schemeHTTPS) ||
		parsed.Host == "" || !isPlainBase(parsed) {
		errs = append(errs, errors.New("CORE_EVAL_BASE_URL must be an http(s) URL without credentials, query or fragment"))
	}
	return errs
}

// UsageConfig bounds the Usage API's date range.
type UsageConfig struct {
	MaxRangeDays     int `env:"MAX_RANGE_DAYS"`
	DefaultRangeDays int `env:"DEFAULT_RANGE_DAYS"`
}

func (c UsageConfig) validate() []error {
	var errs []error
	if c.MaxRangeDays < 1 {
		errs = append(errs, errors.New("CORE_USAGE_MAX_RANGE_DAYS must be >= 1"))
	}
	if c.DefaultRangeDays < 1 || c.DefaultRangeDays > c.MaxRangeDays {
		errs = append(errs, errors.New("CORE_USAGE_DEFAULT_RANGE_DAYS must be >= 1 and <= CORE_USAGE_MAX_RANGE_DAYS"))
	}
	return errs
}

// JobsConfig bounds the Jobs API (M4.2): listed entries per source and total core DLQ entries scanned per request.
type JobsConfig struct {
	DeadLetterPageLimit int `env:"DEAD_LETTER_PAGE_LIMIT"`
	DeadLetterScanLimit int `env:"DEAD_LETTER_SCAN_LIMIT"`
}

func (c JobsConfig) validate() []error {
	var errs []error
	if c.DeadLetterPageLimit < 1 {
		errs = append(errs, errors.New("CORE_JOBS_DEAD_LETTER_PAGE_LIMIT must be >= 1"))
	}
	if c.DeadLetterScanLimit < 1 || c.DeadLetterScanLimit < c.DeadLetterPageLimit {
		errs = append(errs, errors.New("CORE_JOBS_DEAD_LETTER_SCAN_LIMIT must be >= CORE_JOBS_DEAD_LETTER_PAGE_LIMIT and >= 1"))
	}
	return errs
}

type HTTPConfig struct {
	MaxBodyBytes            int64         `env:"MAX_BODY_BYTES"`
	RequestTimeout          time.Duration `env:"REQUEST_TIMEOUT"`
	EventStreamHeartbeat    time.Duration `env:"EVENT_STREAM_HEARTBEAT"`
	EventStreamWriteTimeout time.Duration `env:"EVENT_STREAM_WRITE_TIMEOUT"`
}

type MetricsConfig struct {
	Addr        string    `env:"ADDR"`
	HTTPBuckets []float64 `env:"HTTP_BUCKETS" envSeparator:","`
	LLMBuckets  []float64 `env:"LLM_BUCKETS" envSeparator:","`
}

// LLMConfig tunes core's own model calls (M2). The Genkit cache holds one instance per provider endpoint (S1-A).
type LLMConfig struct {
	ModelCacheTTL   time.Duration `env:"MODEL_CACHE_TTL"`
	GenkitCacheSize int           `env:"GENKIT_CACHE_SIZE"`
	DecisionTimeout time.Duration `env:"DECISION_TIMEOUT"`
	ProbeTimeout    time.Duration `env:"PROBE_TIMEOUT"`
}

func (c LLMConfig) validate() []error {
	var errs []error
	if c.ModelCacheTTL < time.Millisecond {
		errs = append(errs, errors.New("CORE_LLM_MODEL_CACHE_TTL must be >= 1ms"))
	}
	if c.GenkitCacheSize < 1 {
		errs = append(errs, errors.New("CORE_LLM_GENKIT_CACHE_SIZE must be >= 1"))
	}
	if c.DecisionTimeout <= 0 || c.ProbeTimeout <= 0 {
		errs = append(errs, errors.New("CORE_LLM_DECISION_TIMEOUT and CORE_LLM_PROBE_TIMEOUT must be > 0"))
	}
	return errs
}

type LLMLogConfig struct {
	Content         bool `env:"CONTENT"`
	ContentMaxBytes int  `env:"CONTENT_MAX_BYTES"`
}

func (c MetricsConfig) validate() []error {
	var errs []error
	if !ascendingPositive(c.HTTPBuckets) {
		errs = append(errs, errors.New("CORE_METRICS_HTTP_BUCKETS must be finite, positive and strictly ascending"))
	}
	if !ascendingPositive(c.LLMBuckets) {
		errs = append(errs, errors.New("CORE_METRICS_LLM_BUCKETS must be finite, positive and strictly ascending"))
	}
	return errs
}

func ascendingPositive(buckets []float64) bool {
	if len(buckets) == 0 {
		return false
	}
	for index, bucket := range buckets {
		if math.IsNaN(bucket) || math.IsInf(bucket, 0) || bucket <= 0 || (index > 0 && bucket <= buckets[index-1]) {
			return false
		}
	}
	return true
}

func (c HTTPConfig) validate() []error {
	var errs []error
	if c.MaxBodyBytes < 1 {
		errs = append(errs, errors.New("CORE_HTTP_MAX_BODY_BYTES must be >= 1"))
	}
	if c.RequestTimeout <= 0 {
		errs = append(errs, errors.New("CORE_HTTP_REQUEST_TIMEOUT must be > 0"))
	}
	if c.EventStreamHeartbeat <= 0 {
		errs = append(errs, errors.New("CORE_HTTP_EVENT_STREAM_HEARTBEAT must be > 0"))
	}
	if c.EventStreamWriteTimeout <= 0 {
		errs = append(errs, errors.New("CORE_HTTP_EVENT_STREAM_WRITE_TIMEOUT must be > 0"))
	}
	return errs
}

type AppConfig struct {
	SigningKey     string        `env:"SIGNING_KEY"`
	SigningKeyFile string        `env:"SIGNING_KEY_FILE"`
	SigningKeyID   string        `env:"SIGNING_KEY_ID"`
	TokenIssuer    string        `env:"TOKEN_ISSUER"`
	TokenAudience  string        `env:"TOKEN_AUDIENCE"`
	TokenTTL       time.Duration `env:"TOKEN_TTL"`
	// PreviousPublicKeys ("kid=base64,kid=base64") are the public halves of keys that signed tokens before a rotation;
	// the JWKS keeps listing them until the last token they signed has expired. Parsed once at startup
	// (apptoken.ParsePreviousPublicKeys), which cannot be called here: apptoken imports config.
	PreviousPublicKeys string `env:"PREVIOUS_PUBLIC_KEYS"`
	// JWKSMaxAge is the Cache-Control max-age of the public JWKS route, written in whole seconds.
	JWKSMaxAge time.Duration `env:"JWKS_MAX_AGE"`
}

// MaxAppTokenTTL is the spec's upper bound (§3.1); ragx rejects longer tokens.
const (
	MaxAppTokenTTL = 60 * time.Second
	// MinAppTokenTTL is one second because exp is written in whole seconds.
	MinAppTokenTTL = time.Second
)

// The key itself is checked when serve or worker start, so migrate and outbox-relay run without it.
func (c AppConfig) validate() []error {
	var errs []error
	if c.SigningKey != "" && c.SigningKeyFile != "" {
		errs = append(errs, errors.New("set only one of CORE_APP_SIGNING_KEY and CORE_APP_SIGNING_KEY_FILE"))
	}
	if c.SigningKeyID == "" || c.TokenIssuer == "" || c.TokenAudience == "" {
		errs = append(errs, errors.New("CORE_APP_SIGNING_KEY_ID, CORE_APP_TOKEN_ISSUER and CORE_APP_TOKEN_AUDIENCE must be set"))
	}
	// The signer writes exp in whole seconds, so a fraction would be silently truncated.
	if c.TokenTTL < MinAppTokenTTL || c.TokenTTL > MaxAppTokenTTL || c.TokenTTL%time.Second != 0 {
		errs = append(errs, fmt.Errorf("CORE_APP_TOKEN_TTL must be a whole number of seconds, >= %ds and <= %ds",
			int(MinAppTokenTTL/time.Second), int(MaxAppTokenTTL/time.Second)))
	}
	return append(errs, c.validateJWKS()...)
}

// validateJWKS checks the public JWKS route's setting: max-age is an integer number of seconds, and zero would publish
// "max-age=0" and make every App refetch the keys for each token.
func (c AppConfig) validateJWKS() []error {
	if c.JWKSMaxAge < time.Second || c.JWKSMaxAge%time.Second != 0 {
		return []error{errors.New("CORE_APP_JWKS_MAX_AGE must be a whole number of seconds, >= 1s")}
	}
	return nil
}

// RagxConfig is how core reaches ragx. Typed calls are bounded by RequestTimeout; the app proxy's forward uses the
// HTTP route's deadline and caps the response body at MaxResponseBytes. IdleConnTimeout must stay below ragx's
// keep-alive, so core drops an idle connection before ragx closes it (ruling F22 reversed, R-EOF).
type RagxConfig struct {
	URL                   string        `env:"URL"`
	ConnectTimeout        time.Duration `env:"CONNECT_TIMEOUT"`
	RequestTimeout        time.Duration `env:"REQUEST_TIMEOUT"`
	ResponseHeaderTimeout time.Duration `env:"RESPONSE_HEADER_TIMEOUT"`
	IdleConnTimeout       time.Duration `env:"IDLE_CONN_TIMEOUT"`
	MaxErrorBodyBytes     int64         `env:"MAX_ERROR_BODY_BYTES"`
	MaxResponseBytes      int64         `env:"MAX_RESPONSE_BYTES"`
	ProvisionAttempts     int           `env:"PROVISION_ATTEMPTS"`
	// ToolTimeout bounds one agent tool call (Caller.CallTool); ragx's own tool deadline (RAG_TOOL_TIMEOUT_MS) is shorter.
	ToolTimeout time.Duration `env:"TOOL_TIMEOUT"`
	// ManifestTTL is how long core keeps ragx's App manifest (the KB tool definitions) before it fetches it again.
	ManifestTTL time.Duration `env:"MANIFEST_TTL"`
}

func (c RagxConfig) validate() []error {
	var errs []error
	parsed, err := url.Parse(c.URL)
	if err != nil || (parsed.Scheme != schemeHTTP && parsed.Scheme != schemeHTTPS) || parsed.Host == "" {
		errs = append(errs, errors.New("CORE_RAGX_URL must be an absolute http(s) URL"))
	}
	return append(errs, c.validateLimits()...)
}

// MaxCustomAppTimeout is the contract's ceiling for a tool's timeoutMs (contracts/app-manifest.schema.json): an
// operator may lower CORE_CUSTOM_APP_MAX_TIMEOUT, never raise it.
const MaxCustomAppTimeout = 30 * time.Second

// CustomAppConfig bounds Custom Apps (M3a): the manifest upload and the calls core makes to an App. The env prefix is
// CUSTOM_APP_, not APP_, because CORE_APP_* already means the App token (AppConfig).
type CustomAppConfig struct {
	ManifestMaxBytes int           `env:"MANIFEST_MAX_BYTES"`
	MaxTimeout       time.Duration `env:"MAX_TIMEOUT"`
	ConnectTimeout   time.Duration `env:"CONNECT_TIMEOUT"`
	// PrivateAllowlist lists exact host:port destinations that may use http or a private IP (dev: the sample app).
	PrivateAllowlist   []string      `env:"PRIVATE_ALLOWLIST" envSeparator:","`
	MaxResponseBytes   int64         `env:"MAX_RESPONSE_BYTES"`
	MaxErrorBodyBytes  int64         `env:"MAX_ERROR_BODY_BYTES"`
	MaxAttempts        int           `env:"TOOL_MAX_ATTEMPTS"`
	RetryBaseDelay     time.Duration `env:"RETRY_BASE_DELAY"`
	RetryMaxDelay      time.Duration `env:"RETRY_MAX_DELAY"`
	ToolCallsPageLimit int           `env:"TOOL_CALLS_PAGE_LIMIT"`
	ToolCallsPageMax   int           `env:"TOOL_CALLS_PAGE_MAX"`
}

func (c CustomAppConfig) validate() []error {
	var errs []error
	if c.ManifestMaxBytes < 1 {
		errs = append(errs, errors.New("CORE_CUSTOM_APP_MANIFEST_MAX_BYTES must be >= 1"))
	}
	if c.MaxTimeout <= 0 || c.MaxTimeout > MaxCustomAppTimeout {
		errs = append(errs, fmt.Errorf("CORE_CUSTOM_APP_MAX_TIMEOUT must be > 0 and <= %s", MaxCustomAppTimeout))
	}
	if err := outbound.ValidatePrivateAllowlist(c.PrivateAllowlist); err != nil {
		errs = append(errs, fmt.Errorf("CORE_CUSTOM_APP_PRIVATE_ALLOWLIST: %w", err))
	}
	return append(errs, c.validateCalls()...)
}

// validateCalls checks the settings of the calls core makes to an App and of the tool-call list.
func (c CustomAppConfig) validateCalls() []error {
	var errs []error
	if c.ConnectTimeout <= 0 {
		errs = append(errs, errors.New("CORE_CUSTOM_APP_CONNECT_TIMEOUT must be > 0"))
	}
	if c.MaxResponseBytes < 1 || c.MaxErrorBodyBytes < 1 {
		errs = append(errs, errors.New("CORE_CUSTOM_APP_MAX_RESPONSE_BYTES and CORE_CUSTOM_APP_MAX_ERROR_BODY_BYTES must be >= 1"))
	}
	if c.MaxAttempts < 1 {
		errs = append(errs, errors.New("CORE_CUSTOM_APP_TOOL_MAX_ATTEMPTS must be >= 1"))
	}
	if c.RetryBaseDelay <= 0 || c.RetryMaxDelay < c.RetryBaseDelay {
		errs = append(errs, errors.New("CORE_CUSTOM_APP_RETRY_BASE_DELAY must be > 0 and <= CORE_CUSTOM_APP_RETRY_MAX_DELAY"))
	}
	if c.ToolCallsPageLimit < 1 || c.ToolCallsPageMax < c.ToolCallsPageLimit {
		errs = append(errs, errors.New("CORE_CUSTOM_APP_TOOL_CALLS_PAGE_LIMIT must be >= 1 and <= CORE_CUSTOM_APP_TOOL_CALLS_PAGE_MAX"))
	}
	return errs
}

// ApprovalConfig bounds tool approvals (M3a R4): how long a parked `ask` call waits for the owner, and the sweep that
// expires the ones nobody decided (the periodic job tool-approvals.expire in cmd/core reads the sweep settings).
type ApprovalConfig struct {
	TTL           time.Duration `env:"TTL"`
	SweepInterval time.Duration `env:"SWEEP_INTERVAL"`
	SweepTimeout  time.Duration `env:"SWEEP_TIMEOUT"`
}

func (c ApprovalConfig) validate() []error {
	var errs []error
	if c.TTL <= 0 {
		errs = append(errs, errors.New("CORE_TOOL_APPROVAL_TTL must be > 0"))
	}
	if c.SweepInterval <= 0 || c.SweepTimeout <= 0 {
		errs = append(errs, errors.New("CORE_TOOL_APPROVAL_SWEEP_INTERVAL and CORE_TOOL_APPROVAL_SWEEP_TIMEOUT must be > 0"))
	}
	return errs
}

// PaginationConfig bounds every list endpoint that has no limits of its own (spec D1): the default is generous so a
// client that sends no limit still sees the whole list until it pages.
type PaginationConfig struct {
	DefaultLimit int `env:"DEFAULT_LIMIT"`
	MaxLimit     int `env:"MAX_LIMIT"`
}

func (c PaginationConfig) validate() []error {
	if c.DefaultLimit < 1 || c.MaxLimit < c.DefaultLimit {
		return []error{errors.New("CORE_PAGINATION_DEFAULT_LIMIT must be >= 1 and <= CORE_PAGINATION_MAX_LIMIT")}
	}
	return nil
}

// ConversationConfig bounds the conversation list page (meta.page, ruling A2-11).
type ConversationConfig struct {
	PageDefaultLimit       int           `env:"PAGE_DEFAULT_LIMIT"`
	PageMaxLimit           int           `env:"PAGE_MAX_LIMIT"`
	Retention              time.Duration `env:"RETENTION"`
	RetentionPurgeInterval time.Duration `env:"RETENTION_PURGE_INTERVAL"`
	RetentionPurgeBatch    int           `env:"RETENTION_PURGE_BATCH"`
}

func (c ConversationConfig) validate() []error {
	var errs []error
	if c.PageDefaultLimit < 1 || c.PageMaxLimit < c.PageDefaultLimit {
		errs = append(errs, errors.New("CORE_CONVERSATION_PAGE_DEFAULT_LIMIT must be >= 1 and <= CORE_CONVERSATION_PAGE_MAX_LIMIT"))
	}
	if c.Retention <= 0 {
		errs = append(errs, errors.New("CORE_CONVERSATION_RETENTION must be > 0"))
	}
	if c.RetentionPurgeInterval <= 0 {
		errs = append(errs, errors.New("CORE_CONVERSATION_RETENTION_PURGE_INTERVAL must be > 0"))
	}
	if c.RetentionPurgeBatch < 1 {
		errs = append(errs, errors.New("CORE_CONVERSATION_RETENTION_PURGE_BATCH must be >= 1"))
	}
	return errs
}

func (c RagxConfig) validateLimits() []error {
	var errs []error
	if c.ConnectTimeout <= 0 || c.RequestTimeout <= 0 || c.ResponseHeaderTimeout <= 0 || c.IdleConnTimeout <= 0 || c.ToolTimeout <= 0 {
		errs = append(errs, errors.New("CORE_RAGX_*_TIMEOUT values (including CORE_RAGX_TOOL_TIMEOUT) must be > 0"))
	}
	if c.ManifestTTL <= 0 {
		errs = append(errs, errors.New("CORE_RAGX_MANIFEST_TTL must be > 0"))
	}
	if c.MaxErrorBodyBytes < 1 || c.MaxResponseBytes < 1 || c.ProvisionAttempts < 1 {
		errs = append(errs, errors.New("CORE_RAGX_MAX_ERROR_BODY_BYTES, CORE_RAGX_MAX_RESPONSE_BYTES and CORE_RAGX_PROVISION_ATTEMPTS must be >= 1"))
	}
	return errs
}

// validateProvisionBudget keeps synchronous provisioning inside one HTTP request (spec §14.4): every attempt may
// take the full ragx timeout, and every retry may wait the full backoff.
func (c Config) validateProvisionBudget() []error {
	attempts := time.Duration(c.Ragx.ProvisionAttempts)
	if attempts < 1 {
		return nil // validateLimits reports it
	}
	budget := attempts*c.Ragx.RequestTimeout + (attempts-1)*c.Retry.MaxDelay
	if budget >= c.HTTP.RequestTimeout {
		return []error{errors.New("CORE_RAGX_PROVISION_ATTEMPTS × CORE_RAGX_REQUEST_TIMEOUT plus CORE_RETRY_MAX_DELAY backoff must stay below CORE_HTTP_REQUEST_TIMEOUT")}
	}
	return nil
}

type VaultConfig struct {
	MasterKey string `env:"MASTER_KEY,required,notEmpty"`
	KeyID     string `env:"KEY_ID"`
}

type AuthConfig struct {
	OwnerEmail            string        `env:"OWNER_EMAIL"`
	OwnerPassword         string        `env:"OWNER_PASSWORD"`
	SessionTTL            time.Duration `env:"SESSION_TTL"`
	CookieSecure          bool          `env:"COOKIE_SECURE"`
	LoginMaxAttempts      int           `env:"LOGIN_MAX_ATTEMPTS"`
	LoginEmailMaxAttempts int           `env:"LOGIN_EMAIL_MAX_ATTEMPTS"`
	LoginIPMaxAttempts    int           `env:"LOGIN_IP_MAX_ATTEMPTS"`
	LoginWindow           time.Duration `env:"LOGIN_WINDOW"`
	LoginLimiterKey       string        `env:"LOGIN_LIMITER_KEY,required,notEmpty"`
	MinPasswordLength     int           `env:"MIN_PASSWORD_LENGTH"`
	TrustedProxyHeader    string        `env:"TRUSTED_PROXY_HEADER"`
	TrustedProxyCIDRs     []string      `env:"TRUSTED_PROXY_CIDRS" envSeparator:","`
	SessionPurgeInterval  time.Duration `env:"SESSION_PURGE_INTERVAL"`
	SessionTouchInterval  time.Duration `env:"SESSION_TOUCH_INTERVAL"`
	// GoogleStateTTL is how long a started Google sign-in may wait for its callback (Redis state and nonce cookie).
	GoogleStateTTL time.Duration      `env:"GOOGLE_STATE_TTL"`
	PasswordHash   PasswordHashConfig `envPrefix:"PASSWORD_HASH_"`
}

type PasswordHashConfig struct {
	Iterations     uint32 `env:"ITERATIONS"`
	MemoryKiB      uint32 `env:"MEMORY_KIB"`
	MaxConcurrency int    `env:"MAX_CONCURRENCY"`
	Parallelism    uint8  `env:"PARALLELISM"`
	SaltLength     uint32 `env:"SALT_LENGTH"`
	KeyLength      uint32 `env:"KEY_LENGTH"`
}

func (c AuthConfig) validate() []error {
	errs := c.validateSessionAndLogin()
	errs = append(errs, c.PasswordHash.validate()...)
	for _, cidr := range c.TrustedProxyCIDRs {
		if _, err := netip.ParsePrefix(cidr); err != nil {
			errs = append(errs, errors.New("CORE_AUTH_TRUSTED_PROXY_CIDRS must contain valid CIDRs"))
		}
	}
	return errs
}

func (c AuthConfig) validateSessionAndLogin() []error {
	var errs []error
	if c.SessionTouchInterval <= 0 {
		errs = append(errs, errors.New("CORE_AUTH_SESSION_TOUCH_INTERVAL must be > 0"))
	}
	if c.LoginEmailMaxAttempts < 1 {
		errs = append(errs, errors.New("CORE_AUTH_LOGIN_EMAIL_MAX_ATTEMPTS must be >= 1"))
	}
	if c.LoginIPMaxAttempts < 1 {
		errs = append(errs, errors.New("CORE_AUTH_LOGIN_IP_MAX_ATTEMPTS must be >= 1"))
	}
	if c.SessionTTL <= 0 {
		errs = append(errs, errors.New("CORE_AUTH_SESSION_TTL must be > 0"))
	}
	if c.GoogleStateTTL <= 0 {
		errs = append(errs, errors.New("CORE_AUTH_GOOGLE_STATE_TTL must be > 0"))
	}
	if c.SessionPurgeInterval <= 0 {
		errs = append(errs, errors.New("CORE_AUTH_SESSION_PURGE_INTERVAL must be > 0"))
	}
	if c.MinPasswordLength < 1 {
		errs = append(errs, errors.New("CORE_AUTH_MIN_PASSWORD_LENGTH must be >= 1"))
	}
	if c.LoginWindow <= 0 {
		errs = append(errs, errors.New("CORE_AUTH_LOGIN_WINDOW must be > 0"))
	}
	if c.LoginMaxAttempts < 1 {
		errs = append(errs, errors.New("CORE_AUTH_LOGIN_MAX_ATTEMPTS must be >= 1"))
	}
	return errs
}

func (c PasswordHashConfig) validate() []error {
	var errs []error
	if c.Parallelism < 1 {
		errs = append(errs, errors.New("CORE_AUTH_PASSWORD_HASH_PARALLELISM must be >= 1"))
	}
	if c.SaltLength < MinimumArgonSaltLength {
		errs = append(errs, errors.New("CORE_AUTH_PASSWORD_HASH_SALT_LENGTH must be >= 8"))
	}
	if c.KeyLength < MinimumArgonKeyLength {
		errs = append(errs, errors.New("CORE_AUTH_PASSWORD_HASH_KEY_LENGTH must be >= 16"))
	}
	if c.Iterations < MinimumArgonIterations {
		errs = append(errs, errors.New("CORE_AUTH_PASSWORD_HASH_ITERATIONS must be >= 2"))
	}
	if c.MemoryKiB != ArgonMemoryKiB {
		errs = append(errs, errors.New("CORE_AUTH_PASSWORD_HASH_MEMORY_KIB must equal 65536"))
	}
	if c.MaxConcurrency < 1 {
		errs = append(errs, errors.New("CORE_AUTH_PASSWORD_HASH_MAX_CONCURRENCY must be >= 1"))
	}
	return errs
}

type Config struct {
	OrganizationDelete       OrganizationDeleteConfig `envPrefix:"ORG_DELETE_"`
	ProviderMaxRemoteModels  int                      `env:"PROVIDER_MAX_REMOTE_MODELS"`
	ProviderMaxBreakers      int                      `env:"PROVIDER_MAX_BREAKERS"`
	ProviderHTTPTimeout      time.Duration            `env:"PROVIDER_HTTP_TIMEOUT"`
	ProviderBreaker          BreakerConfig            `envPrefix:"PROVIDER_BREAKER_"`
	ProviderMaxResponseBytes int64                    `env:"PROVIDER_MAX_RESPONSE_BYTES"`
	ProviderPrivateAllowlist []string                 `env:"PROVIDER_PRIVATE_ALLOWLIST" envSeparator:","`
	Auth                     AuthConfig               `envPrefix:"AUTH_"`
	Vault                    VaultConfig              `envPrefix:"VAULT_"`
	App                      AppConfig                `envPrefix:"APP_"`
	Ragx                     RagxConfig               `envPrefix:"RAGX_"`
	CustomApp                CustomAppConfig          `envPrefix:"CUSTOM_APP_"`
	ToolApproval             ApprovalConfig           `envPrefix:"TOOL_APPROVAL_"`
	Conversation             ConversationConfig       `envPrefix:"CONVERSATION_"`
	Pagination               PaginationConfig         `envPrefix:"PAGINATION_"`
	HTTP                     HTTPConfig               `envPrefix:"HTTP_"`
	Metrics                  MetricsConfig            `envPrefix:"METRICS_"`
	LLMLog                   LLMLogConfig             `envPrefix:"LLM_LOG_"`
	LLM                      LLMConfig                `envPrefix:"LLM_"`
	Chat                     ChatConfig               `envPrefix:"CHAT_"`
	Traces                   TracesConfig             `envPrefix:"TRACES_"`
	Budget                   BudgetConfig             `envPrefix:"BUDGET_"`
	Eval                     EvalConfig               `envPrefix:"EVAL_"`
	Usage                    UsageConfig              `envPrefix:"USAGE_"`
	Jobs                     JobsConfig               `envPrefix:"JOBS_"`
	MCP                      MCPConfig                `envPrefix:"MCP_"`
	Composio                 ComposioConfig           `envPrefix:"COMPOSIO_"`
	Audit                    AuditRetentionConfig     `envPrefix:"AUDIT_"`
	Widget                   WidgetConfig             `envPrefix:"WIDGET_"`
	MCPServer                MCPServerConfig          `envPrefix:"MCP_SERVER_"`
	Attachment               AttachmentConfig         `envPrefix:"ATTACHMENT_"`
	Google                   GoogleConfig             `envPrefix:"GOOGLE_"`
	Mail                     MailConfig
	Members                  MembersConfig `envPrefix:"MEMBERS_"`
	// PublicWebURL is the web app origin that invitation emails link to (".../login").
	PublicWebURL string `env:"PUBLIC_WEB_URL"`
	// PhoenixURL is the browser-facing Phoenix base the Run Inspector links traces to (R8); empty means no link.
	PhoenixURL                        string            `env:"PHOENIX_URL"`
	Environment                       string            `env:"ENV"`
	ServiceName                       string            `env:"SERVICE_NAME"`
	HTTPAddr                          string            `env:"HTTP_ADDR"`
	ShutdownTimeout                   time.Duration     `env:"SHUTDOWN_TIMEOUT"`
	ReadHeaderTimeout                 time.Duration     `env:"READ_HEADER_TIMEOUT"`
	ReadinessTimeout                  time.Duration     `env:"READINESS_TIMEOUT"`
	DatabaseURL                       string            `env:"DATABASE_URL,required,notEmpty"`
	RedisURL                          string            `env:"REDIS_URL,required,notEmpty"`
	LogsOTLPEndpoint                  string            `env:"LOGS_OTLP_ENDPOINT"`
	LogLevel                          string            `env:"LOG_LEVEL"`
	Retry                             RetryConfig       `envPrefix:"RETRY_"`
	Stream                            ConsumerConfig    `envPrefix:"STREAM_"`
	OutboxRelay                       OutboxRelayConfig `envPrefix:"RELAY_"`
	Worker                            WorkerConfig      `envPrefix:"WORKER_"`
	SessionPurgeTimeout               time.Duration     `env:"SESSION_PURGE_TIMEOUT"`
	ConversationRetentionPurgeTimeout time.Duration     `env:"CONVERSATION_RETENTION_PURGE_TIMEOUT"`
}

const envPrefix = "CORE_"

const (
	metricsAddrEnv = envPrefix + "METRICS_ADDR"
	envFileEnv     = envPrefix + "ENV_FILE"
	defaultEnvFile = ".env"
)

//go:embed config.yaml
var defaultConfigYAML []byte

const DefaultProviderMaxResponseBytes int64 = 8388608

const (
	MinimumArgonIterations         uint32 = 2
	ArgonMemoryKiB                 uint32 = 65536
	DefaultArgonConcurrency               = 4
	MinimumSecretLength                   = 32
	DefaultLoginEmailMaxAttempts          = 20
	DefaultLoginIPMaxAttempts             = 100
	DefaultArgonParallelism        uint8  = 1
	DefaultArgonSaltLength         uint32 = 16
	DefaultArgonKeyLength          uint32 = 32
	MinimumArgonSaltLength         uint32 = 8
	MinimumArgonKeyLength          uint32 = 16
	DefaultSessionTouchInterval           = 5 * time.Minute
	DefaultProviderMaxRemoteModels        = 1000
	DefaultProviderMaxBreakers            = 256
)

func Load() (Config, error) {
	values, err := loadEnvironment()
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	err = env.ParseWithOptions(&cfg, env.Options{Prefix: envPrefix, Environment: values})
	if err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// loadEnvironment keeps defaults, local dotenv overrides and process overrides separate from global process state.
func loadEnvironment() (map[string]string, error) {
	values := make(map[string]string)
	if err := yaml.Unmarshal(defaultConfigYAML, &values); err != nil {
		return nil, fmt.Errorf("load config.yaml: %w", err)
	}
	file := defaultEnvFile
	if configured, ok := os.LookupEnv(envFileEnv); ok {
		file = configured
	}
	if file != "" {
		fromFile, err := godotenv.Read(file)
		if err != nil && (!os.IsNotExist(err) || file != defaultEnvFile) {
			return nil, fmt.Errorf("load dotenv: %w", err)
		}
		for key, value := range fromFile {
			mergeOverride(values, key, value)
		}
	}
	for _, assignment := range os.Environ() {
		key, value, ok := strings.Cut(assignment, "=")
		if ok {
			mergeOverride(values, key, value)
		}
	}
	return values, nil
}

func mergeOverride(values map[string]string, key, value string) {
	// Empty retains a configured default, except the metrics listener supports an explicit off switch.
	if value == "" && key != metricsAddrEnv && values[key] != "" {
		return
	}
	values[key] = value
}

func (c Config) validate() error {
	var errs []error
	if _, err := logging.ParseLevel(c.LogLevel); err != nil {
		errs = append(errs, fmt.Errorf("CORE_LOG_LEVEL: %w", err))
	}
	if c.Retry.MaxDelay < c.Retry.BaseDelay {
		errs = append(errs, errors.New("CORE_RETRY_MAX_DELAY must be >= CORE_RETRY_BASE_DELAY"))
	}
	if c.Retry.MaxAttempts < 1 || c.Stream.MaxDeliveries < 1 {
		errs = append(errs, errors.New("CORE_RETRY_MAX_ATTEMPTS and CORE_STREAM_MAX_DELIVERIES must be >= 1"))
	}
	errs = append(errs, c.Pagination.validate()...)
	errs = append(errs, c.HTTP.validate()...)
	errs = append(errs, c.Metrics.validate()...)
	errs = append(errs, c.Worker.validate()...)
	if c.ReadinessTimeout <= 0 {
		errs = append(errs, errors.New("CORE_READINESS_TIMEOUT must be > 0"))
	}
	if c.SessionPurgeTimeout <= 0 {
		errs = append(errs, errors.New("CORE_SESSION_PURGE_TIMEOUT must be > 0"))
	}
	if c.ConversationRetentionPurgeTimeout <= 0 {
		errs = append(errs, errors.New("CORE_CONVERSATION_RETENTION_PURGE_TIMEOUT must be > 0"))
	}
	if c.LLMLog.ContentMaxBytes < 1 {
		errs = append(errs, errors.New("CORE_LLM_LOG_CONTENT_MAX_BYTES must be >= 1"))
	}
	errs = append(errs, c.LLM.validate()...)
	errs = append(errs, c.Chat.validate()...)
	errs = append(errs, c.Traces.validate()...)
	errs = append(errs, c.validatePhoenixURL()...)
	errs = append(errs, c.Budget.validate()...)
	errs = append(errs, c.Eval.validate(c.Budget.MaxUSD, c.Worker.ChatConcurrency)...)
	errs = append(errs, c.Usage.validate()...)
	errs = append(errs, c.Jobs.validate()...)
	errs = append(errs, c.MCP.validate(c.Chat.RunDeadline)...)
	errs = append(errs, c.validateIntegrations()...)
	errs = append(errs, c.Auth.validate()...)
	errs = append(errs, c.App.validate()...)
	errs = append(errs, c.Ragx.validate()...)
	errs = append(errs, c.CustomApp.validate()...)
	errs = append(errs, c.ToolApproval.validate()...)
	errs = append(errs, c.Conversation.validate()...)
	errs = append(errs, c.validateProvisionBudget()...)
	errs = append(errs, c.validateLoginLimiterKey()...)
	errs = append(errs, c.validateProvider()...)
	errs = append(errs, c.validateLogsEndpoint()...)
	return errors.Join(errs...)
}

// validateIntegrations groups the sections that sit next to the chat runtime: Composio, audit retention, the widget, the MCP server.
func (c Config) validateIntegrations() []error {
	var errs []error
	if c.OrganizationDelete.Retention <= 0 || c.OrganizationDelete.Interval <= 0 || c.OrganizationDelete.Timeout <= 0 {
		errs = append(errs, errors.New("CORE_ORG_DELETE_RETENTION, INTERVAL and TIMEOUT must be positive"))
	}
	if c.OrganizationDelete.BatchSize < 1 {
		errs = append(errs, errors.New("CORE_ORG_DELETE_BATCH_SIZE must be positive"))
	}
	errs = append(errs, c.Composio.validate(c.MCP.PrivateAllowlist)...)
	errs = append(errs, c.Audit.validate()...)
	errs = append(errs, c.Widget.validate()...)
	errs = append(errs, c.Attachment.validate()...)
	errs = append(errs, c.Google.validate()...)
	errs = append(errs, c.Mail.validate()...)
	errs = append(errs, c.Members.validate()...)
	errs = append(errs, validatePublicWebURL(c.PublicWebURL)...)
	return append(errs, c.MCPServer.validate()...)
}

// validateLoginLimiterKey rejects HMAC keys short enough to brute-force the hashed limiter identities.
func (c Config) validateLoginLimiterKey() []error {
	var errs []error
	key := c.Auth.LoginLimiterKey
	if len(key) < MinimumSecretLength {
		errs = append(errs, errors.New("CORE_AUTH_LOGIN_LIMITER_KEY must be at least 32 characters"))
	}
	if !strings.EqualFold(c.Environment, "dev") && strings.HasPrefix(strings.ToLower(key), "change-me") {
		errs = append(errs, errors.New("CORE_AUTH_LOGIN_LIMITER_KEY must not use a change-me value outside dev"))
	}
	return errs
}

func (c Config) validateProvider() []error {
	var errs []error
	if c.ProviderMaxRemoteModels < 1 {
		errs = append(errs, errors.New("CORE_PROVIDER_MAX_REMOTE_MODELS must be >= 1"))
	}
	if c.ProviderMaxBreakers < 1 {
		errs = append(errs, errors.New("CORE_PROVIDER_MAX_BREAKERS must be >= 1"))
	}
	if c.ProviderHTTPTimeout <= 0 {
		errs = append(errs, errors.New("CORE_PROVIDER_HTTP_TIMEOUT must be > 0"))
	}
	if c.ProviderMaxResponseBytes < 1 {
		errs = append(errs, errors.New("CORE_PROVIDER_MAX_RESPONSE_BYTES must be >= 1"))
	}
	if c.ProviderBreaker.FailureThreshold < 1 {
		errs = append(errs, errors.New("CORE_PROVIDER_BREAKER_FAILURE_THRESHOLD must be >= 1"))
	}
	if c.ProviderBreaker.HalfOpenMaxCalls < 1 {
		errs = append(errs, errors.New("CORE_PROVIDER_BREAKER_HALF_OPEN_MAX_CALLS must be >= 1"))
	}
	if c.ProviderBreaker.OpenTimeout <= 0 {
		errs = append(errs, errors.New("CORE_PROVIDER_BREAKER_OPEN_TIMEOUT must be > 0"))
	}
	if err := outbound.ValidatePrivateAllowlist(c.ProviderPrivateAllowlist); err != nil {
		errs = append(errs, fmt.Errorf("CORE_PROVIDER_PRIVATE_ALLOWLIST: %w", err))
	}
	return errs
}

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
	rootPath    = "/"
)

// validateLogsEndpoint wants the complete logs URL: a bare collector base URL would silently post to the wrong path.
func (c Config) validateLogsEndpoint() []error {
	return validateOTLPURL("CORE_LOGS_OTLP_ENDPOINT", c.LogsOTLPEndpoint)
}

// validateOTLPURL wants the complete signal URL: a bare collector base URL would silently post to the wrong path.
func validateOTLPURL(name, value string) []error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != schemeHTTP && parsed.Scheme != schemeHTTPS) || parsed.Host == "" ||
		parsed.Path == "" || parsed.Path == rootPath {
		return []error{errors.New(name + " must be a full http(s) URL including the signal path")}
	}
	return nil
}

// validatePhoenixURL checks the base the Inspector prefixes to a trace redirect: absolute http(s), no credentials,
// query or fragment, because the link is built by appending a path.
func (c Config) validatePhoenixURL() []error {
	if c.PhoenixURL == "" {
		return nil
	}
	parsed, err := url.Parse(c.PhoenixURL)
	if err != nil || (parsed.Scheme != schemeHTTP && parsed.Scheme != schemeHTTPS) || parsed.Host == "" || !isPlainBase(parsed) {
		return []error{errors.New("CORE_PHOENIX_URL must be an http(s) URL without credentials, query or fragment")}
	}
	return nil
}

// isPlainBase reports whether a URL carries nothing a path could not be appended to (a bare "?" counts).
func isPlainBase(u *url.URL) bool {
	return u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

// TracesConfig is core's trace export (plan M2b B2-4); an empty endpoint disables it.
type TracesConfig struct {
	OTLPEndpoint string `env:"OTLP_ENDPOINT"`
	APIKey       string `env:"API_KEY"`
	Project      string `env:"PROJECT"`
}

func (c TracesConfig) validate() []error {
	var errs []error
	errs = append(errs, validateOTLPURL("CORE_TRACES_OTLP_ENDPOINT", c.OTLPEndpoint)...)
	// The key becomes an Authorization header; exporter errors can echo a malformed header value.
	if strings.ContainsFunc(c.APIKey, func(r rune) bool { return r > unicode.MaxASCII || !unicode.IsPrint(r) || unicode.IsSpace(r) }) {
		errs = append(errs, errors.New("CORE_TRACES_API_KEY must be printable ASCII without spaces"))
	}
	if c.Project == "" {
		errs = append(errs, errors.New("CORE_TRACES_PROJECT must not be empty"))
	}
	return errs
}
