package manifest_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/manifest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestParse_RejectsPatternPropertiesAtEverySchemaLevel(t *testing.T) {
	locations := map[string]struct{ schema, path string }{
		"root":       {"type: object, additionalProperties: false, patternProperties: VALUE", ""},
		"property":   {"type: object, additionalProperties: false, properties: {x: {type: object, additionalProperties: false, patternProperties: VALUE}}", "/properties/x"},
		"array item": {"type: object, additionalProperties: false, properties: {x: {type: array, items: {type: object, additionalProperties: false, patternProperties: VALUE}}}", "/properties/x/items"},
		"definition": {"type: object, additionalProperties: false, $defs: {x: {type: object, additionalProperties: false, patternProperties: VALUE}}", "/$defs/x"},
		"branch":     {"type: object, additionalProperties: false, anyOf: [{patternProperties: VALUE}]", "/anyOf/0"},
	}
	for name, location := range locations {
		for _, value := range []string{`{".*": {type: string}}`, "{}", "false", "null"} {
			t.Run(name+"/"+value, func(t *testing.T) {
				doc := manifestWithReviewSchema(strings.ReplaceAll(location.schema, "VALUE", value))
				_, _, err := manifest.Parse([]byte(doc), limits)
				require.Error(t, err)
				require.Equal(t, errors.FieldCodeNotClosed, fieldsOf(t, err)["tools/0/inputSchema"+location.path])
			})
		}
	}
}

func TestParse_RejectsAdditionalPropertiesOtherThanFalse(t *testing.T) {
	for _, value := range []string{"true", "{}", "null", "{type: string}"} {
		for _, declaration := range []string{"type: object, ", ""} {
			t.Run(declaration+value, func(t *testing.T) {
				schema := "type: object, additionalProperties: false, properties: {x: {" + declaration + "additionalProperties: " + value + "}}"
				_, _, err := manifest.Parse([]byte(manifestWithReviewSchema(schema)), limits)
				require.Error(t, err)
				require.Equal(t, errors.FieldCodeNotClosed, fieldsOf(t, err)["tools/0/inputSchema/properties/x"])
			})
		}
	}
}

func TestParse_AllowsPropertyNamesAndUnevaluatedPropertiesFalse(t *testing.T) {
	schema := "type: object, additionalProperties: false, properties: {city: {type: string}}, propertyNames: {pattern: '^[a-z]+$'}, unevaluatedProperties: false"
	m, _, err := manifest.Parse([]byte(manifestWithReviewSchema(schema)), limits)
	require.NoError(t, err)
	compiled, err := manifest.CompileInputSchema(m.Tools[0].InputSchema)
	require.NoError(t, err)
	require.NoError(t, compiled.Validate(map[string]any{"city": "Paris"}))
	require.Error(t, compiled.Validate(map[string]any{"kb_id": "foreign"}))
}

func TestParse_DefaultTimeoutRespectsConfiguredCap(t *testing.T) {
	bounded := limits
	bounded.MaxTimeout = time.Second
	_, _, err := manifest.Parse([]byte(valid), bounded)
	require.Error(t, err)
	require.Equal(t, errors.FieldCodeInvalid, fieldsOf(t, err)["tools/0/timeoutMs"])
	explicit := strings.Replace(valid, "readOnly: true", "readOnly: true\n    timeoutMs: 1000", 1)
	m, _, err := manifest.Parse([]byte(explicit), bounded)
	require.NoError(t, err)
	require.Equal(t, 1000, m.Tools[0].TimeoutMS)
}

func manifestWithReviewSchema(schema string) string {
	return strings.Split(valid, "    inputSchema:")[0] + "    inputSchema: {" + schema + "}\n"
}
