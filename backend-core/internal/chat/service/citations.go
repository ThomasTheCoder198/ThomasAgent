package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	stepKindCitationCheck  = convmodel.StepKindCitationCheck
	logCitationCheckFailed = "chat citation check failed"
	evidenceSeparator      = "\n"
	sentenceTerminators    = "!?…\n"
	fullStop               = '.'
	bracketOpen            = '['
	bracketClose           = ']'
)

var (
	// markerWithSpace removes a marker and the space before it, so "đổi trả [2.1]." reads "đổi trả.".
	markerWithSpace = regexp.MustCompile(`\s*\[\d+(?:\.\d+)?\]`)
	// leadingMarkers are markers written after the previous sentence's full stop.
	leadingMarkers = regexp.MustCompile(`^\s*(?:\[\d+(?:\.\d+)?\]\s*)+`)
)

// checkCitations is O4: one yes/no question per (claim, cited evidence) pair on role decision. It only flags (and, when
// CORE_CHAT_CITATION_REGENERATE_ENABLED, asks for one more answer as an extra part); no citations, no decider or any
// failure leaves the answer as it is (index Review Focus #5).
func (r *run) checkCitations() {
	if !r.svc.deps.Config.CitationCheckEnabled {
		return
	}
	pairs := r.citationPairs(r.answerSoFar())
	decider := r.decider()
	if len(pairs) == 0 || decider == nil || !r.mayHousekeep() {
		return
	}
	probabilities, err := r.askCitations(decider, pairs)
	if err != nil {
		return
	}
	if flags := r.flagsFor(pairs, probabilities); len(flags) > 0 {
		r.emit(model.CitationFlags{Flags: flags})
		if r.svc.deps.Config.CitationRegenerateEnabled {
			r.regenerateIfFlagged(flags)
		}
	}
}

// askCitations makes the one decision call and records it as a citation_check step.
func (r *run) askCitations(decider Decider, pairs []CitationPair) ([]float64, error) {
	r.status(model.StatusCheckingCitations)
	step := r.beginStep()
	callKey := r.nextCallKey()
	started := r.svc.deps.Now()
	checkCtx, cancel := context.WithTimeout(r.ctx, r.svc.deps.DecisionTimeout)
	defer cancel()
	callCtx, attempts := genkitx.WithAttempts(checkCtx)
	probabilities, usage, err := decider.CheckCitations(callCtx, pairs)
	if err == nil && len(probabilities) != len(pairs) {
		err = errors.ErrProviderUnavailable
	}
	if r.ctx.Err() != nil { // a Stop or lost lease meanwhile; an expired DecisionTimeout is a failed check
		err = context.Canceled
	}
	r.addUsage(r.logLLM(step, callKey, llmmodel.RoleDecision, r.decisionResolved, usage, llmTiming{started: started, attempts: attempts.Count()}, "", err))
	if err != nil {
		r.recordStep(step, stepKindCitationCheck, "", outcomeError, err, usage, started, citationDetail{Pairs: len(pairs)})
		if r.ctx.Err() == nil {
			r.svc.deps.Log.WarnContext(r.ctx, logCitationCheckFailed, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
		}
		return nil, err
	}
	r.recordStep(step, stepKindCitationCheck, "", outcomeSuccess, nil, usage, started, citationDetail{Pairs: len(pairs), Flagged: len(r.flagsFor(pairs, probabilities))})
	return probabilities, nil
}

// flagsFor keeps the pairs whose support probability is under CORE_CHAT_CITATION_FLAG_BELOW.
func (r *run) flagsFor(pairs []CitationPair, probabilities []float64) []model.CitationFlag {
	var flags []model.CitationFlag
	for i, probability := range probabilities {
		if probability < r.svc.deps.Config.CitationFlagBelow {
			flags = append(flags, model.CitationFlag{SourceID: pairs[i].SourceID, Claim: pairs[i].Claim, Probability: probability})
		}
	}
	return flags
}

// citationPairs is B2-11: each marker of a sentence pairs the sentence, markers removed, with the cited block or
// with all blocks of the cited source. Capped at CORE_CHAT_CITATION_MAX_PAIRS.
func (r *run) citationPairs(answer string) []CitationPair {
	var pairs []CitationPair
	previous := ""
	for _, sentence := range splitSentences(answer) {
		if lead := leadingMarkers.FindString(sentence); lead != "" {
			pairs = r.appendPairs(pairs, previous, lead)
			sentence = sentence[len(lead):]
		}
		claim := cleanClaim(sentence)
		if claim == "" {
			continue
		}
		pairs = r.appendPairs(pairs, claim, sentence)
		previous = claim
	}
	return pairs
}

func (r *run) appendPairs(pairs []CitationPair, claim, text string) []CitationPair {
	if claim == "" {
		return pairs
	}
	seen := map[string]bool{}
	for _, match := range model.CitationMarker.FindAllStringSubmatch(text, -1) {
		if len(pairs) >= r.svc.deps.Config.CitationMaxPairs {
			return pairs
		}
		n, err := strconv.Atoi(match[1])
		if err != nil || seen[match[0]] {
			continue
		}
		seen[match[0]] = true
		evidence := evidenceText(r.sources.evidence(n), n, match[2], claim, r.svc.deps.Config.CitationEvidenceMaxRunes)
		if evidence == "" { // a source this run never returned: nothing to check against
			continue
		}
		pairs = append(pairs, CitationPair{SourceID: sourceIDPrefix + strconv.Itoa(n), Claim: claim, Evidence: evidence})
	}
	return pairs
}

// evidenceText is the cited block ([n.k]) or the blocks of source n ([n]). A source whose blocks together pass max runes
// (0 = no bound) is cut to the blocks that share the most words with the claim, in their own order, so a long page is
// judged by the paragraphs that carry the claim, as a KB block would be.
func evidenceText(blocks []evidenceBlock, n int, block, claim string, max int) string {
	if block != "" {
		k, err := strconv.Atoi(block)
		if err != nil {
			return ""
		}
		label := fmt.Sprintf(labelFormat, n, k)
		for _, b := range blocks {
			if b.Label == label {
				return b.Text
			}
		}
		return ""
	}
	texts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		texts = append(texts, b.Text)
	}
	whole := strings.Join(texts, evidenceSeparator)
	if max <= 0 || utf8.RuneCountInString(whole) <= max {
		return whole
	}
	return boundedEvidence(texts, claim, max)
}

