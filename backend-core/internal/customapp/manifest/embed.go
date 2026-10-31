package manifest

import (
	"bytes"
	_ "embed" // the schema is the contract; core embeds the copy `task gen` writes next to this file
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed app-manifest.schema.json
var schemaJSON []byte

// SchemaJSON is the embedded manifest schema, for the drift test against contracts/.
func SchemaJSON() []byte { return schemaJSON }

var loaderCalls atomic.Int64

// denyLoader refuses every URL: a remote $ref would be SSRF at upload time. It counts calls so a test can prove
// the static $ref check stops a remote reference before the compiler asks to load it.
type denyLoader struct{}

func (denyLoader) Load(url string) (any, error) {
	loaderCalls.Add(1)
	return nil, fmt.Errorf("loading %q is not allowed", url)
}

// LoaderCallsForTest reports how many times the compiler asked the deny loader for a document.
func LoaderCallsForTest() int { return int(loaderCalls.Load()) }

func newCompiler() *jsonschema.Compiler {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(denyLoader{})
	return compiler
}

var manifestSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
	if err != nil {
		return nil, fmt.Errorf("decode embedded manifest schema: %w", err)
	}
	compiler := newCompiler()
	if err := compiler.AddResource(manifestSchemaURL, doc); err != nil {
		return nil, fmt.Errorf("add embedded manifest schema: %w", err)
	}
	return compiler.Compile(manifestSchemaURL)
})

// CompileInputSchema compiles one tool inputSchema with the deny loader. Parse calls it to reject an invalid schema
// at upload; the call path validates model input with the same function.
func CompileInputSchema(schema map[string]any) (*jsonschema.Schema, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	compiler := newCompiler()
	if err := compiler.AddResource(inputSchemaURL, doc); err != nil {
		return nil, err
	}
	return compiler.Compile(inputSchemaURL)
}
