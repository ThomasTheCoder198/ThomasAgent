package service

import (
	"context"
	"math"
	"slices"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

const (
	percentileMedian = 0.5
	percentileP95    = 0.95
	styleDefault     = "clean"
)

var retrievalMetricNames = []string{model.MetricRecall5, model.MetricRecall8, model.MetricMRR, model.MetricLocatorAccuracy, model.MetricNoEvidenceRate}

// gatedSliceKinds are the slice kinds the required-slice gate reads (R20); style slices are displayed only.
var gatedSliceKinds = []string{model.SliceKindCategory, model.SliceKindLang, model.SliceKindFormat, model.SliceKindSubtype}

func (s *RunnerServiceImpl) buildReport(ctx context.Context, evalRunID uuid.UUID, in model.RunInput, set scoredSet) (model.Report, error) {
	judgeUSD, err := s.deps.JudgeSpend.JudgeSpend(ctx, s.deps.DB, evalRunID)
	if err != nil {
		return model.Report{}, err
	}
	scored := scoredResults(set.results)
	scores := make([]map[string]float64, len(scored))
	for i, r := range scored {
		scores[i] = itemScores(r)
	}
	report := model.Report{
		Schema: model.ReportSchema, Kind: model.ReportKindE2E, Label: in.Label, GeneratedAt: s.deps.Now().UTC().Format("2006-01-02T15:04:05Z07:00"),
		SetSha256: in.SetSha256, Toggles: in.Toggles, CostSource: model.CostSourceLedger, Incomplete: set.incomplete,
		SkippedIDs: skippedIDs(set.results), Counts: model.Counts{Items: len(in.Items), Scored: len(scored), SkippedDegraded: countStatus(set.results, model.OutcomeSkippedDegraded)},
		Metrics: s.metricsOf(scored, scores), Slices: slicesOf(scored, scores), SliceIDs: sliceIDsOf(in.Items),
		Measures: in.Measures, Cost: costOf(scored, set.results, judgeUSD), LatencyMs: latencyOf(scored), Items: outcomesOf(set.results),
	}
	if set.incomplete {
		// The comparator ignores `incomplete`, but rejects unknown kinds at its envelope gate.
		report.Kind = model.ReportKindIncompleteE2E
	}
	return report, nil
}

func scoredResults(results []itemResult) []itemResult {
	var scored []itemResult
	for _, r := range results {
		if r.status == model.OutcomeScored {
			scored = append(scored, r)
		}
	}
	return scored
}

func countStatus(results []itemResult, status string) int {
	count := 0
	for _, r := range results {
		if r.status == status {
			count++
		}
	}
	return count
}

func skippedIDs(results []itemResult) []string {
	skipped := []string{}
	for _, r := range results {
		if r.status != model.OutcomeScored {
			skipped = append(skipped, r.item.ID)
		}
	}
	return skipped
}

// itemScores is every score one scored item has: the retrieval ones and the mean of each judge metric's repeats.
func itemScores(r itemResult) map[string]float64 {
	scores := retrievalScores(r.item, r.turn)
	for metric, repeats := range r.judge {
		scores[metric] = mean(repeats)
	}
	// A missing citation or source is a zero, not a change in the paired item set; runsOf counts that zero in every run.
	if r.turn.Answer != "" {
		for _, metric := range []string{model.MetricFaithfulness, model.MetricCitationPrec, model.MetricAnswerRelevance} {
			fillZero(scores, r.item.Category, metric)
		}
	}
	if r.item.ExpectedAnswer != "" {
		fillZero(scores, r.item.Category, model.MetricAnswerCorrect)
	}
	return scores
}

func fillZero(scores map[string]float64, category, metric string) {
	if _, scored := scores[metric]; !scored && metricApplies(category, metric) {
		scores[metric] = 0
	}
}

func mean(values []float64) float64 {
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

// metricNames are the report's per-item metrics in order: the retrieval set, then the judged ones the run was asked for.
func (s *RunnerServiceImpl) metricNames() []string {
	names := slices.Clone(retrievalMetricNames)
	for _, metric := range model.JudgeMetrics {
		if slices.Contains(s.deps.JudgeMetrics, metric) {
			names = append(names, metric)
		}
	}
	return names
}

func (s *RunnerServiceImpl) metricsOf(scored []itemResult, scores []map[string]float64) map[string]model.Metric {
	metrics := map[string]model.Metric{}
	for _, name := range s.metricNames() {
		metrics[name] = metricOf(name, scored, scores)
	}
	precision, fast := routerFastPrecision(scored)
	router := model.Metric{Value: &precision, N: fast, SetLevel: true}
	metrics[model.MetricRouterFastPrec] = router
	return metrics
}

func metricOf(name string, scored []itemResult, scores []map[string]float64) model.Metric {
	metric := model.Metric{PerItem: []model.ItemScore{}}
	var sum float64
	for i, r := range scored {
		if score, ok := scores[i][name]; ok {
			metric.PerItem = append(metric.PerItem, model.ItemScore{ID: r.item.ID, Score: score})
			sum += score
		}
	}
	metric.N = len(metric.PerItem)
	if metric.N == 0 {
		return metric
	}
	value := sum / float64(metric.N)
	metric.Runs = runsOf(name, scored, scores, value)
	if len(metric.Runs) > 1 || metric.Runs[0] != value {
		value = mean(metric.Runs) // one definition: mean over the runs of each run's mean over the same item ids
	}
	metric.Value = &value
	return metric
}

// runsOf is the per-repeat mean of a metric over the ids of its perItem: an item with judge repeats contributes that
// repeat's score, and one that applies but was not judged (a zero-filled item) contributes its score in every run, so
// the mean of the runs equals the mean of perItem. A retrieval metric is deterministic, so its one run is its value.
func runsOf(name string, scored []itemResult, scores []map[string]float64, value float64) []float64 {
	longest := 0
	for _, r := range scored {
		longest = max(longest, len(r.judge[name]))
	}
	if longest == 0 {
		return []float64{value}
	}
	runs := make([]float64, 0, longest)
	for repeat := range longest {
		var sum float64
		count := 0
		for i, r := range scored {
			score, applies := scores[i][name]
			if !applies {
				continue
			}
			if repeat < len(r.judge[name]) {
				score = r.judge[name][repeat]
			}
			sum += score
			count++
		}
		runs = append(runs, sum/float64(count))
	}
	return runs
}

func sliceValue(item model.Item, kind string) string {
	switch kind {
	case model.SliceKindCategory:
		return item.Category
	case model.SliceKindLang:
		return item.Lang
	case model.SliceKindFormat:
		return item.Format
	case model.SliceKindSubtype:
		return item.Subtype
	case model.SliceKindStyle:
		if item.Style == "" {
			return styleDefault
		}
		return item.Style
	}
	return ""
}

// sliceIDsOf is derived from the set, so a run that stopped early still lists every id of the slice.
func sliceIDsOf(items []model.Item) map[string][]string {
	ids := map[string][]string{}
	for _, item := range items {
		for _, kind := range gatedSliceKinds {
			if value := sliceValue(item, kind); value != "" {
				key := model.SliceKey(kind, value)
				ids[key] = append(ids[key], item.ID)
			}
		}
	}
	return ids
}

// slicesOf are the display values: the mean of each per-item metric over the scored items of the slice.
func slicesOf(scored []itemResult, scores []map[string]float64) map[string]map[string]model.SliceMetric {
	type tally struct {
		sum   float64
		count int
	}
	tallies := map[string]map[string]*tally{}
	for i, r := range scored {
		for _, kind := range append(slices.Clone(gatedSliceKinds), model.SliceKindStyle) {
			value := sliceValue(r.item, kind)
			if value == "" {
				continue
			}
			key := model.SliceKey(kind, value)
			if tallies[key] == nil {
				tallies[key] = map[string]*tally{}
			}
			for metric, score := range scores[i] {
				if tallies[key][metric] == nil {
					tallies[key][metric] = &tally{}
				}
				tallies[key][metric].sum += score
				tallies[key][metric].count++
			}
		}
	}
	out := map[string]map[string]model.SliceMetric{}
	for key, byMetric := range tallies {
		out[key] = map[string]model.SliceMetric{}
		for metric, t := range byMetric {
			value := t.sum / float64(t.count)
			out[key][metric] = model.SliceMetric{Value: &value, N: t.count}
		}
	}
	return out
}

func costOf(scored, all []itemResult, judgeUSD float64) model.Cost {
	var cost model.Cost
	var total, cached, input float64
	for _, r := range scored {
		total += r.cost.usd
		cost.UnpricedCalls += r.cost.unpriced
		cost.Priced.Provider += r.cost.provider
		cost.Priced.Price += r.cost.price
		cached += float64(r.cost.cachedTokens)
		input += float64(r.cost.inputTokens)
	}
	if len(scored) > 0 {
		cost.PerRunUSD = total / float64(len(scored))
	}
	if input > 0 {
		cost.CachedShare = cached / input
	}
	cost.JudgeCostUSD = judgeUSD
	for _, r := range all {
		cost.WarmupCostUSD += r.warmupUSD
		cost.RetryCostUSD += r.retryUSD
	}
	return cost
}

// percentile is ragx's formula (eval/report.py): the ceil(fraction x n)-th smallest value.
func percentile(values []float64, fraction float64) float64 {
	if len(values) == 0 {
		return 0
	}
	ordered := slices.Clone(values)
	slices.Sort(ordered)
	return ordered[max(int(math.Ceil(fraction*float64(len(ordered))))-1, 0)]
}

func latencyOf(scored []itemResult) model.Latency {
	values := make([]float64, 0, len(scored))
	for _, r := range scored {
		values = append(values, float64(r.turn.DurationMs))
	}
	return model.Latency{P50: percentile(values, percentileMedian), P95: percentile(values, percentileP95)}
}

// outcomesOf is content-free: ids, status and numbers, never a question or an answer.
func outcomesOf(results []itemResult) []model.ItemOutcome {
	outcomes := make([]model.ItemOutcome, 0, len(results))
	for _, r := range results {
		outcome := map[string]any{"status": r.status}
		if r.errCode != "" {
			outcome["errorCode"] = r.errCode
		}
		if r.turn.RunID != uuid.Nil {
			outcome["runId"] = r.turn.RunID.String()
			outcome["route"] = r.turn.Route
			outcome["confidence"] = r.turn.Confidence
			outcome["latencyMs"] = r.turn.DurationMs
			outcome["sources"] = len(r.turn.Sources)
			outcome["finishReason"] = r.turn.FinishReason
		}
		outcomes = append(outcomes, model.ItemOutcome{ID: r.item.ID, Outcome: outcome})
	}
	return outcomes
}
