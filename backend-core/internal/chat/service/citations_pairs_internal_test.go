package service

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const pairsTestMaxRunes = 100

// pairsRun is a run that holds the given sources and nothing else the check needs.
func pairsRun(sources map[int][]evidenceBlock) *run {
	registry := newSourceRegistry()
	for n, blocks := range sources {
		registry.remember(n, blocks)
	}
	cfg := config.ChatConfig{CitationMaxPairs: 16, CitationEvidenceMaxRunes: pairsTestMaxRunes}
	return &run{svc: &RunServiceImpl{deps: RunDeps{Config: cfg}}, sources: registry}
}

// A block a marker names is the unit the claim was written from: neither its own length nor the room its neighbours
// take may cut it, or the block that carries the claim would never reach the judge.
func TestCitationPairs_NamedBlocksAreSentWholeWhateverTheBound(t *testing.T) {
	long := strings.Repeat("dòng đệm ", 30) + "kết luận cuối"
	r := pairsRun(map[int][]evidenceBlock{1: {{Label: "[1.1]", Text: long}, {Label: "[1.2]", Text: long + " hai"}}})

	pairs := r.citationPairs("Kết luận cuối là đúng [1.1][1.2].")

	require.Len(t, pairs, 1)
	require.Greater(t, utf8.RuneCountInString(long), pairsTestMaxRunes, "the fixture must exceed the bound")
	require.Equal(t, long+evidenceSeparator+long+" hai", pairs[0].Evidence)
}

func TestCitationPairs_ABareSourceIsStillBoundedByTheClaimsWords(t *testing.T) {
	filler := strings.Repeat("đệm ", 30)
	r := pairsRun(map[int][]evidenceBlock{1: {{Label: "[1.1]", Text: filler}, {Label: "[1.2]", Text: "hoàn tiền trong 7 ngày"}, {Label: "[1.3]", Text: filler}}})

	pairs := r.citationPairs("Hoàn tiền trong 7 ngày [1].")

	require.Len(t, pairs, 1)
	require.Contains(t, pairs[0].Evidence, "hoàn tiền trong 7 ngày")
	require.LessOrEqual(t, utf8.RuneCountInString(pairs[0].Evidence), pairsTestMaxRunes)
}

// "X [1.1]. [2.1]": the second marker is written after the full stop but still cites X, so X is judged on both blocks
// in one pair, not once on each.
func TestCitationPairs_MarkersAfterTheFullStopJoinTheSentenceBefore(t *testing.T) {
	r := pairsRun(map[int][]evidenceBlock{1: {{Label: "[1.1]", Text: "AAA"}}, 2: {{Label: "[2.1]", Text: "BBB"}}})

	pairs := r.citationPairs("Hoàn tiền [1.1]. [2.1] Câu kế tiếp [1.1].")

	require.Equal(t, []CitationPair{
		{SourceIDs: []string{"S1", "S2"}, Claim: "Hoàn tiền.", Evidence: "AAA" + evidenceSeparator + "BBB"},
		{SourceIDs: []string{"S1"}, Claim: "Câu kế tiếp.", Evidence: "AAA"},
	}, pairs)
}

// A lead-in states no fact, so its markers are judged against nothing; the sentences around it are judged as before.
func TestCitationPairs_ALeadInEndingWithAColonMakesNoPair(t *testing.T) {
	leadIns := map[string]string{
		"markers after the colon":  "Các bước như sau: [1.1][2.1]",
		"markers before the colon": "Các bước như sau [1.1][2.1]:",
		"bold":                     "**Các bước như sau:** [1.1][2.1]",
		"markers on the next line": "Các bước như sau:\n[1.1][2.1]",
	}
	for name, leadIn := range leadIns {
		t.Run(name, func(t *testing.T) {
			r := pairsRun(map[int][]evidenceBlock{1: {{Label: "[1.1]", Text: "AAA"}}, 2: {{Label: "[2.1]", Text: "BBB"}}})

			pairs := r.citationPairs("Câu trước [1.1].\n" + leadIn + "\nCâu sau [2.1].")

			require.Equal(t, []CitationPair{
				{SourceIDs: []string{"S1"}, Claim: "Câu trước.", Evidence: "AAA"},
				{SourceIDs: []string{"S2"}, Claim: "Câu sau.", Evidence: "BBB"},
			}, pairs)
		})
	}
}

// A colon inside a sentence is not a lead-in: the fact after it is judged with the label.
func TestCitationPairs_ALabelAndItsFactIsStillPaired(t *testing.T) {
	r := pairsRun(map[int][]evidenceBlock{1: {{Label: "[1.1]", Text: "AAA"}}})

	pairs := r.citationPairs("Hoàn tiền: trong 7 ngày [1.1].\n**Đổi trả:** trong 30 ngày [1.1]")

	require.Equal(t, []CitationPair{
		{SourceIDs: []string{"S1"}, Claim: "Hoàn tiền: trong 7 ngày.", Evidence: "AAA"},
		{SourceIDs: []string{"S1"}, Claim: "**Đổi trả:** trong 30 ngày", Evidence: "AAA"},
	}, pairs)
}

// Naming a block of a source that the sentence also cites as [n] must not send that block twice, or cut it with the
// bounded rest of the source.
func TestCitationPairs_ANamedBlockOfABareSourceIsSentOnceAndWhole(t *testing.T) {
	named := strings.Repeat("khối nêu tên ", 20) + "đoạn quyết định"
	r := pairsRun(map[int][]evidenceBlock{1: {{Label: "[1.1]", Text: "mở đầu ngắn"}, {Label: "[1.2]", Text: named}}})

	pairs := r.citationPairs("Đoạn quyết định [1.2][1].")

	require.Len(t, pairs, 1)
	require.Equal(t, []string{"S1"}, pairs[0].SourceIDs)
	require.Equal(t, 1, strings.Count(pairs[0].Evidence, "đoạn quyết định"))
	require.Contains(t, pairs[0].Evidence, named)
	require.Contains(t, pairs[0].Evidence, "mở đầu ngắn", "the rest of the source is still evidence")
}
