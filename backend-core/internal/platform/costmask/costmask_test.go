package costmask_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/costmask"
)

type row struct {
	Cost costmask.Cost `json:"costUsd,omitzero"`
	Name string        `json:"name"`
}

func TestCost_HiddenIsOmittedAndUnpricedStaysNull(t *testing.T) {
	usd := 0.25
	for name, tc := range map[string]struct {
		cost costmask.Cost
		want string
	}{
		"visible amount":  {costmask.Mask(&usd, true), `{"costUsd":0.25,"name":"a"}`},
		"visible unknown": {costmask.Mask(nil, true), `{"costUsd":null,"name":"a"}`},
		"hidden amount":   {costmask.Mask(&usd, false), `{"name":"a"}`},
		"hidden unknown":  {costmask.Mask(nil, false), `{"name":"a"}`},
	} {
		raw, err := json.Marshal(row{Cost: tc.cost, Name: "a"})
		require.NoError(t, err, name)
		require.JSONEq(t, tc.want, string(raw), name)
	}
}

func TestStripFrame(t *testing.T) {
	usage := `{"type":"data-usage","id":"r-usage","data":{"runId":"r","inputTokens":1,"costUsd":0.5,"ttftMs":2}}`
	out, ok := costmask.StripFrame([]byte(usage))
	require.True(t, ok)
	require.JSONEq(t, `{"type":"data-usage","id":"r-usage","data":{"runId":"r","inputTokens":1,"ttftMs":2}}`, string(out))

	other := []byte(`{"type":"text-delta","id":"t","delta":"costUsd data-usage"}`)
	same, ok := costmask.StripFrame(other)
	require.True(t, ok)
	require.Equal(t, string(other), string(same), "a chunk that is not a usage part passes through byte for byte")

	_, ok = costmask.StripFrame([]byte(`data-usage {broken`))
	require.False(t, ok, "an unreadable usage chunk is dropped, not sent with a price")
}

func TestStripParts(t *testing.T) {
	parts := json.RawMessage(`[{"type":"text","text":"hi"},{"type":"data-usage","data":{"inputTokens":3,"costUsd":0.1}}]`)
	require.JSONEq(t, `[{"type":"text","text":"hi"},{"type":"data-usage","data":{"inputTokens":3}}]`, string(costmask.StripParts(parts)))

	plain := json.RawMessage(`[{"type":"text","text":"hi"}]`)
	require.Equal(t, string(plain), string(costmask.StripParts(plain)))

	require.JSONEq(t, `[]`, string(costmask.StripParts(json.RawMessage(`data-usage nope`))))
}
