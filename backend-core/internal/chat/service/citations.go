package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"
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
	sentenceTerminators    = "!?\n"
	fullStop               = '.'
	ellipsis               = '…'
	bracketOpen            = '['
	bracketClose           = ']'
	parenOpen              = '('
	parenClose             = ')'
	leadInEnd              = ":"
	// emphasisMarks close bold or italic text, which hides the colon of "**Steps:**".
	emphasisMarks = "*_"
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
	r.recordStep(step, stepKindCitationCheck, "", outcomeSuccess, nil, usage, started, citationDetail{Pairs: len(pairs), Flagged: r.flaggedPairs(probabilities)})
	return probabilities, nil
}

// flagsFor keeps the pairs whose support probability is under CORE_CHAT_CITATION_FLAG_BELOW. A pair judged on the
// evidence of several sources flags each of them, because the evidence fails together and the UI marks pills by source.
func (r *run) flagsFor(pairs []CitationPair, probabilities []float64) []model.CitationFlag {
	var flags []model.CitationFlag
	for i, probability := range probabilities {
		if !r.unsupported(probability) {
			continue
		}
		for _, sourceID := range pairs[i].SourceIDs {
			flags = append(flags, model.CitationFlag{SourceID: sourceID, Claim: pairs[i].Claim, Probability: probability})
		}
	}
	return flags
}

// flaggedPairs counts the pairs flagsFor flags, so the step detail compares like with like with its pair count.
func (r *run) flaggedPairs(probabilities []float64) int {
	count := 0
	for _, probability := range probabilities {
		if r.unsupported(probability) {
			count++
		}
	}
	return count
}

func (r *run) unsupported(probability float64) bool {
	return probability < r.svc.deps.Config.CitationFlagBelow
}

// citationPairs is B2-11: a sentence, markers removed, is one pair with every block its markers cite (all blocks of a
// source cited as [n]), capped at CORE_CHAT_CITATION_MAX_PAIRS.
func (r *run) citationPairs(answer string) []CitationPair {
	var sentences []citedSentence
	for _, sentence := range splitSentences(answer) {
		lead := leadingMarkers.FindString(sentence)
		if lead != "" && len(sentences) > 0 { // written after the full stop: they cite the sentence before, with its own markers
			sentences[len(sentences)-1].text += lead
		}
		sentence = sentence[len(lead):]
		if claim := cleanClaim(sentence); claim != "" {
			sentences = append(sentences, citedSentence{claim: claim, text: sentence})
		}
	}
	var pairs []CitationPair
	for _, sentence := range sentences {
		if !isLeadIn(sentence.claim) {
			pairs = r.appendPair(pairs, sentence)
		}
	}
	return pairs
}

// citedSentence is a claim and the text that carries its markers.
type citedSentence struct{ claim, text string }

// isLeadIn is true for a claim that ends with a colon: it introduces what follows and states no fact, so judging it
// would flag correct sources. It is asked only when pairing, so markers on the next line stay with the lead-in.
func isLeadIn(claim string) bool {
	return strings.HasSuffix(strings.TrimRight(claim, emphasisMarks), leadInEnd)
}

// appendPair judges the markers of one sentence together: stacked markers ("[9.7][9.8]", "[3.4][4.4]") often split one
// claim across blocks or sources, so each cited block alone would fail a claim that the blocks support jointly. A claim
// that no cited block supports, alone or together, still fails.
func (r *run) appendPair(pairs []CitationPair, sentence citedSentence) []CitationPair {
	if len(pairs) >= r.svc.deps.Config.CitationMaxPairs {
		return pairs
	}
	cited := r.citedEvidence(sentence)
	if len(cited.texts) == 0 { // sources this run never returned: nothing to check against
		return pairs
	}
	return append(pairs, CitationPair{SourceIDs: cited.sourceIDs, Claim: sentence.claim, Evidence: strings.Join(cited.texts, evidenceSeparator)})
}

// citedEvidence is what the markers of a sentence point at: the sources in first-cited order and the evidence text of
// each marker once, in citation order.
type citedEvidence struct {
	sourceIDs []string
	texts     []string
}

// citedMarker is a marker that points at blocks this run returned.
type citedMarker struct {
	n      int
	named  bool
	blocks []evidenceBlock
}

func (r *run) citedMarkers(text string) []citedMarker {
	var markers []citedMarker
	for _, match := range model.CitationMarker.FindAllStringSubmatch(text, -1) {
		n, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		if blocks := citedBlocks(r.sources.evidence(n), n, match[2]); len(blocks) > 0 {
			markers = append(markers, citedMarker{n: n, named: match[2] != "", blocks: blocks})
		}
	}
	return markers
}

