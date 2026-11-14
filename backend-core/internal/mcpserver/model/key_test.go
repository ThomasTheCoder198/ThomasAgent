package model

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestNewSecret_FormatAndPrefix(t *testing.T) {
	secret, prefix, err := NewSecret(bytes.NewReader(bytes.Repeat([]byte{7}, 64)))
	require.NoError(t, err)
	require.Len(t, secret, SecretLength)
	require.Equal(t, 36, len(secret))
	require.True(t, strings.HasPrefix(secret, SecretPrefix))
	require.Equal(t, secret[:PrefixLength], prefix)
	require.True(t, IsSecretFormat(secret))
	require.Len(t, HashSecret(secret), 32)
	require.NotEqual(t, HashSecret(secret), HashSecret(secret+"x"))
}

func TestIsSecretFormat_RejectsMalformed(t *testing.T) {
	good := SecretPrefix + strings.Repeat("a", SecretRandomLength)
	require.True(t, IsSecretFormat(good))
	for name, bad := range map[string]string{
		"empty":        "",
		"no prefix":    strings.Repeat("a", SecretLength),
		"short":        good[:len(good)-1],
		"long":         good + "a",
		"non base62":   SecretPrefix + strings.Repeat("-", SecretRandomLength),
		"widget key":   "wk_" + strings.Repeat("a", SecretRandomLength+1),
		"bearer inner": "Bearer " + good,
	} {
		require.False(t, IsSecretFormat(bad), name)
	}
}

func fieldErrorOf(t *testing.T, err error) (field, code string) {
	t.Helper()
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	require.Equal(t, errors.CodeValidationFailed, app.Code)
	fields, ok := app.Details["fields"].([]map[string]string)
	require.True(t, ok)
	require.Len(t, fields, 1)
	return fields[0]["field"], fields[0]["code"]
}

func intp(v int) *int           { return &v }
func floatp(v float64) *float64 { return &v }

func TestNormalizeInput_Bounds(t *testing.T) {
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	future, past := now.Add(time.Hour), now.Add(-time.Hour)
	for _, tc := range []struct {
		name        string
		in          KeyInput
		field, code string
	}{
		{"empty name", KeyInput{Name: "   "}, FieldName, errors.FieldCodeRequired},
		{"81 runes", KeyInput{Name: strings.Repeat("ế", 81)}, FieldName, errors.FieldCodeInvalid},
		{"rate 0", KeyInput{Name: "a", RatePerMinute: intp(0)}, FieldRatePerMinute, errors.FieldCodeInvalid},
		{"rate 601", KeyInput{Name: "a", RatePerMinute: intp(601)}, FieldRatePerMinute, errors.FieldCodeInvalid},
		{"cap 0", KeyInput{Name: "a", DailyCapUSD: floatp(0)}, FieldDailyCapUSD, errors.FieldCodeInvalid},
		{"cap rounds to 0", KeyInput{Name: "a", DailyCapUSD: floatp(0.00001)}, FieldDailyCapUSD, errors.FieldCodeInvalid},
		{"cap too large", KeyInput{Name: "a", DailyCapUSD: floatp(1e12)}, FieldDailyCapUSD, errors.FieldCodeInvalid},
		{"past expiry", KeyInput{Name: "a", ExpiresAt: &past}, FieldExpiresAt, errors.FieldCodeInvalid},
		{"expiry now", KeyInput{Name: "a", ExpiresAt: &now}, FieldExpiresAt, errors.FieldCodeInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			field, code := fieldErrorOf(t, NormalizeInput(&tc.in, now, 80))
			require.Equal(t, tc.field, field)
			require.Equal(t, tc.code, code)
		})
	}

	in := KeyInput{Name: "  Claude Code  ", RatePerMinute: intp(600), DailyCapUSD: floatp(0.00015), ExpiresAt: &future}
	require.NoError(t, NormalizeInput(&in, now, 80))
	require.Equal(t, "Claude Code", in.Name)
	require.InDelta(t, 0.0002, *in.DailyCapUSD, 1e-12) // ties away from zero, like numeric
	require.NoError(t, NormalizeInput(&KeyInput{Name: strings.Repeat("ế", 80), RatePerMinute: intp(1)}, now, 80))
}

func TestKeyStatus(t *testing.T) {
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	before, after := now.Add(-time.Minute), now.Add(time.Minute)
	require.Equal(t, KeyActive, Key{}.Status(now))
	require.Equal(t, KeyActive, Key{ExpiresAt: &after}.Status(now))
	require.Equal(t, KeyExpired, Key{ExpiresAt: &before}.Status(now))
	require.Equal(t, KeyExpired, Key{ExpiresAt: &now}.Status(now))
	require.Equal(t, KeyRevoked, Key{RevokedAt: &before, ExpiresAt: &before}.Status(now), "revoked wins over expired")
}

func TestApplyPatch(t *testing.T) {
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	key := Key{Name: "old", RatePerMinute: intp(5), DailyCapUSD: floatp(2), ExpiresAt: &future}
	name := "  new "
	got, err := key.ApplyPatch(KeyPatch{Name: &name, RatePerMinute: Optional[int]{Present: true}}, now, 80)
	require.NoError(t, err)
	require.Equal(t, "new", got.Name)
	require.Nil(t, got.RatePerMinute, "explicit null clears")
	require.Equal(t, 2.0, *got.DailyCapUSD, "absent keeps")
	require.Equal(t, &future, got.ExpiresAt)
	require.Equal(t, []string{FieldName, FieldRatePerMinute}, ChangedFields(key, got))

	badName := " "
	_, err = key.ApplyPatch(KeyPatch{Name: &badName}, now, 80)
	field, _ := fieldErrorOf(t, err)
	require.Equal(t, FieldName, field)
	_, err = key.ApplyPatch(KeyPatch{ExpiresAt: Optional[time.Time]{Present: true, Value: &now}}, now, 80)
	field, _ = fieldErrorOf(t, err)
	require.Equal(t, FieldExpiresAt, field)
}