// boundedEvidence keeps the best-matching texts, taken by descending overlap with the claim (earlier first on a tie),
// until max runes; the best one alone is cut hard if it is longer than max.
func boundedEvidence(texts []string, claim string, max int) string {
	words := wordSet(claim)
	type scored struct{ index, score int }
	ranked := make([]scored, len(texts))
	for i, text := range texts {
		overlap := 0
		for word := range wordSet(text) {
			if words[word] {
				overlap++
			}
		}
		ranked[i] = scored{index: i, score: overlap}
	}
	sort.SliceStable(ranked, func(a, b int) bool { return ranked[a].score > ranked[b].score })
	kept, used := map[int]bool{}, 0
	for _, candidate := range ranked {
		size := utf8.RuneCountInString(texts[candidate.index])
		if len(kept) > 0 && used+size+len(evidenceSeparator) > max {
			continue
		}
		kept[candidate.index] = true
		used += size + len(evidenceSeparator)
	}
	var out []string
	for i, text := range texts {
		if kept[i] {
			out = append(out, text)
		}
	}
	joined := strings.Join(out, evidenceSeparator)
	if runes := []rune(joined); len(runes) > max {
		return string(runes[:max])
	}
	return joined
}

// wordSet is the lower-cased letter and digit runs of text.
func wordSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) }) {
		set[word] = true
	}
	return set
}

// splitSentences keeps trailing citation markers with the sentence they support.
// It ends at ! ? … or a newline, and at a full stop followed by markers, whitespace or the end,
// never inside [...] (labels like [1.2]) and never inside a number like 7.5.
func splitSentences(text string) []string {
	runes := []rune(text)
	var sentences []string
	start, depth := 0, 0
	for i, c := range runes {
		switch {
		case c == bracketOpen:
			depth++
		case c == bracketClose && depth > 0:
			depth--
		}
		if depth == 0 && endsSentence(runes, i) {
			end := trailingCitationEnd(runes, i+1)
			sentences = append(sentences, string(runes[start:end]))
			start = end
		}
	}
	if start < len(runes) {
		sentences = append(sentences, string(runes[start:]))
	}
	return sentences
}

// endsSentence recognizes full stops before citations without splitting decimal numbers.
func endsSentence(runes []rune, i int) bool {
	c := runes[i]
	if strings.ContainsRune(sentenceTerminators, c) {
		return true
	}
	return c == fullStop && (i+1 == len(runes) || unicode.IsSpace(runes[i+1]) || trailingCitationEnd(runes, i+1) > i+1)
}

func trailingCitationEnd(runes []rune, start int) int {
	for start < len(runes) && runes[start] == bracketOpen {
		match := model.CitationMarker.FindStringIndex(string(runes[start:]))
		if match == nil || match[0] != 0 {
			break
		}
		start += match[1] // Citation markers contain only ASCII characters.
	}
	return start
}

// cleanClaim removes markers and outer space; a sentence of only punctuation is no claim.
func cleanClaim(sentence string) string {
	claim := strings.TrimSpace(markerWithSpace.ReplaceAllString(sentence, ""))
	if strings.TrimFunc(claim, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsPunct(c) }) == "" {
		return ""
	}
	return claim
}
