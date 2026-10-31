package manifest_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/manifest"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

var limits = manifest.Limits{MaxBytes: 262144, MaxTimeout: 30 * time.Second, RequireService: true}

const valid = `schemaVersion: 1
id: weather
name: Weather
version: 1.4.0
service: {baseUrl: "https://weather.example.com/api"}
tools:
  - name: get_forecast
    description: Forecast for a city
    route: /tools/get_forecast
    readOnly: true
    inputSchema:
      type: object
      additionalProperties: false
      required: [city]
      properties: {city: {type: string, maxLength: 80}}
`

func fieldsOf(t *testing.T, err error) map[string]string {
	t.Helper()
	app := errors.ToAppError(err)
	require.Equal(t, errors.CodeValidationFailed, app.Code, "error: %v", err)
	out := map[string]string{}
	for _, f := range app.Details["fields"].([]map[string]string) { // the shape errors.FieldError builds
		out[f["field"]] = f["code"]
	}
	return out
}

func TestParse_ValidManifestGetsDefaults(t *testing.T) {
	m, sum, err := manifest.Parse([]byte(valid), limits)
	require.NoError(t, err)
	require.Len(t, sum, 64)
	require.Equal(t, "weather", m.ID)
	require.Equal(t, "https://weather.example.com/api", m.BaseURL)
	tool := m.Tools[0]
	require.Equal(t, 10000, tool.TimeoutMS)
	require.Equal(t, appmodel.FailureModeSkip, tool.FailureMode)
	require.True(t, tool.ReadOnly)
	require.True(t, tool.Idempotent, "idempotent defaults to readOnly")
	require.False(t, tool.Public)
}

func TestParse_HashIgnoresYAMLFormatting(t *testing.T) {
	reordered := "# comment\nname: Weather\nid: weather\nschemaVersion: 1\n" + strings.SplitN(valid, "version: 1.4.0\n", 2)[1]
	reordered = strings.Replace(reordered, "name: Weather\n", "name: Weather\nversion: 1.4.0\n", 1)
	_, a, err := manifest.Parse([]byte(valid), limits)
	require.NoError(t, err)
	_, b, err := manifest.Parse([]byte(reordered), limits)
	require.NoError(t, err)
	require.Equal(t, a, b)
}

func TestParse_Rejections(t *testing.T) {
	cases := map[string]struct {
		edit  func(string) string
		field string
		code  string
	}{
		"not yaml":      {func(string) string { return "a: [" }, "manifest", errors.FieldCodeInvalid},
		"duplicate key": {func(s string) string { return s + "id: other\n" }, "manifest", errors.FieldCodeInvalid},
		"bad slug":      {func(s string) string { return strings.Replace(s, "id: weather", "id: Weather_1", 1) }, "id", errors.FieldCodeInvalid},
		"bad semver":    {func(s string) string { return strings.Replace(s, "1.4.0", "1.4", 1) }, "version", errors.FieldCodeInvalid},
		"missing service": {func(s string) string {
			return strings.Replace(s, `service: {baseUrl: "https://weather.example.com/api"}`+"\n", "", 1)
		}, "service", errors.FieldCodeRequired},
		"timeout over cap": {func(s string) string {
			return strings.Replace(s, "readOnly: true", "readOnly: true\n    timeoutMs: 30001", 1)
		}, "tools/0/timeoutMs", errors.FieldCodeInvalid},
		"bad failure mode": {func(s string) string {
			return strings.Replace(s, "readOnly: true", "readOnly: true\n    failureMode: retry", 1)
		}, "tools/0/failureMode", errors.FieldCodeInvalid},
		"route traversal":    {func(s string) string { return strings.Replace(s, "/tools/get_forecast", "/tools/../admin", 1) }, "tools/0/route", errors.FieldCodeInvalid},
		"route double slash": {func(s string) string { return strings.Replace(s, "/tools/get_forecast", "//evil.example/x", 1) }, "tools/0/route", errors.FieldCodeInvalid},
		"root not closed":    {func(s string) string { return strings.Replace(s, "      additionalProperties: false\n", "", 1) }, "tools/0/inputSchema", errors.FieldCodeNotClosed},
		"scope key": {func(s string) string {
			return strings.Replace(s, "properties: {city:", "properties: {kb_id: {type: string}, city:", 1)
		}, "tools/0/inputSchema/properties/kb_id", errors.FieldCodeScopeKey},
		"http public host": {func(s string) string { return strings.Replace(s, "https://weather", "http://weather", 1) }, "service/baseUrl", errors.FieldCodeURLNotAllowed},
		"private ip literal": {func(s string) string {
			return strings.Replace(s, "https://weather.example.com/api", "https://10.0.0.5/api", 1)
		}, "service/baseUrl", errors.FieldCodeURLNotAllowed},
		"metadata ip": {func(s string) string {
			return strings.Replace(s, "https://weather.example.com/api", "https://169.254.169.254/latest", 1)
		}, "service/baseUrl", errors.FieldCodeURLNotAllowed},
		"numeric host": {func(s string) string {
			return strings.Replace(s, "https://weather.example.com/api", "https://2130706433/", 1)
		}, "service/baseUrl", errors.FieldCodeURLNotAllowed},
		"userinfo":            {func(s string) string { return strings.Replace(s, "https://weather", "https://u:p@weather", 1) }, "service/baseUrl", errors.FieldCodeURLNotAllowed},
		"query in base":       {func(s string) string { return strings.Replace(s, "/api\"", "/api?x=1\"", 1) }, "service/baseUrl", errors.FieldCodeURLNotAllowed},
		"duplicate tool name": {func(s string) string { return s + strings.SplitN(valid, "tools:\n", 2)[1] }, "tools/1/name", errors.FieldCodeDuplicate},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := manifest.Parse([]byte(c.edit(valid)), limits)
			require.Equal(t, c.code, fieldsOf(t, err)[c.field], "fields: %v", fieldsOf(t, err))
		})
	}
}

