package model

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func limits() InputLimits {
	return InputLimits{MaxOrigins: 3, MaxGreetingRunes: 10, DevHTTPHosts: devHosts}
}

func validInput() WidgetInput {
	return WidgetInput{Enabled: true, AllowedOrigins: []string{"https://a.example"}, CitationVisibility: "snippet",
		IdentityForm: "off", Greeting: "Xin chào", Locale: "vi"}
}

func fieldOf(t *testing.T, err error) string {
	t.Helper()
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	require.Equal(t, errors.CodeValidationFailed, app.Code)
	fields := app.Details["fields"].([]map[string]string)
	return fields[0]["field"]
}

func TestNormalizeInput_NormalisesAndDeduplicatesOrigins(t *testing.T) {
	in := validInput()
	in.AllowedOrigins = []string{"https://A.example", "https://a.example:443", "http://localhost:8300"}
	require.NoError(t, NormalizeInput(&in, limits()))
	require.Equal(t, []string{"https://a.example", "http://localhost:8300"}, in.AllowedOrigins)
}

func TestNormalizeInput_NilOriginsBecomeAnEmptyList(t *testing.T) {
	in := validInput()
	in.AllowedOrigins = nil
	require.NoError(t, NormalizeInput(&in, limits()))
	require.NotNil(t, in.AllowedOrigins)
	require.Empty(t, in.AllowedOrigins)
}

func TestNormalizeInput_BadOriginReportsItsIndexOnly(t *testing.T) {
	in := validInput()
	in.AllowedOrigins = []string{"https://a.example", "https://*.x.com"}
	err := NormalizeInput(&in, limits())
	require.ErrorIs(t, err, errors.ErrWidgetOriginInvalid)
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	require.Equal(t, map[string]any{"origin": 1}, app.Details)
}

func TestNormalizeInput_TooManyOrigins(t *testing.T) {
	in := validInput()
	in.AllowedOrigins = []string{"https://a.example", "https://b.example", "https://c.example", "https://d.example"}
	require.Equal(t, FieldAllowedOrigins, fieldOf(t, NormalizeInput(&in, limits())))
}

func TestNormalizeInput_GreetingLimitCountsRunes(t *testing.T) {
	in := validInput()
	in.Greeting = strings.Repeat("ệ", 10)
	require.NoError(t, NormalizeInput(&in, limits()))
	in.Greeting = strings.Repeat("ệ", 11)
	require.Equal(t, FieldGreeting, fieldOf(t, NormalizeInput(&in, limits())))
}

func TestNormalizeInput_Enumerations(t *testing.T) {
	for field, mutate := range map[string]func(*WidgetInput){
		FieldCitationVisibility: func(in *WidgetInput) { in.CitationVisibility = "full" },
		FieldIdentityForm:       func(in *WidgetInput) { in.IdentityForm = "maybe" },
		FieldLocale:             func(in *WidgetInput) { in.Locale = "fr" },
	} {
		in := validInput()
		mutate(&in)
		require.Equal(t, field, fieldOf(t, NormalizeInput(&in, limits())), field)
	}
	in := validInput()
	in.Locale = ""
	require.Equal(t, FieldLocale, fieldOf(t, NormalizeInput(&in, limits())))
}

func TestNormalizeInput_AccentColor(t *testing.T) {
	in := validInput()
	color := "#1A2B3C"
	in.AccentColor = &color
	require.NoError(t, NormalizeInput(&in, limits()))
	require.Equal(t, "#1a2b3c", *in.AccentColor)
	for _, bad := range []string{"red", "#12345", "#12345g", "1a2b3c"} {
		in := validInput()
		in.AccentColor = &bad
		require.Equal(t, FieldAccentColor, fieldOf(t, NormalizeInput(&in, limits())), bad)
	}
}

func TestNormalizeInput_Caps(t *testing.T) {
	negative, huge, ok := -0.01, 1e9, 1.23456
	for field, mutate := range map[string]func(*WidgetInput){
		FieldDailyUSD:        func(in *WidgetInput) { in.DailyUSD = &negative },
		FieldVisitorDailyUSD: func(in *WidgetInput) { in.VisitorDailyUSD = &huge },
	} {
		in := validInput()
		mutate(&in)
		require.Equal(t, field, fieldOf(t, NormalizeInput(&in, limits())), field)
	}
	in := validInput()
	in.DailyUSD = &ok
	require.NoError(t, NormalizeInput(&in, limits()))
	require.InDelta(t, 1.2346, *in.DailyUSD, 1e-9, "rounded to the numeric(12,4) scale")
}

func TestNormalizeInput_Retention(t *testing.T) {
	in := validInput()
	require.NoError(t, NormalizeInput(&in, limits()))
	require.Nil(t, in.RetentionDays, "left for the service to default or keep")
	for _, days := range []int{0, -1, 3651} {
		in := validInput()
		in.RetentionDays = &days
		require.Equal(t, FieldRetentionDays, fieldOf(t, NormalizeInput(&in, limits())), days)
	}
	days := 3650
	in.RetentionDays = &days
	require.NoError(t, NormalizeInput(&in, limits()))
}

func TestNormalizeInput_CapsRoundDecimalTiesWithoutDrift(t *testing.T) {
	for _, tc := range []struct{ input, want float64 }{
		{0.00015, 0.0002}, {0.00035, 0.0004}, {1.23445, 1.2345},
		{99_999_999.9999, 99_999_999.9999},
	} {
		in := validInput()
		in.DailyUSD, in.VisitorDailyUSD = &tc.input, &tc.input
		require.NoError(t, NormalizeInput(&in, limits()))
		require.Equal(t, tc.want, *in.DailyUSD)
		require.Equal(t, tc.want, *in.VisitorDailyUSD)
		require.NoError(t, NormalizeInput(&in, limits()))
		require.Equal(t, tc.want, *in.DailyUSD, "normalisation is idempotent")
	}
}

func TestChangedFields_NamesFieldsNeverValues(t *testing.T) {
	before := Widget{Enabled: true, AllowedOrigins: []string{"https://a.example"}, CitationVisibility: "snippet", IdentityForm: "off",
		Greeting: "Xin chào", Locale: "vi", RetentionDays: 90}
	after := before
	require.Empty(t, ChangedFields(before, after))
	after.Greeting = "Hello"
	after.Enabled = false
	after.AllowedOrigins = []string{"https://b.example"}
	cap := 2.0
	after.DailyUSD = &cap
	require.Equal(t, []string{FieldAllowedOrigins, FieldDailyUSD, FieldEnabled, FieldGreeting}, ChangedFields(before, after))
}

func TestEmbedSnippet(t *testing.T) {
	want := `<script async src="http://localhost:8085/widget/loader.js" data-widget-key="wk_000000000000000000000000"></script>`
	require.Equal(t, want, EmbedSnippet("http://localhost:8085", "wk_000000000000000000000000"))
	require.Equal(t, want, EmbedSnippet("http://localhost:8085/", "wk_000000000000000000000000"))
}
