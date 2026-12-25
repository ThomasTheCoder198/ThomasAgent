package service

import (
	"slices"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const (
	recallShallow = 5
	recallDeep    = 8
	// refusalPhrase is what the chat answers when the KB has no evidence; compared after model.Normalize.
	refusalPhrase = "không tìm thấy"
)

// retrievalScores are the per-item scores that need no judge: recall@5/8, MRR and locator accuracy on items with an
// expected entry, and the no-evidence rate on A1, A4 and A5. Applicability depends on the set, never on what the run
// retrieved, so two runs of one set always hold the same id list per metric.
func retrievalScores(item model.Item, turn model.Turn) map[string]float64 {
	scores := map[string]float64{}
	if len(item.Expected) > 0 {
		rank := firstMatchRank(item.Expected, turn.Sources)
		scores[model.MetricRecall5] = hitWithin(rank, recallShallow)
		scores[model.MetricRecall8] = hitWithin(rank, recallDeep)
		scores[model.MetricMRR] = reciprocal(rank)
		scores[model.MetricLocatorAccuracy] = locatorShare(item.Expected, turn.Sources)
	}
	if item.NoEvidence() {
		scores[model.MetricNoEvidenceRate] = noEvidenceScore(turn)
	}
	return scores
}

func hitWithin(rank, k int) float64 {
	if rank > 0 && rank <= k {
		return 1
	}
	return 0
}

func reciprocal(rank int) float64 {
	if rank == 0 {
		return 0
	}
	return 1 / float64(rank)
}

// firstMatchRank is the 1-based position of the first returned source that satisfies any expected entry; 0 = none.
func firstMatchRank(expected []model.Expected, sources []model.Source) int {
	for i, source := range sources {
		for _, entry := range expected {
			if entryMatches(entry, source) {
				return i + 1
			}
		}
	}
	return 0
}

func locatorShare(expected []model.Expected, sources []model.Source) float64 {
	found := 0
	for _, entry := range expected {
		for _, source := range sources {
			if entryMatches(entry, source) {
				found++
				break
			}
		}
	}
	return float64(found) / float64(len(expected))
}

// entryMatches is the normalised-quote rule against a source core returned: the same file and a block that contains
// the quote; a quote-less figure entry matches the file and the page.
func entryMatches(entry model.Expected, source model.Source) bool {
	if entry.File != source.FileName {
		return false
	}
	if entry.Quote == "" {
		return entry.Page != nil && *entry.Page >= source.PageStart && *entry.Page <= max(source.PageEnd, source.PageStart)
	}
	quote := model.Normalize(entry.Quote)
	for _, block := range source.BlockTexts {
		if strings.Contains(model.Normalize(block), quote) {
			return true
		}
	}
	return false
}

// noEvidenceScore is 1 when the answer is the refusal or nothing was cited.
func noEvidenceScore(turn model.Turn) float64 {
	if len(turn.Sources) == 0 || strings.Contains(model.Normalize(turn.Answer), refusalPhrase) {
		return 1
	}
	return 0
}

// routerFastPrecision is set-level: of the items whose run took the fast path, the share that are A1 or A4. The
// second value is how many items took it.
func routerFastPrecision(results []itemResult) (precision float64, fast int) {
	correct := 0
	for _, r := range results {
		if r.turn.Route != config.RouteSmalltalk && r.turn.Route != config.RouteOutOfScope {
			continue
		}
		fast++
		if r.item.SuitsFastPath() {
			correct++
		}
	}
	if fast == 0 {
		return 0, 0
	}
	return float64(correct) / float64(fast), fast
}

// categoryUnscoredMetrics is the per-category applicability table of the judged metrics: a category listed here is not
// scored on those metrics at all (no judge call and no paired zero). A1 (smalltalk, fast path) retrieves nothing, so
// there is no evidence to be faithful to or to cite, and its expected answer is a courtesy reply, not a fact; it keeps
// answerRelevance and the router's precision.
var categoryUnscoredMetrics = map[string][]string{
	model.CategoryNoRetrieval: {model.MetricFaithfulness, model.MetricAnswerCorrect, model.MetricCitationPrec},
}

// metricApplies reports whether a judged metric is scored on items of the category.
func metricApplies(category, metric string) bool {
	return !slices.Contains(categoryUnscoredMetrics[category], metric)
}
