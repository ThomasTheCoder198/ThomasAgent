package logging

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"strings"
)

const (
	RedactedPlaceholder    = "[REDACTED]"
	keyBoundaryReplacement = "${1}_${2}"
	tokenCountKey          = "token_count"
)

// Matching whole words keeps usage fields such as input_tokens visible while csrf_token or X-Api-Key are hidden.
var (
	secretKeyWords     = map[string]bool{"secret": true, "password": true, "passwd": true, "token": true, "authorization": true, "cookie": true, "apikey": true}
	secretKeyPhrases   = []string{"api_key", "private_key"}
	keyWordSplitter    = regexp.MustCompile(`[^a-z0-9]+`)
	keyCamelBoundary   = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	keyAcronymBoundary = regexp.MustCompile(`([A-Z])([A-Z][a-z])`)
)

var secretValuePattern = regexp.MustCompile(`(?i)(bearer\s+\S+|sk-[a-z0-9_\-]{3,}\S*)`)
var connectionURLPattern = regexp.MustCompile(`(?i)(postgres(?:ql)?|redis(?:s)?)://[^\s` + "`" + `"<>]+`)

// RedactConnectionURLs removes DSNs that dependency errors may echo verbatim.
func RedactConnectionURLs(message string) string {
	return connectionURLPattern.ReplaceAllString(message, RedactedPlaceholder)
}

func isSecretKey(key string) bool {
	// JSON uses camelCase; retain its word boundaries before folding case so credential names stay recognizable.
	key = keyAcronymBoundary.ReplaceAllString(key, keyBoundaryReplacement)
	key = keyCamelBoundary.ReplaceAllString(key, keyBoundaryReplacement)
	k := strings.ToLower(key)
	if k == tokenCountKey {
		return false
	}
	for _, phrase := range secretKeyPhrases {
		if strings.Contains(strings.ReplaceAll(k, "-", "_"), phrase) {
			return true
		}
	}
	for _, word := range keyWordSplitter.Split(k, -1) {
		if secretKeyWords[word] {
			return true
		}
	}
	return false
}

func RedactValue(key string, v slog.Value) slog.Value {
	if isSecretKey(key) {
		return slog.StringValue(RedactedPlaceholder)
	}
	v = v.Resolve()
	switch v.Kind() {
	case slog.KindAny:
		if text, ok := plainText(v.Any()); ok {
			return slog.StringValue(secretValuePattern.ReplaceAllString(text, RedactedPlaceholder))
		}
		return slog.AnyValue(redactContainer(v.Any()))
	case slog.KindString:
		return slog.StringValue(secretValuePattern.ReplaceAllString(v.String(), RedactedPlaceholder))
	case slog.KindGroup:
		attrs := v.Group()
		out := make([]slog.Attr, len(attrs))
		for i, a := range attrs {
			out[i] = slog.Attr{Key: a.Key, Value: RedactValue(a.Key, a.Value.Resolve())}
		}
		return slog.GroupValue(out...)
	default:
		return v
	}
}

// plainText renders ids and named string types (uuid.UUID, a status enum) as text. Left as Any, the OTel bridge
// exports a uuid as a byte array and a named string as "unhandled: ...", so run_id could not be searched.
func plainText(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	v := reflect.ValueOf(value)
	switch {
	case v.Kind() == reflect.Array:
		// uuid.UUID is a [16]byte; the Stringer gives the canonical text.
		if stringer, ok := value.(fmt.Stringer); ok {
			return stringer.String(), true
		}
	case v.Kind() == reflect.String:
		if _, isNumber := value.(json.Number); !isNumber { // a number stays a number in the JSON output
			return v.String(), true
		}
	}
	return "", false
}

func redactContainer(value any) any {
	v := reflect.ValueOf(value)
	if !v.IsValid() {
		return value
	}
	switch v.Kind() {
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return value
		}
		out := make(map[string]any, v.Len())
		for _, key := range v.MapKeys() {
			out[key.String()] = RedactValue(key.String(), slog.AnyValue(v.MapIndex(key).Interface())).Any()
		}
		return out
	case reflect.Slice, reflect.Array:
		// Byte slices are encoded as binary strings, not structured log containers.
		if v.Type().Elem().Kind() == reflect.Uint8 || (v.Kind() == reflect.Slice && v.IsNil()) {
			return value
		}
		out := make([]any, v.Len())
		for i := range out {
			out[i] = RedactValue("", slog.AnyValue(v.Index(i).Interface())).Any()
		}
		return out
	default:
		return value
	}
}
