package canonicaljson

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSHA256IgnoresKeyOrderAndWhitespace(t *testing.T) {
	a, err := SHA256(json.RawMessage(`{"b":1,"a":{"y":2,"x":3}}`))
	require.NoError(t, err)
	b, err := SHA256(json.RawMessage(` { "a": {"x":3,"y":2}, "b": 1 } `))
	require.NoError(t, err)
	require.Equal(t, a, b)
	require.Len(t, a, 64)
}

func TestSHA256KeepsNumberSpelling(t *testing.T) {
	a, err := SHA256(json.RawMessage(`{"n":1.0}`))
	require.NoError(t, err)
	b, err := SHA256(json.RawMessage(`{"n":1}`))
	require.NoError(t, err)
	require.NotEqual(t, a, b)
	big1, _ := SHA256(json.RawMessage(`{"n":9007199254740993}`))
	big2, _ := SHA256(json.RawMessage(`{"n":9007199254740992}`))
	require.NotEqual(t, big1, big2)
}

func TestSHA256RejectsInvalidJSON(t *testing.T) {
	_, err := SHA256(json.RawMessage(`invalid`))
	require.Error(t, err)
	_, err = SHA256(make(chan int))
	require.Error(t, err)
}
