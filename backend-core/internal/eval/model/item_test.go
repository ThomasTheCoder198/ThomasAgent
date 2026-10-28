package model_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

func TestParseSet_ReadsSchemaV2Lines(t *testing.T) {
	set := `{"id":"g-1","lang":"vi","category":"A2","subtype":"table","format":"pdf","question":"phí?","expectedAnswer":"299.000","expected":[{"file":"a.pdf","page":3,"quote":"299.000"}]}
{"id":"g-2","lang":"vi","category":"A3","question":"còn gì nữa?","history":[{"role":"user","text":"hỏi"},{"role":"assistant","text":"đáp"}],"expected":[{"file":"a.pdf","quote":"x"}]}

{"id":"g-3","lang":"vi","category":"A1","question":"xin chào","expected":[]}`
	items, err := model.ParseSet(strings.NewReader(set))
	require.NoError(t, err)
	require.Len(t, items, 3)
	require.Equal(t, 3, *items[0].Expected[0].Page)
	require.Equal(t, []string{"hỏi"}, items[1].WarmupTexts(), "only user turns replay live")
	require.True(t, items[2].NoEvidence())
}

func TestParseSet_ABrokenLineIsAnErrorNamingTheLine(t *testing.T) {
	cases := map[string]string{
		"line 2: history is only allowed on A3": `{"id":"a","lang":"vi","category":"A1","question":"q","expected":[]}` + "\n" +
			`{"id":"b","lang":"vi","category":"A2","question":"q","history":[{"role":"user","text":"t"}],"expected":[{"file":"f","quote":"q"}]}`,
		"line 1: A2 items need a non-empty expected":           `{"id":"a","lang":"vi","category":"A2","question":"q","expected":[]}`,
		"line 1: A5 items must have an empty expected":         `{"id":"a","lang":"vi","category":"A5","question":"q","expected":[{"file":"f","quote":"q"}]}`,
		"line 1: A3 items need a non-empty history":            `{"id":"a","lang":"vi","category":"A3","question":"q","expected":[{"file":"f","quote":"q"}]}`,
		"line 2: duplicate id":                                 `{"id":"a","lang":"vi","category":"A1","question":"q","expected":[]}` + "\n" + `{"id":"a","lang":"vi","category":"A1","question":"q","expected":[]}`,
		"line 1: invalid JSON":                                 `{"id":`,
		"line 1: expected quote may be empty only on a figure": `{"id":"a","lang":"vi","category":"A2","question":"q","expected":[{"file":"f","page":2,"quote":""}]}`,
	}
	for want, line := range cases {
		t.Run(want, func(t *testing.T) {
			_, err := model.ParseSet(strings.NewReader(line))
			require.ErrorContains(t, err, want)
		})
	}
}

func TestParseSet_AFigureEntryMayHaveAPageAndNoQuote(t *testing.T) {
	_, err := model.ParseSet(strings.NewReader(`{"id":"a","lang":"vi","category":"A2","subtype":"figure","question":"q","expected":[{"file":"f","page":2,"quote":""}]}`))
	require.NoError(t, err)
}

func TestNormalize_IsNFCLowerCaseWithCollapsedSpaces(t *testing.T) {
	decomposed := "Phí thường\n  niên" // "Phí" with a combining acute accent
	require.Equal(t, "phí thường niên", model.Normalize(decomposed))
}

func TestWarmupTurns_CountsTheUserTurnsOfEveryA3Item(t *testing.T) {
	items := []model.Item{
		{Category: model.CategoryFollowUp, History: []model.HistoryTurn{{Role: "user", Text: "a"}, {Role: "assistant", Text: "b"}, {Role: "user", Text: "c"}}},
		{Category: model.CategoryDocumentQA},
	}
	require.Equal(t, 2, model.WarmupTurns(items))
}
