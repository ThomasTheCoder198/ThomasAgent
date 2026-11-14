package base62

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRandom_LengthAlphabetAndBiasSkip(t *testing.T) {
	// 0xff bytes are skipped (>= 248); the 32 valid bytes then fill the request.
	source := bytes.NewReader(append(bytes.Repeat([]byte{0xff}, readChunk), bytes.Repeat([]byte{61}, readChunk)...))
	out, err := Random(source, 10)
	require.NoError(t, err)
	require.Equal(t, "zzzzzzzzzz", out)
	require.True(t, Is(out))
	require.False(t, Is("a-b"))
}

func TestRandom_ShortReaderFails(t *testing.T) {
	_, err := Random(bytes.NewReader([]byte{1}), 5)
	require.Error(t, err)
}
