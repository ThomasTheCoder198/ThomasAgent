package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
)

// sourceMarker finds the citation markers of an answer: `[n]` cites source S{n} and `[n.k]` its block k (prompt.go and
// ragx LABEL_FORMAT; the chat's own citation check reads the same two forms).
var sourceMarker = regexp.MustCompile(`\[(\d+)(?:\.(\d+))?\]`)

// markerWithSpace removes a marker with the space before it, so "ngày [1.2]." reads "ngày.".
var markerWithSpace = regexp.MustCompile(`\s*\[\d+(?:\.\d+)?\]`)

const (
	// blockLabelFormat is ragx's LABEL_FORMAT, which core keeps when it renumbers sources run-wide.
	blockLabelFormat = "[%s.%s]"
)

// judgeCall is one judge request already bound to its inputs.
type judgeCall func(ctx context.Context, judge Judge) (float64, genkitx.Usage, error)

// judgeCallFor returns the call a metric needs for this item, or false when the metric does not apply to it:
// faithfulness needs an answer and evidence, citation precision needs cited pairs, relevance needs an answer and
// correctness needs an expected answer (A2, A3, A6).
func judgeCallFor(metric string, item model.Item, turn model.Turn) (judgeCall, bool) {
	answer := strings.TrimSpace(turn.Answer)
	if answer == "" || !metricApplies(item.Category, metric) {
		return nil, false
	}
	switch metric {
	case model.MetricFaithfulness:
		evidence := evidenceOf(turn)
		return func(ctx context.Context, j Judge) (float64, genkitx.Usage, error) {
			return j.Faithfulness(ctx, turn.Answer, evidence)
		}, len(evidence) > 0
	case model.MetricCitationPrec:
		pairs := citationPairs(turn)
		return func(ctx context.Context, j Judge) (float64, genkitx.Usage, error) {
			return j.CitationPrecision(ctx, pairs)
		}, len(pairs) > 0
	case model.MetricAnswerRelevance:
		return func(ctx context.Context, j Judge) (float64, genkitx.Usage, error) {
			return j.AnswerRelevance(ctx, item.Question, turn.Answer)
		}, true
	case model.MetricAnswerCorrect:
		return func(ctx context.Context, j Judge) (float64, genkitx.Usage, error) {
			return j.AnswerCorrectness(ctx, turn.Answer, item.ExpectedAnswer)
		}, item.ExpectedAnswer != ""
	}
	return nil, false
}

func evidenceOf(turn model.Turn) []string {
	var evidence []string
	for _, source := range turn.Sources {
		evidence = append(evidence, source.BlockTexts...)
	}
	return evidence
}

// citationPairs pairs each line of the answer with the evidence its markers cite: the block for `[n.k]`, every block
// of source S{n} for `[n]`. A marker whose source or block this run never returned cites nothing.
func citationPairs(turn model.Turn) []model.Pair {
	var pairs []model.Pair
	for _, sentence := range strings.FieldsFunc(turn.Answer, func(r rune) bool { return r == '\n' }) {
		var cited []string
		for _, match := range sourceMarker.FindAllStringSubmatch(sentence, -1) {
			if text := evidenceFor(turn.Sources, match[1], match[2]); text != "" {
				cited = append(cited, text)
			}
		}
		if len(cited) > 0 {
			pairs = append(pairs, model.Pair{Claim: strings.TrimSpace(markerWithSpace.ReplaceAllString(sentence, "")), Evidence: strings.Join(cited, "\n")})
		}
	}
	return pairs
}

// evidenceFor is the text a marker points at: one block when the marker names it, else all blocks of the source.
func evidenceFor(sources []model.Source, number, block string) string {
	for _, source := range sources {
		if source.ID != chatmodel.SourceIDPrefix+number {
			continue
		}
		if block == "" {
			return strings.Join(source.BlockTexts, "\n")
		}
		label := fmt.Sprintf(blockLabelFormat, number, block)
		for i, text := range source.BlockTexts {
			if i < len(source.BlockLabels) && source.BlockLabels[i] == label {
				return text
			}
		}
	}
	return ""
}

// judgeItem runs every applicable metric `repeats` times through the guarded judge. Each call's ledger key names the
// eval run, the item, the metric and the repeat, so a rerun of the same call is idempotent in the ledger.
func (s *RunnerServiceImpl) judgeItem(ctx context.Context, evalRunID uuid.UUID, item model.Item, turn model.Turn, repeats int) (map[string][]float64, error) {
	scores := map[string][]float64{}
	for _, metric := range s.deps.JudgeMetrics {
		call, applies := judgeCallFor(metric, item, turn)
		if !applies {
			continue
		}
		for repeat := 1; repeat <= repeats; repeat++ {
			scoped := WithJudgeScope(ctx, JudgeScope{EvalRunID: evalRunID, ItemID: item.ID, Repeat: repeat})
			score, _, err := call(scoped, s.judge)
			if err != nil {
				return nil, err
			}
			scores[metric] = append(scores[metric], score)
		}
	}
	return scores, nil
}

// guardedJudge checks the daily budget before every judge call (never after it), so a call that starts under the cap
// finishes and one that starts over it is refused before any provider call or ledger row.
type guardedJudge struct {
	inner Judge
	gate  BudgetGate
}

func newGuardedJudge(inner Judge, gate BudgetGate) Judge {
	return guardedJudge{inner: inner, gate: gate}
}

func (g guardedJudge) Faithfulness(ctx context.Context, answer string, evidence []string) (float64, genkitx.Usage, error) {
	if err := g.gate.CheckDaily(ctx); err != nil {
		return 0, genkitx.Usage{}, err
	}
	return g.inner.Faithfulness(ctx, answer, evidence)
}

func (g guardedJudge) CitationPrecision(ctx context.Context, pairs []model.Pair) (float64, genkitx.Usage, error) {
	if err := g.gate.CheckDaily(ctx); err != nil {
		return 0, genkitx.Usage{}, err
	}
	return g.inner.CitationPrecision(ctx, pairs)
}

func (g guardedJudge) AnswerRelevance(ctx context.Context, question, answer string) (float64, genkitx.Usage, error) {
	if err := g.gate.CheckDaily(ctx); err != nil {
		return 0, genkitx.Usage{}, err
	}
	return g.inner.AnswerRelevance(ctx, question, answer)
}

func (g guardedJudge) AnswerCorrectness(ctx context.Context, answer, expected string) (float64, genkitx.Usage, error) {
	if err := g.gate.CheckDaily(ctx); err != nil {
		return 0, genkitx.Usage{}, err
	}
	return g.inner.AnswerCorrectness(ctx, answer, expected)
}