func TestParse_RejectsOpenNestedObjects(t *testing.T) {
	nested := map[string]string{
		"property":   "properties: {city: {type: object, properties: {x: {type: string}}}}",
		"array item": "properties: {city: {type: array, items: {type: object, properties: {x: {type: string}}}}}",
		"anyOf":      "properties: {city: {anyOf: [{type: string}, {type: object}]}}",
	}
	for name, props := range nested {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(valid, "properties: {city: {type: string, maxLength: 80}}", props, 1)
			doc = strings.Replace(doc, "required: [city]", "required: []", 1)
			_, _, err := manifest.Parse([]byte(doc), limits)
			codes := fieldsOf(t, err)
			found := false
			for field, code := range codes {
				if code == errors.FieldCodeNotClosed && strings.HasPrefix(field, "tools/0/inputSchema/") {
					found = true
				}
			}
			require.True(t, found, "fields: %v", codes)
		})
	}
	defs := strings.Replace(valid, "properties: {city: {type: string, maxLength: 80}}",
		"properties: {city: {$ref: \"#/$defs/c\"}}\n      $defs: {c: {type: object}}", 1)
	_, _, err := manifest.Parse([]byte(defs), limits)
	require.Equal(t, errors.FieldCodeNotClosed, fieldsOf(t, err)["tools/0/inputSchema/$defs/c"])
}

func TestParse_RejectsRemoteRef(t *testing.T) {
	for _, ref := range []string{"http://169.254.169.254/latest/meta-data", "file:///etc/passwd", "https://example.com/s.json"} {
		doc := strings.Replace(valid, "properties: {city: {type: string, maxLength: 80}}", "properties: {city: {$ref: \""+ref+"\"}}", 1)
		_, _, err := manifest.Parse([]byte(doc), limits)
		require.Equal(t, errors.FieldCodeRemoteRef, fieldsOf(t, err)["tools/0/inputSchema/properties/city/$ref"], ref)
	}
	require.Zero(t, manifest.LoaderCallsForTest(), "the deny loader is never reached for a remote ref")
}

func TestParse_RejectsTooDeepAndTooLarge(t *testing.T) {
	deep := "{type: string}"
	for range 9 {
		deep = "{type: object, additionalProperties: false, properties: {a: " + deep + "}}"
	}
	doc := strings.Replace(valid, "properties: {city: {type: string, maxLength: 80}}", "properties: {city: "+deep+"}", 1)
	_, _, err := manifest.Parse([]byte(doc), limits)
	require.Contains(t, fieldsOf(t, err), "tools/0/inputSchema")
	require.Equal(t, errors.FieldCodeTooDeep, fieldsOf(t, err)["tools/0/inputSchema"])

	_, _, err = manifest.Parse([]byte(valid+strings.Repeat("#", limits.MaxBytes)), limits)
	require.Equal(t, errors.FieldCodeTooLarge, fieldsOf(t, err)["manifest"])
}

func TestParse_RagxManifestWithoutServiceIsValidWhenNotRequired(t *testing.T) {
	doc := strings.Replace(valid, `service: {baseUrl: "https://weather.example.com/api"}`+"\n", "", 1)
	_, _, err := manifest.Parse([]byte(doc), manifest.Limits{MaxBytes: limits.MaxBytes, MaxTimeout: limits.MaxTimeout})
	require.NoError(t, err)
}

func TestSchema_MatchesContract(t *testing.T) {
	contract, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "contracts", "app-manifest.schema.json"))
	require.NoError(t, err)
	require.JSONEq(t, string(contract), string(manifest.SchemaJSON()), "run task gen")
}
