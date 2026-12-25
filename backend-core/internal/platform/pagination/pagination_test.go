package pagination

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

var testLimits = Limits{Default: 3, Max: 5}

func TestParse(t *testing.T) {
	p, err := Parse("", "", testLimits)
	require.NoError(t, err)
	require.Equal(t, Params{Limit: 3}, p)
	require.Equal(t, 4, p.Fetch())

	p, err = Parse("abc", "5", testLimits)
	require.NoError(t, err)
	require.Equal(t, Params{Cursor: "abc", Limit: 5}, p)

	for _, bad := range []string{"0", "-1", "6", "x", "1.5"} {
		_, err = Parse("", bad, testLimits)
		require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err), bad)
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	for _, key := range []string{"Acme", "a|b|c", "", "tiếng Việt"} {
		pos, err := Decode(Encode(key, "id-1"))
		require.NoError(t, err)
		require.Equal(t, Position{Key: key, ID: "id-1"}, pos)
	}
}

func TestDecodeRejectsGarbage(t *testing.T) {
	for _, bad := range []string{"!!!", Encode("k", "")[:2], "bm9zZXA"} {
		_, err := Decode(bad)
		require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err), bad)
	}
}

func TestTimeCursorKeepsTheLegacyWireFormat(t *testing.T) {
	at := time.Date(2026, 11, 4, 10, 0, 0, 123456789, time.UTC)
	got, id, err := DecodeTime(EncodeTime(at, "9f1c"))
	require.NoError(t, err)
	require.True(t, at.Equal(got))
	require.Equal(t, "9f1c", id)
	// base64url("2026-11-04T10:00:00.123456789Z|9f1c"), what every pre-helper codec produced.
	require.Equal(t, "MjAyNi0xMS0wNFQxMDowMDowMC4xMjM0NTY3ODlafDlmMWM", EncodeTime(at, "9f1c"))

	_, _, err = DecodeTime(Encode("not-a-time", "x"))
	require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err))
}

func TestTrim(t *testing.T) {
	cursorOf := func(n int) string { return Encode("k", string(rune('a'+n))) }
	p := Params{Limit: 2}

	page := Trim([]int{0, 1, 2}, p, cursorOf)
	require.Equal(t, []int{0, 1}, page.Items)
	require.Equal(t, cursorOf(1), page.NextCursor)
	info := page.Info(p)
	require.Equal(t, 2, info.Limit)
	require.Equal(t, cursorOf(1), *info.Cursor)

	last := Trim([]int{0, 1}, p, cursorOf)
	require.Equal(t, []int{0, 1}, last.Items)
	require.Empty(t, last.NextCursor)
	require.Nil(t, last.Info(p).Cursor)

	empty := Trim[int](nil, p, cursorOf)
	require.NotNil(t, empty.Items)
	require.Empty(t, empty.Items)
}

func TestSearchPattern(t *testing.T) {
	require.Nil(t, SearchPattern("  "))
	require.Equal(t, `%a\%b%`, *SearchPattern(" a%b "))
}

func TestEscapeLike(t *testing.T) {
	require.Equal(t, `100\%\_\\x`, EscapeLike(`100%_\x`))
}

func TestDecodeTimeID(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	id := uuid.New()

	gotAt, gotID, err := DecodeTimeID(EncodeTime(at, id.String()))

	require.NoError(t, err)
	require.True(t, at.Equal(gotAt))
	require.Equal(t, id, gotID)
	for _, cursor := range []string{EncodeTime(at, "not-a-uuid"), Encode("not-a-time", id.String()), "!!!"} {
		_, _, err := DecodeTimeID(cursor)
		require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err), cursor)
	}
}
