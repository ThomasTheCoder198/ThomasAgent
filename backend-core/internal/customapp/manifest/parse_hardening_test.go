package manifest_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/manifest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestParse_RejectsYAMLShapesThatAreNotAManifest(t *testing.T) {
	cases := map[string]string{
		"empty":              "",
		"two documents":      valid + "---\n" + valid,
		"alias":              strings.Replace(valid, "name: Weather", "name: &n Weather\ndescription: *n", 1),
		"non-string key":     valid + "1: x\n",
		"root is a sequence": "- a\n- b\n",
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := manifest.Parse([]byte(doc), limits)
			require.Equal(t, errors.FieldCodeInvalid, fieldsOf(t, err)["manifest"])
		})
	}
}

func TestParse_ReportsEveryFieldOfTheFailingStage(t *testing.T) {
	doc := strings.Replace(valid, "id: weather", "id: Weather_1", 1)
	doc = strings.Replace(doc, "version: 1.4.0", "version: 1.4", 1)
	_, _, err := manifest.Parse([]byte(doc), limits)
	require.Equal(t, map[string]string{"id": errors.FieldCodeInvalid, "version": errors.FieldCodeInvalid}, fieldsOf(t, err))
}

func TestParse_AllowlistedPrivateServiceIsAccepted(t *testing.T) {
	doc := strings.Replace(valid, "https://weather.example.com/api", "http://sample-app:8100", 1)
	allowed := limits
	allowed.PrivateAllowlist = []string{"sample-app:8100"}
	m, _, err := manifest.Parse([]byte(doc), allowed)
	require.NoError(t, err)
	require.Equal(t, "http://sample-app:8100", m.BaseURL)
}

func TestParse_AcceptsRefIntoDefsAndUsesTheCompiledSchemaOnInput(t *testing.T) {
	doc := strings.Replace(valid, "properties: {city: {type: string, maxLength: 80}}",
		"properties: {city: {$ref: \"#/$defs/c\"}}\n      $defs: {c: {type: string, maxLength: 3}}", 1)
	m, _, err := manifest.Parse([]byte(doc), limits)
	require.NoError(t, err)
	compiled, err := manifest.CompileInputSchema(m.Tools[0].InputSchema)
	require.NoError(t, err)
	require.NoError(t, compiled.Validate(map[string]any{"city": "abc"}))
	require.Error(t, compiled.Validate(map[string]any{"city": "abcd"}))
	require.Error(t, compiled.Validate(map[string]any{"city": "abc", "extra": 1}))
}

func TestParse_RejectsAnInputSchemaThatDoesNotCompile(t *testing.T) {
	doc := strings.Replace(valid, "properties: {city: {type: string, maxLength: 80}}", "properties: {city: {type: 5}}", 1)
	_, _, err := manifest.Parse([]byte(doc), limits)
	require.Equal(t, errors.FieldCodeInvalid, fieldsOf(t, err)["tools/0/inputSchema"])
}

func TestParse_RejectsIDAndForeignSchemaKeywords(t *testing.T) {
	withID := strings.Replace(valid, "      required: [city]", "      $id: https://evil.example/s\n      required: [city]", 1)
	_, _, err := manifest.Parse([]byte(withID), limits)
	require.Equal(t, errors.FieldCodeRemoteRef, fieldsOf(t, err)["tools/0/inputSchema/$id"])

	withSchema := strings.Replace(valid, "      required: [city]", "      $schema: http://json-schema.org/draft-07/schema#\n      required: [city]", 1)
	_, _, err = manifest.Parse([]byte(withSchema), limits)
	require.Equal(t, errors.FieldCodeRemoteRef, fieldsOf(t, err)["tools/0/inputSchema/$schema"])

	ok := strings.Replace(valid, "      required: [city]", "      $schema: https://json-schema.org/draft/2020-12/schema\n      required: [city]", 1)
	_, _, err = manifest.Parse([]byte(ok), limits)
	require.NoError(t, err)
}
