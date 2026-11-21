package service

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

// The id is the join key between a step's detail and the tool part the browser shows, so it must stay short and plain
// whatever a provider sends.
func TestSafeToolCallID_ValidatesAndBoundsProviderIDs(t *testing.T) {
	boundary := strings.Repeat("a", maxToolCallIDRunes)
	multibyte := strings.Repeat("é", maxToolCallIDRunes+1)
	cases := map[string]struct{ in, want string }{
		"a valid id is kept":                       {"call_1", "call_1"},
		"every allowed punctuation is kept":        {"call-1.a:b_c", "call-1.a:b_c"},
		"an empty id stays empty for the fallback": {"", ""},
		"an id of exactly the limit is kept":       {boundary, boundary},
		"one rune over the limit is cut":           {boundary + "a", boundary},
		"the limit counts runes, not bytes":        {multibyte, strings.Repeat("_", maxToolCallIDRunes)},
		"a space and a slash become underscores":   {"call 1/x", "call_1_x"},
		"a multibyte rune becomes one underscore":  {"callé1", "call_1"},
		"an invalid UTF-8 byte becomes one":        {"call\xff1", "call_1"},
		"a slash in a path is replaced":            {"../etc", ".._etc"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := safeToolCallID(tc.in)

			require.Equal(t, tc.want, got)
			require.LessOrEqual(t, utf8.RuneCountInString(got), maxToolCallIDRunes)
			require.True(t, utf8.ValidString(got))
		})
	}
}

func TestStepDetail_RouterCarriesConfidence(t *testing.T) {
	require.JSONEq(t, `{"route":"smalltalk","confidence":0.93,"calibrated":true}`,
		string(jsonForDetail(routerDetail{Route: "smalltalk", Confidence: 0.93, Calibrated: true})))
}

func TestStepDetail_RouterCarriesTheDistribution(t *testing.T) {
	detail := routerDetail{Route: "out_of_scope", Confidence: 0.45, Calibrated: true, Probabilities: map[string]float64{"out_of_scope": 0.5, "smalltalk": 0.4}}
	require.JSONEq(t, `{"route":"out_of_scope","confidence":0.45,"calibrated":true,"probabilities":{"out_of_scope":0.5,"smalltalk":0.4}}`, string(jsonForDetail(detail)))
}

func TestStepDetail_ToolCarriesCallIDAndTrace(t *testing.T) {
	detail := toolDetail{ToolCallID: "call_1", RagxTraceID: "0af7651916cd43dd8448eb211c80319c"}
	got, err := json.Marshal(detail)
	require.NoError(t, err)
	require.JSONEq(t, `{"toolCallId":"call_1","ragxTraceId":"0af7651916cd43dd8448eb211c80319c"}`, string(got))
}

func TestStepDetail_ModelCarriesPromptSizesAndTools(t *testing.T) {
	detail := modelDetail{PromptRunes: promptRunes{System: 1200, History: 300}, ToolsOffered: []string{"kb_search", "kb_outline"}}
	require.JSONEq(t, `{"promptRunes":{"system":1200,"history":300,"summary":0},"toolsOffered":["kb_search","kb_outline"]}`, string(jsonForDetail(detail)))
}

func TestStepDetail_CitationAndCompactionMetadata(t *testing.T) {
	require.JSONEq(t, `{"pairs":4,"flagged":1}`, string(jsonForDetail(citationDetail{Pairs: 4, Flagged: 1})))
	require.JSONEq(t, `{"summarizedTurns":2}`, string(jsonForDetail(compactionDetail{SummarizedTurns: 2})))
	require.JSONEq(t, `{}`, string(jsonForDetail(struct{}{})))
}

// The text-free guarantee of the whole loop is TestStepDetail_NeverContainsText in run_loop_test.go; this one pins the
// trace id check in the tool detail marshaler.
func TestStepDetail_ToolDetailOmitsAMalformedTraceID(t *testing.T) {
	raw := jsonForDetail(toolDetail{ToolCallID: "call_1", RagxTraceID: "not-hex"})
	require.JSONEq(t, `{"toolCallId":"call_1"}`, string(raw))
}
