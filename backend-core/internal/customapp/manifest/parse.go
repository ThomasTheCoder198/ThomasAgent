package manifest

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"gopkg.in/yaml.v3"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

// stage checks one aspect of a manifest that already passed every earlier stage, so it may assume their shapes.
type stage func(root map[string]any, tools []map[string]any, limits Limits) []fieldPair

// afterSchemaStages run in this order and Parse stops at the first one that reports a field (R14).
var afterSchemaStages = []stage{checkClosedSchemas, compileInputSchemas, checkTools, checkService}

// Parse validates a manifest and returns it with defaults applied and the hex sha256 of its canonical JSON.
// The hash covers the decoded document before defaults, so YAML comments, key order and quoting never change it.
func Parse(raw []byte, limits Limits) (appmodel.Manifest, string, error) {
	if len(raw) > limits.MaxBytes {
		return reject([]fieldPair{{fieldManifest, errors.FieldCodeTooLarge}})
	}
	value, err := decodeYAML(raw)
	if err != nil {
		return reject([]fieldPair{{fieldManifest, errors.FieldCodeInvalid}})
	}
	canonical, err := json.Marshal(value) // fails for .inf/.nan scalars; map keys come out sorted
	if err != nil {
		return reject([]fieldPair{{fieldManifest, errors.FieldCodeInvalid}})
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(canonical))
	if err != nil {
		return reject([]fieldPair{{fieldManifest, errors.FieldCodeInvalid}})
	}
	fields, err := validateAgainstSchema(doc)
	if err != nil {
		return appmodel.Manifest{}, "", errors.ErrInternalError.WithCause(err)
	}
	if len(fields) > 0 {
		return reject(fields)
	}

	root, _ := doc.(map[string]any) // the schema guarantees an object whose tools are objects
	tools := toolObjects(root)
	for _, run := range afterSchemaStages {
		if fields := run(root, tools, limits); len(fields) > 0 {
			return reject(fields)
		}
	}

	manifest, err := build(canonical)
	if err != nil {
		return appmodel.Manifest{}, "", errors.ErrInternalError.WithCause(err)
	}
	sum := sha256.Sum256(canonical)
	return manifest, hex.EncodeToString(sum[:]), nil
}