// citedEvidence bounds only the blocks of a source cited as [n]: a block a marker names is the unit the claim was
// written from, so it goes whole and joining it with others never costs it the room it needs. A source cited as [n] and
// by name sends the named blocks once, as named.
func (r *run) citedEvidence(sentence citedSentence) citedEvidence {
	markers := r.citedMarkers(sentence.text)
	named := map[string]bool{}
	for _, m := range markers {
		if m.named {
			named[m.blocks[0].Label] = true
		}
	}
	var cited citedEvidence
	seenSources, seenTexts := map[int]bool{}, map[string]bool{}
	for _, m := range markers {
		if !seenSources[m.n] {
			seenSources[m.n] = true
			cited.sourceIDs = append(cited.sourceIDs, model.SourceIDPrefix+strconv.Itoa(m.n))
		}
		text := m.blocks[0].Text
		if !m.named {
			text = boundedSource(withoutLabels(m.blocks, named), sentence.claim, r.svc.deps.Config.CitationEvidenceMaxRunes)
		}
		if text != "" && !seenTexts[text] {
			seenTexts[text] = true
			cited.texts = append(cited.texts, text)
		}
	}
	return cited
}

func withoutLabels(blocks []evidenceBlock, labels map[string]bool) []evidenceBlock {
	return slices.DeleteFunc(slices.Clone(blocks), func(b evidenceBlock) bool { return labels[b.Label] })
}

// citedBlocks is the block a marker names ([n.k]) or every block of source n ([n]); none for a block that does not exist.
func citedBlocks(blocks []evidenceBlock, n int, block string) []evidenceBlock {
	if block == "" {
		return blocks
	}
	k, err := strconv.Atoi(block)
	if err != nil {
		return nil
	}
	label := fmt.Sprintf(labelFormat, n, k)
	for _, b := range blocks {
		if b.Label == label {
			return []evidenceBlock{b}
		}
	}
	return nil
}

// boundedSource joins the blocks of a source cited as [n]. Blocks that together pass maxRunes (0 = no bound) are cut to
// the ones that share the most words with the claim, in their own order, so a long page is judged by the paragraphs
// that carry the claim, as a KB block would be.
func boundedSource(blocks []evidenceBlock, claim string, maxRunes int) string {
	texts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		texts = append(texts, b.Text)
	}
	whole := strings.Join(texts, evidenceSeparator)
	if maxRunes <= 0 || utf8.RuneCountInString(whole) <= maxRunes {
		return whole
	}
	return boundedEvidence(texts, claim, maxRunes)
}

// boundedEvidence keeps the best-matching texts, taken by descending overlap with the claim (earlier first on a tie),
// until maxRunes; the best one alone is cut hard if it is longer than maxRunes.
func boundedEvidence(texts []string, claim string, maxRunes int) string {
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
		if len(kept) > 0 && used+size+len(evidenceSeparator) > maxRunes {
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
	if runes := []rune(joined); len(runes) > maxRunes {
		return string(runes[:maxRunes])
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
// It ends at ! ? or a newline, and at a full stop or an ellipsis followed by markers, whitespace or the end,
// never inside [...] (labels like [1.2]), never inside a number like 7.5 and never at an ellipsis inside (...).
func splitSentences(text string) []string {
	runes := []rune(text)
	var sentences []string
	start := 0
	var open nesting
	for i, c := range runes {
		open.track(c)
		if open.brackets == 0 && endsSentence(runes, i, open.parens > 0) {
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

// nesting counts the [ and ( still open; a stray closer never goes below zero.
type nesting struct{ brackets, parens int }

func (n *nesting) track(c rune) {
	switch {
	case c == bracketOpen:
		n.brackets++
	case c == bracketClose && n.brackets > 0:
		n.brackets--
	case c == parenOpen:
		n.parens++
	case c == parenClose && n.parens > 0:
		n.parens--
	}
}

// endsSentence recognizes full stops before citations without splitting decimal numbers. An ellipsis is a pause inside
// a sentence unless it closes one, so it also ends nothing inside parentheses or before a word.
func endsSentence(runes []rune, i int, insideParens bool) bool {
	c := runes[i]
	switch {
	case isEllipsis(runes, i):
		return !insideParens && endsBeforeBoundary(runes, i)
	case strings.ContainsRune(sentenceTerminators, c):
		return true
	}
	return c == fullStop && endsBeforeBoundary(runes, i)
}

// isEllipsis is the single character … or the last dot of ".." and longer runs.
func isEllipsis(runes []rune, i int) bool {
	return runes[i] == ellipsis || (runes[i] == fullStop && i > 0 && runes[i-1] == fullStop)
}

// endsBeforeBoundary is true when runes[i] is followed by the end, whitespace or citation markers.
func endsBeforeBoundary(runes []rune, i int) bool {
	return i+1 == len(runes) || unicode.IsSpace(runes[i+1]) || trailingCitationEnd(runes, i+1) > i+1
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
