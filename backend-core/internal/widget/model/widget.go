package model

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

type CitationVisibility string

const (
	CitationSnippet CitationVisibility = "snippet"
	CitationViewer  CitationVisibility = "viewer"
)

type IdentityForm string

const (
	IdentityOff      IdentityForm = "off"
	IdentityOptional IdentityForm = "optional"
	IdentityRequired IdentityForm = "required"
)

const (
	LocaleVI = "vi"
	LocaleEN = "en"

	// Limits match the CHECK constraints of the widgets table (migration 20261103000001).
	RetentionDaysMin = 1
	RetentionDaysMax = 3650
	// USD precision matches numeric(12,4): four decimals, eight integer digits.
	usdDecimalPlaces = 4
	usdMax           = 99_999_999.9999

	// JSON field names, used in field errors and in the audit list of changed fields (never their values).
	FieldEnabled            = "enabled"
	FieldAllowedOrigins     = "allowedOrigins"
	FieldCitationVisibility = "citationVisibility"
	FieldIdentityForm       = "identityForm"
	FieldGreeting           = "greeting"
	FieldAccentColor        = "accentColor"
	FieldLocale             = "locale"
	FieldDailyUSD           = "dailyUsd"
	FieldVisitorDailyUSD    = "visitorDailyUsd"
	FieldRetentionDays      = "retentionDays"

	embedSnippetFormat = `<script async src="%s/widget/loader.js" data-widget-key="%s"></script>`
)

var accentColorPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// Widget is an Agent's public chat widget; an Agent has at most one (OD-2).
type Widget struct {
	ID, AgentID        uuid.UUID
	TenantID           string
	PublicKey          string
	Enabled            bool
	AllowedOrigins     []string
	CitationVisibility CitationVisibility
	IdentityForm       IdentityForm
	Greeting, Locale   string
	AccentColor        *string
	DailyUSD           *float64
	VisitorDailyUSD    *float64
	RetentionDays      int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// WidgetInput is the operator's settings for a widget. RetentionDays nil means "the configured default on create,
// unchanged on update"; a nil cap means no cap.
type WidgetInput struct {
	Enabled            bool
	AllowedOrigins     []string
	CitationVisibility CitationVisibility
	IdentityForm       IdentityForm
	Greeting, Locale   string
	AccentColor        *string
	DailyUSD           *float64
	VisitorDailyUSD    *float64
	RetentionDays      *int
}

// InputLimits are the configured bounds NormalizeInput checks against (CORE_WIDGET_*).
type InputLimits struct {
	MaxOrigins       int
	MaxGreetingRunes int
	DevHTTPHosts     []string
}

// NormalizeInput trims, normalises and validates in, in place. Every error names a field or the index of the bad
// origin and never echoes a submitted value.
func NormalizeInput(in *WidgetInput, limits InputLimits) error {
	origins, err := normalizeOrigins(in.AllowedOrigins, limits)
	if err != nil {
		return err
	}
	in.AllowedOrigins = origins
	if err := normalizeChoices(in); err != nil {
		return err
	}
	in.Greeting = strings.TrimSpace(in.Greeting)
	if utf8.RuneCountInString(in.Greeting) > limits.MaxGreetingRunes {
		return errors.FieldError(FieldGreeting, errors.FieldCodeTooLarge)
	}
	if err := normalizeAccent(in); err != nil {
		return err
	}
	if in.DailyUSD, err = normalizeCap(in.DailyUSD, FieldDailyUSD); err != nil {
		return err
	}
	if in.VisitorDailyUSD, err = normalizeCap(in.VisitorDailyUSD, FieldVisitorDailyUSD); err != nil {
		return err
	}
	if in.RetentionDays != nil && (*in.RetentionDays < RetentionDaysMin || *in.RetentionDays > RetentionDaysMax) {
		return errors.FieldError(FieldRetentionDays, errors.FieldCodeInvalid)
	}
	return nil
}

func normalizeAccent(in *WidgetInput) error {
	if in.AccentColor == nil {
		return nil
	}
	color := strings.ToLower(strings.TrimSpace(*in.AccentColor))
	if !accentColorPattern.MatchString(color) {
		return errors.FieldError(FieldAccentColor, errors.FieldCodeInvalid)
	}
	in.AccentColor = &color
	return nil
}

// normalizeChoices checks the three enumerated settings.
func normalizeChoices(in *WidgetInput) error {
	if !slices.Contains([]CitationVisibility{CitationSnippet, CitationViewer}, in.CitationVisibility) {
		return enumError(FieldCitationVisibility, string(in.CitationVisibility))
	}
	if !slices.Contains([]IdentityForm{IdentityOff, IdentityOptional, IdentityRequired}, in.IdentityForm) {
		return enumError(FieldIdentityForm, string(in.IdentityForm))
	}
	if !slices.Contains([]string{LocaleVI, LocaleEN}, in.Locale) {
		return enumError(FieldLocale, in.Locale)
	}
	return nil
}

// normalizeOrigins returns a non-nil, de-duplicated list. The bad entry is reported by index so the response never
// echoes more than the operator already knows.
func normalizeOrigins(raw []string, limits InputLimits) ([]string, error) {
	if len(raw) > limits.MaxOrigins {
		return nil, errors.FieldError(FieldAllowedOrigins, errors.FieldCodeTooLarge)
	}
	origins := make([]string, 0, len(raw))
	for i, entry := range raw {
		origin, err := NormalizeOrigin(entry, limits.DevHTTPHosts)
		if err != nil {
			return nil, errors.ErrWidgetOriginInvalid.WithDetails(map[string]any{"origin": i})
		}
		if !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}
	return origins, nil
}

// enumError distinguishes a missing value from an unknown one without echoing the latter.
func enumError(field, value string) error {
	if value == "" {
		return errors.FieldError(field, errors.FieldCodeRequired)
	}
	return errors.FieldError(field, errors.FieldCodeInvalid)
}

// normalizeCap rounds a cap to the numeric(12,4) scale; a negative, non-finite or too large value is refused.
func normalizeCap(value *float64, field string) (*float64, error) {
	if value == nil {
		return nil, nil
	}
	if math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 || *value > usdMax {
		return nil, errors.FieldError(field, errors.FieldCodeInvalid)
	}
	// Round the decimal representation, like PostgreSQL numeric, rather than multiplying a binary float:
	// 0.00015 * 10000 falls below 1.5 and would silently lower the operator's cap.
	decimal, _ := new(big.Rat).SetString(strconv.FormatFloat(*value, 'f', -1, 64))
	rounded, err := strconv.ParseFloat(decimal.FloatString(usdDecimalPlaces), 64)
	if err != nil {
		return nil, errors.ErrInternalError.WithCause(err)
	}
	return &rounded, nil
}

// Apply returns the widget with the operator's settings; id, key and timestamps are kept.
func (w Widget) Apply(in WidgetInput, defaultRetentionDays int) Widget {
	w.Enabled, w.AllowedOrigins = in.Enabled, in.AllowedOrigins
	w.CitationVisibility, w.IdentityForm = in.CitationVisibility, in.IdentityForm
	w.Greeting, w.Locale, w.AccentColor = in.Greeting, in.Locale, in.AccentColor
	w.DailyUSD, w.VisitorDailyUSD = in.DailyUSD, in.VisitorDailyUSD
	switch {
	case in.RetentionDays != nil:
		w.RetentionDays = *in.RetentionDays
	case w.RetentionDays == 0:
		w.RetentionDays = defaultRetentionDays
	}
	return w
}

// ChangedFields names the settings that differ, sorted; the audit row carries names only, never a greeting or an origin.
func ChangedFields(before, after Widget) []string {
	changed := []string{}
	for _, c := range []struct {
		name string
		same bool
	}{
		{FieldEnabled, before.Enabled == after.Enabled},
		{FieldAllowedOrigins, slices.Equal(before.AllowedOrigins, after.AllowedOrigins)},
		{FieldCitationVisibility, before.CitationVisibility == after.CitationVisibility},
		{FieldIdentityForm, before.IdentityForm == after.IdentityForm},
		{FieldGreeting, before.Greeting == after.Greeting},
		{FieldAccentColor, equalPointers(before.AccentColor, after.AccentColor)},
		{FieldLocale, before.Locale == after.Locale},
		{FieldDailyUSD, equalPointers(before.DailyUSD, after.DailyUSD)},
		{FieldVisitorDailyUSD, equalPointers(before.VisitorDailyUSD, after.VisitorDailyUSD)},
		{FieldRetentionDays, before.RetentionDays == after.RetentionDays},
	} {
		if !c.same {
			changed = append(changed, c.name)
		}
	}
	slices.Sort(changed)
	return changed
}

func equalPointers[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// EmbedSnippet is the one-line script tag the operator pastes into a site; publicOrigin is the widget listener's origin.
func EmbedSnippet(publicOrigin, key string) string {
	return fmt.Sprintf(embedSnippetFormat, strings.TrimRight(publicOrigin, "/"), key)
}

// WidgetView is a widget as the operator API reads it: the stored settings plus what is derived from them.
type WidgetView struct {
	Widget        Widget
	EmbedSnippet  string
	TodaySpendUSD float64
}

// LogFieldWidgetID is the log field that names a widget.
const LogFieldWidgetID = "widget_id"