func reject(fields []fieldPair) (appmodel.Manifest, string, error) {
	slices.SortFunc(fields, func(a, b fieldPair) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	return appmodel.Manifest{}, "", errors.FieldErrors(slices.Compact(fields)...)
}

func toolObjects(root map[string]any) []map[string]any {
	list, _ := root[keyTools].([]any)
	tools := make([]map[string]any, 0, len(list))
	for _, item := range list {
		tool, _ := item.(map[string]any)
		tools = append(tools, tool)
	}
	return tools
}

func toolPath(index int, parts ...string) string {
	return join(append([]string{keyTools, strconv.Itoa(index)}, parts...)...)
}

// validateAgainstSchema maps each leaf of the validation error tree to one field. A "required" leaf names the
// missing property instead of its parent object.
func validateAgainstSchema(doc any) ([]fieldPair, error) {
	schema, err := manifestSchema()
	if err != nil {
		return nil, err
	}
	err = schema.Validate(doc)
	if err == nil {
		return nil, nil
	}
	var invalid *jsonschema.ValidationError
	if !stderrors.As(err, &invalid) {
		return nil, err
	}
	var fields []fieldPair
	collectLeaves(invalid, &fields)
	return fields, nil
}

func collectLeaves(failure *jsonschema.ValidationError, fields *[]fieldPair) {
	if len(failure.Causes) > 0 {
		for _, cause := range failure.Causes {
			collectLeaves(cause, fields)
		}
		return
	}
	location := failure.InstanceLocation
	switch reason := failure.ErrorKind.(type) {
	case *kind.Required:
		for _, missing := range reason.Missing {
			*fields = append(*fields, fieldPair{locate(append(slices.Clone(location), missing)), errors.FieldCodeRequired})
		}
	case *kind.AdditionalProperties:
		for _, extra := range reason.Properties {
			*fields = append(*fields, fieldPair{locate(append(slices.Clone(location), extra)), errors.FieldCodeInvalid})
		}
	default:
		*fields = append(*fields, fieldPair{locate(location), errors.FieldCodeInvalid})
	}
}

// locate renders an instance location; the document root is the "manifest" field.
func locate(tokens []string) string {
	if len(tokens) == 0 {
		return fieldManifest
	}
	return join(tokens...)
}

func checkClosedSchemas(_ map[string]any, tools []map[string]any, _ Limits) []fieldPair {
	var fields []fieldPair
	for i, tool := range tools {
		schema, _ := tool[keyInputSchema].(map[string]any)
		fields = append(fields, checkInputSchema(toolPath(i, keyInputSchema), schema)...)
	}
	return fields
}

// compileInputSchemas rejects keyword values the closed-schema walk does not look at (a bad "type", a ref cycle,
// an unresolvable "#/$defs/x"): the call path compiles the same schema, so it must compile here.
func compileInputSchemas(_ map[string]any, tools []map[string]any, _ Limits) []fieldPair {
	var fields []fieldPair
	for i, tool := range tools {
		schema, _ := tool[keyInputSchema].(map[string]any)
		if _, err := CompileInputSchema(schema); err != nil {
			fields = append(fields, fieldPair{toolPath(i, keyInputSchema), errors.FieldCodeInvalid})
		}
	}
	return fields
}

func checkTools(_ map[string]any, tools []map[string]any, limits Limits) []fieldPair {
	var fields []fieldPair
	seen := make(map[string]bool, len(tools))
	for i, tool := range tools {
		name, _ := tool[keyName].(string)
		if seen[name] {
			fields = append(fields, fieldPair{toolPath(i, keyName), errors.FieldCodeDuplicate})
		}
		seen[name] = true

		millis := int64(defaultTimeoutMS)
		if number, ok := tool[keyTimeout].(json.Number); ok {
			// Stage 3 guarantees an integer within the contract's timeout range.
			millis, _ = number.Int64()
		}
		if limits.MaxTimeout > 0 && time.Duration(millis)*time.Millisecond > limits.MaxTimeout {
			fields = append(fields, fieldPair{toolPath(i, keyTimeout), errors.FieldCodeInvalid})
		}
		// The schema pattern allows "." and "/", so traversal and empty segments are refused here.
		if route, _ := tool[keyRoute].(string); strings.Contains(route, routeParentDots) || strings.Contains(route, routeEmptyPart) {
			fields = append(fields, fieldPair{toolPath(i, keyRoute), errors.FieldCodeInvalid})
		}
	}
	return fields
}

func checkService(root map[string]any, _ []map[string]any, limits Limits) []fieldPair {
	service, present := root[fieldService].(map[string]any)
	if !present {
		if limits.RequireService {
			return []fieldPair{{fieldService, errors.FieldCodeRequired}}
		}
		return nil
	}
	baseURL, _ := service[keyBaseURL].(string)
	if err := outbound.ValidateStaticURL(baseURL, limits.PrivateAllowlist); err != nil {
		return []fieldPair{{fieldBaseURL, errors.FieldCodeURLNotAllowed}}
	}
	return nil
}

// wireManifest is the validated document with pointers where a default depends on absence.
type wireManifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Description   string `json:"description"`
	Service       *struct {
		BaseURL string `json:"baseUrl"`
	} `json:"service"`
	Tools []wireTool `json:"tools"`
}

type wireTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Route       string         `json:"route"`
	InputSchema map[string]any `json:"inputSchema"`
	TimeoutMS   *int           `json:"timeoutMs"`
	FailureMode string         `json:"failureMode"`
	ReadOnly    bool           `json:"readOnly"`
	Idempotent  *bool          `json:"idempotent"`
	Public      bool           `json:"public"`
}

