package dto_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
)

func keyView() model.KeyView {
	cap := 5.0
	return model.KeyView{Key: model.Key{ID: uuid.New(), Name: "k", Prefix: "mcp_abc", DailyCapUSD: &cap}, Status: "active", CallsToday: 3, SpendTodayUSD: 1.25}
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

// spendTodayUsd is consumed money (omitted without usage.read); dailyCapUsd is a setting and always stays.
func TestKeyResponse_SpendHiddenButCapKept(t *testing.T) {
	seen := asMap(t, dto.NewKeyResponse(keyView(), true))
	require.EqualValues(t, 1.25, seen["spendTodayUsd"], "the admin's wire shape is the plain number it always was")
	require.EqualValues(t, 5, seen["dailyCapUsd"])

	hidden := asMap(t, dto.NewKeyResponse(keyView(), false))
	require.NotContains(t, hidden, "spendTodayUsd")
	require.EqualValues(t, 5, hidden["dailyCapUsd"])
	require.EqualValues(t, 3, hidden["callsToday"], "call counts are not money")

	created := asMap(t, dto.NewKeyCreatedResponse(keyView(), "secret", "http://x", false))
	require.NotContains(t, created["key"], "spendTodayUsd")
	list := asMap(t, dto.NewKeyListResponse([]model.KeyView{keyView()}, "http://x", true, false))
	require.NotContains(t, list["items"].([]any)[0], "spendTodayUsd")
	list = asMap(t, dto.NewKeyListResponse([]model.KeyView{keyView()}, "http://x", true, true))
	require.EqualValues(t, 1.25, list["items"].([]any)[0].(map[string]any)["spendTodayUsd"])
}
