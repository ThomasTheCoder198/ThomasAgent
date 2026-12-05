package dto_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

// todaySpendUsd is consumed money; dailyUsd and visitorDailyUsd are settings a member with widget.update edits.
func TestWidgetResponse_SpendHiddenButCapsKept(t *testing.T) {
	daily, perVisitor := 10.0, 1.0
	view := model.WidgetView{Widget: model.Widget{DailyUSD: &daily, VisitorDailyUSD: &perVisitor}, TodaySpendUSD: 2.5}

	seen := asMap(t, dto.NewWidgetResponse(view, true))
	require.EqualValues(t, 2.5, seen["todaySpendUsd"], "the admin's wire shape is unchanged")
	hidden := asMap(t, dto.NewWidgetResponse(view, false))
	require.NotContains(t, hidden, "todaySpendUsd")
	require.EqualValues(t, 10, hidden["dailyUsd"])
	require.EqualValues(t, 1, hidden["visitorDailyUsd"])
}

func TestVisitorResponse_SpendHidden(t *testing.T) {
	visitors := []model.Visitor{{ID: "v1", ConversationCount: 2, SpendUSD: 0.75}}

	seen := asMap(t, dto.NewVisitorResponses(visitors, true)[0])
	require.EqualValues(t, 0.75, seen["spendUsd"])
	hidden := asMap(t, dto.NewVisitorResponses(visitors, false)[0])
	require.NotContains(t, hidden, "spendUsd")
	require.EqualValues(t, 2, hidden["conversationCount"])
}