func build(canonical []byte) (appmodel.Manifest, error) {
	var wire wireManifest
	if err := json.Unmarshal(canonical, &wire); err != nil {
		return appmodel.Manifest{}, fmt.Errorf("decode validated manifest: %w", err)
	}
	manifest := appmodel.Manifest{
		SchemaVersion: wire.SchemaVersion,
		ID:            wire.ID,
		Name:          wire.Name,
		Version:       wire.Version,
		Description:   wire.Description,
		Tools:         make([]appmodel.ToolDef, 0, len(wire.Tools)),
	}
	if wire.Service != nil {
		manifest.BaseURL = wire.Service.BaseURL
	}
	for _, tool := range wire.Tools {
		def := appmodel.ToolDef{
			Name:        tool.Name,
			Description: tool.Description,
			Route:       tool.Route,
			InputSchema: tool.InputSchema,
			TimeoutMS:   defaultTimeoutMS,
			FailureMode: appmodel.FailureModeSkip,
			ReadOnly:    tool.ReadOnly,
			Idempotent:  tool.ReadOnly,
			Public:      tool.Public,
		}
		if tool.TimeoutMS != nil {
			def.TimeoutMS = *tool.TimeoutMS
		}
		if tool.FailureMode != "" {
			def.FailureMode = appmodel.FailureMode(tool.FailureMode)
		}
		if tool.Idempotent != nil {
			def.Idempotent = *tool.Idempotent
		}
		manifest.Tools = append(manifest.Tools, def)
	}
	return manifest, nil
}

// decodeYAML turns exactly one YAML document into JSON-compatible values. It walks the node tree itself because
// yaml.v3 only reports duplicate keys when decoding into a map, and because anchors/aliases (which can expand
// a small file into a huge one) and non-string keys have no place in a manifest.
func decodeYAML(raw []byte) (any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var node yaml.Node
	if err := decoder.Decode(&node); err != nil {
		return nil, err
	}
	var next yaml.Node
	if err := decoder.Decode(&next); !stderrors.Is(err, io.EOF) {
		return nil, errors.ErrValidationFailed.WithMessage("manifest holds more than one YAML document")
	}
	return nodeValue(&node)
}

func nodeValue(node *yaml.Node) (any, error) {
	switch node.Kind {
	case yaml.DocumentNode:
		if len(node.Content) != 1 {
			return nil, fmt.Errorf("document has %d root nodes", len(node.Content))
		}
		return nodeValue(node.Content[0])
	case yaml.MappingNode:
		return mappingValue(node)
	case yaml.SequenceNode:
		items := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			item, err := nodeValue(child)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	case yaml.ScalarNode:
		return scalarValue(node)
	case yaml.AliasNode:
		return nil, fmt.Errorf("line %d: aliases are not allowed", node.Line)
	default:
		return nil, fmt.Errorf("line %d: unsupported YAML node", node.Line)
	}
}

func mappingValue(node *yaml.Node) (any, error) {
	const pair = 2
	out := make(map[string]any, len(node.Content)/pair)
	for i := 0; i+1 < len(node.Content); i += pair {
		key, value := node.Content[i], node.Content[i+1]
		if key.Kind != yaml.ScalarNode || key.ShortTag() != yamlTagString {
			return nil, fmt.Errorf("line %d: mapping keys must be strings", key.Line)
		}
		if _, exists := out[key.Value]; exists {
			return nil, fmt.Errorf("line %d: mapping key %q already defined", key.Line, key.Value)
		}
		decoded, err := nodeValue(value)
		if err != nil {
			return nil, err
		}
		out[key.Value] = decoded
	}
	return out, nil
}

func scalarValue(node *yaml.Node) (any, error) {
	switch node.ShortTag() {
	case yamlTagTimestamp, yamlTagBinary:
		return node.Value, nil // text stays text: "2024-01-01" must not turn into a time.Time
	}
	var value any
	if err := node.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}
