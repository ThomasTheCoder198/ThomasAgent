package service

import "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"

// judgeMetricsPerItem is faithfulness, citationPrecision, answerRelevance and answerCorrectness: one judge call each
// per repeat. It is the worst case; an item a metric does not apply to costs less, never more.
const judgeMetricsPerItem = 4

// tokensPerMTok converts the ledger's price per million tokens into a price per token.
const tokensPerMTok = 1_000_000

// Price is USD per token, converted once from PriceLookup.PriceFor (USD per million tokens).
type Price struct{ InputUSDPerToken, OutputUSDPerToken float64 }

func priceFromPerMTok(inPerMTok, outPerMTok float64) Price {
	return Price{InputUSDPerToken: inPerMTok / tokensPerMTok, OutputUSDPerToken: outPerMTok / tokensPerMTok}
}

// Estimator is explicit and typed, with no unspecified factor: tokens per call times the model's price (R8).
type Estimator struct{ cfg config.EvalConfig }

func NewEstimator(cfg config.EvalConfig) Estimator { return Estimator{cfg: cfg} }

// Judge is items x repeats x judgeMetricsPerItem x (input tokens x input price + output tokens x output price).
func (e Estimator) Judge(items, repeats int, p Price) float64 {
	perCall := float64(e.cfg.JudgeInputTokens)*p.InputUSDPerToken + float64(e.cfg.JudgeOutputTokens)*p.OutputUSDPerToken
	return float64(items*repeats*judgeMetricsPerItem) * perCall
}

// Chat is (items + warm-up turns) x the cost of one baseline run; chat runs once per item whatever the repeats.
func (e Estimator) Chat(items, warmupTurns int, baselineRunUSD float64) float64 {
	return float64(items+warmupTurns) * baselineRunUSD
}

// Ingest is pages x the configured per-page rate (Datalab plus embedding), checked against CORE_EVAL_MAX_SETUP_USD.
func (e Estimator) Ingest(pages int) float64 { return float64(pages) * e.cfg.IngestUSDPerPage }
