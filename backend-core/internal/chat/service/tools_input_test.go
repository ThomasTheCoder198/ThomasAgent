package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScrubInput_PreservesExactJSONNumbers(t *testing.T) {
	input := json.RawMessage(`{"id":9007199254740993,"nested":{"value":0.1234567890123456789},"tenant_id":"untrusted"}`)
	scrubbed, err := scrubInput(input)
	require.NoError(t, err)
	require.Equal(t, `{"id":9007199254740993,"nested":{"value":0.1234567890123456789}}`, string(scrubbed))
}
