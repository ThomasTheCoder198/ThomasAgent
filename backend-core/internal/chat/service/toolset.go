package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/firebase/genkit/go/ai"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	appmanifest "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/manifest"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// ToolKind says which caller runs an offered tool: ragx for the KB tools, the App client for Custom App tools, the MCP
// client for the tools of an MCP server and for the Composio meta tools (the same run caller, a different endpoint).
type ToolKind string

const (
	ToolKindKB ToolKind = "kb"
	// ToolKindAttachment is attachment_search: a ragx tool of the conversation, not of the Agent KB, so it stays when the KB is gone.
	ToolKindAttachment ToolKind = "attachment"
	ToolKindApp        ToolKind = "app"
	ToolKindMCP        ToolKind = "mcp"
	ToolKindComposio   ToolKind = "composio"
)

// isExternal says the tool is served by the external run caller: an MCP server's tool or a Composio meta tool.
func (t OfferedTool) isExternal() bool { return t.Kind == ToolKindMCP || t.Kind == ToolKindComposio }

// KBToolDef is one KB tool as the toolset sees it. The shape matches an App manifest tool, so KBDefsFromManifest builds
// these from ragx's /v1/manifest without touching the builder. TimeoutMS 0 means the KB keeps deps.ToolTimeout.
type KBToolDef struct {
	Name        ragx.ToolName
	Description string
	Schema      map[string]any
	Status      model.StatusKey
	Public      bool
	TimeoutMS   int
	FailureMode appmodel.FailureMode
}

// OfferedTool is one tool the model may call in this run, after the policy and channel filters.
type OfferedTool struct {
	ModelName string
	Kind      ToolKind
	Policy    appmodel.Policy
	KB        *KBToolDef
	App       *appmodel.OfferedAppTool
	External  *appmodel.OfferedExternalTool
	// Schema is the compiled input schema of an App or MCP tool (nil for KB tools, whose input ragx validates).
	Schema *jsonschema.Schema
}

// ToolsetStats says how many tools the run offers and how many the builder left out (invalid schema or over the cap).
type ToolsetStats struct{ Offered, Dropped int }

// Toolset is the per-run tool block: KB tools first in manifest order, then App tools sorted by (slug, tool), then MCP
// tools sorted by (server slug, tool), then Composio tools by name. The order is part of the prompt-cache prefix, so it never depends on map iteration.
type Toolset struct {
	Tools  []OfferedTool
	refs   []ai.ToolRef
	byName map[string]int
}

// Refs is every tool the model is offered.
func (t Toolset) Refs() []ai.ToolRef { return t.refs }

// RefsWithoutKB is the App tools alone, for a run whose KB is gone (R8); nil when there are none.
func (t Toolset) RefsWithoutKB() []ai.ToolRef {
	var refs []ai.ToolRef
	for i, tool := range t.Tools {
		if tool.Kind != ToolKindKB {
			refs = append(refs, t.refs[i])
		}
	}
	return refs
}

// RefsWithout is the tool block minus the tools skip names; nil when nothing is left.
func (t Toolset) RefsWithout(skip func(OfferedTool) bool) []ai.ToolRef {
	var refs []ai.ToolRef
	for i, tool := range t.Tools {
		if !skip(tool) {
			refs = append(refs, t.refs[i])
		}
	}
	return refs
}

// Lookup finds an offered tool by the name the model used.
func (t Toolset) Lookup(modelName string) (OfferedTool, bool) {
	i, ok := t.byName[modelName]
	if !ok {
		return OfferedTool{}, false
	}
	return t.Tools[i], true
}

// StatusFor is the status key of a tool request and, for an App or MCP tool, the App's or server's display name. A name
// the toolset does not know reads as a KB read, as before.
func (t Toolset) StatusFor(modelName string) (model.StatusKey, string) {
	tool, ok := t.Lookup(modelName)
	switch {
	case !ok:
		return model.StatusReadingKB, ""
	case tool.Kind == ToolKindApp:
		return model.StatusCallingApp, tool.App.AppName
	case tool.isExternal():
		return model.StatusCallingApp, tool.External.ServerName
	default:
		return tool.KB.Status, ""
	}
}

type kbToolSpec struct {
	name        ragx.ToolName
	description string
	schemaName  string
	status      model.StatusKey
}

// kbToolSpecs is the embedded KB toolset (M2 B2-1), the fallback while ragx's manifest is unavailable: names, statuses and
// the order come from here always; schemas come from the ragx spec embedded in the generated client.
var kbToolSpecs = []kbToolSpec{
	{ragx.ToolKBSearch, "Search the agent's knowledge base. Returns numbered sources whose blocks are labelled [n.k]. " +
		"Cite a source as [n] or a block as [n.k] right after the claim it supports.", "KbSearchInput", model.StatusSearchingKB},
	{ragx.ToolKBReadSection, "Read one whole section by its nodeId (from kb_search or kb_outline) when a passage needs " +
		"more context.", "KbReadSectionInput", model.StatusReadingKB},
	{ragx.ToolKBOutline, "List the section outline of one document by its fileId.", "KbOutlineInput", model.StatusReadingKB},
	{ragx.ToolKBListDocuments, "List the documents in the knowledge base, optionally filtered by name or type.",
		"KbListDocumentsInput", model.StatusReadingKB},
}

// KBToolSource supplies the KB tool definitions one run starts from. The consumer declares it (rule 2).
type KBToolSource interface {
	KBToolDefs(ctx context.Context) []KBToolDef
}

// staticKBSource always offers the embedded definitions (tests, and a core without a ragx manifest).
type staticKBSource []KBToolDef

func (s staticKBSource) KBToolDefs(context.Context) []KBToolDef { return s }

// ManifestReader is what the manifest-backed source reads; ragx KBManifest satisfies it.
type ManifestReader interface {
	Tools(ctx context.Context) (tools []appmodel.ToolDef, fromManifest bool)
}

type manifestKBSource struct {
	embedded []KBToolDef
	manifest ManifestReader
}

// NewManifestKBSource takes the KB tool definitions from ragx's manifest and falls back to the embedded ones while no
// valid manifest has been read.
func NewManifestKBSource(embedded []KBToolDef, manifest ManifestReader) KBToolSource {
	return manifestKBSource{embedded: embedded, manifest: manifest}
}

func (s manifestKBSource) KBToolDefs(ctx context.Context) []KBToolDef {
	tools, ok := s.manifest.Tools(ctx)
	if !ok {
		return s.embedded
	}
	return KBDefsFromManifest(s.embedded, tools)
}

// KBDefsFromManifest keeps the embedded order and status keys (core's, not the manifest's) and takes the description,
// schema, timeout, failure mode and public flag from the manifest tool of the same name. An embedded tool the manifest
// does not declare keeps its embedded definition.
func KBDefsFromManifest(embedded []KBToolDef, tools []appmodel.ToolDef) []KBToolDef {
	byName := make(map[string]appmodel.ToolDef, len(tools))
	for _, tool := range tools {
		byName[tool.Name] = tool
	}
	defs := make([]KBToolDef, 0, len(embedded))
	for _, def := range embedded {
		if tool, ok := byName[string(def.Name)]; ok {
			def.Description, def.Schema, def.TimeoutMS = tool.Description, tool.InputSchema, tool.TimeoutMS
			def.FailureMode, def.Public = tool.FailureMode, tool.Public
		}
		defs = append(defs, def)
	}
	return defs
}

// KBToolDefs builds the embedded KB tool definitions in their declared order.
func KBToolDefs() ([]KBToolDef, error) {
	defs := make([]KBToolDef, 0, len(kbToolSpecs))
	for _, tool := range kbToolSpecs {
		schema, err := ragxSchema(tool.schemaName)
		if err != nil {
			return nil, err
		}
		defs = append(defs, KBToolDef{Name: tool.name, Description: tool.description, Schema: schema, Status: tool.status,
			Public: true, FailureMode: appmodel.FailureModeSkip})
	}
	return defs, nil
}

// ragxSchema is one named input schema of the ragx spec embedded in the generated client, as the map a tool definition wants.
func ragxSchema(name string) (map[string]any, error) {
	spec, err := ragx.GetSpec()
	if err != nil {
		return nil, err
	}
	ref, ok := spec.Components.Schemas[name]
	if !ok || ref == nil || ref.Value == nil {
		return nil, fmt.Errorf("%w: %s", errors.ErrToolSchemaMissing, name)
	}
	raw, err := json.Marshal(ref.Value)
	if err != nil {
		return nil, err
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	return schema, nil
}

// BuildToolset filters, sorts, caps and wraps the tools one run offers (R7, R8, R17). Filters: policy off is never
// offered; on the widget channel only a tool that is public in its manifest, public by the operator's switch and
// policy auto is. An App tool whose schema does not compile is left out and counted as dropped, never fatal: one bad
// manifest must not take the Agent's KB tools away. The cap truncates after sorting so the same tools survive on every run.
func BuildToolset(kb []KBToolDef, apps []appmodel.OfferedAppTool, external []appmodel.OfferedExternalTool, channel model.Channel, maxTools int) (Toolset, ToolsetStats, error) {
	appTools, dropped := offeredAppTools(apps, channel)
	externalTools, externalDropped := offeredExternalTools(external, channel)
	tools := append(append(offeredKBTools(kb, channel), appTools...), externalTools...)
	stats := ToolsetStats{Dropped: dropped + externalDropped}
	if maxTools > 0 && len(tools) > maxTools {
		stats.Dropped += len(tools) - maxTools
		tools = tools[:maxTools]
	}
	stats.Offered = len(tools)
	set, err := newToolset(tools)
	if err != nil {
		return Toolset{}, ToolsetStats{}, err
	}
	return set, stats, nil
}

// offeredKBTools keeps the KB tools in their given order; to a public caller (widget, MCP) only the public ones.
func offeredKBTools(kb []KBToolDef, channel model.Channel) []OfferedTool {
	tools := make([]OfferedTool, 0, len(kb))
	for i := range kb {
		def := kb[i]
		if isPublicChannel(channel) && !def.Public {
			continue
		}
		tools = append(tools, OfferedTool{ModelName: string(def.Name), Kind: ToolKindKB, Policy: appmodel.PolicyAuto, KB: &def})
	}
	return tools
}

// offeredAppTools filters, sorts and compiles the App tools; dropped counts the ones whose schema does not compile.
func offeredAppTools(apps []appmodel.OfferedAppTool, channel model.Channel) (tools []OfferedTool, dropped int) {
	for _, app := range sortedApps(apps) {
		if !offeredOn(app, channel) {
			continue
		}
		schema, err := appmanifest.CompileInputSchema(app.Tool.InputSchema)
		if err != nil {
			dropped++
			continue
		}
		tools = append(tools, OfferedTool{ModelName: appmodel.ModelToolName(app.AppSlug, app.Tool.Name), Kind: ToolKindApp,
			Policy: app.Policy, App: &app, Schema: schema})
	}
	return tools, dropped
}

// offeredExternalTools filters, sorts and compiles the MCP and Composio tools: MCP by (server slug, tool), then Composio
// by name (R18). A public caller (widget, MCP) gets none (R14). A tool whose stored schema does not parse or compile is dropped and counted,
// like a bad App manifest: one broken server tool must not end the run.
func offeredExternalTools(external []appmodel.OfferedExternalTool, channel model.Channel) (tools []OfferedTool, dropped int) {
	if isPublicChannel(channel) {
		return nil, 0
	}
	sorted := slices.Clone(external)
	slices.SortStableFunc(sorted, func(a, b appmodel.OfferedExternalTool) int {
		if c := externalKindRank(a.Kind) - externalKindRank(b.Kind); c != 0 {
			return c
		}
		if c := strings.Compare(a.ServerSlug, b.ServerSlug); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	for i := range sorted {
		tool := sorted[i]
		if tool.Policy == appmodel.PolicyOff {
			continue
		}
		schema, ok := compileExternalSchema(tool.InputSchema)
		if !ok {
			dropped++
			continue
		}
		kind := ToolKindMCP
		if tool.Kind == appmodel.SourceKindComposio {
			kind = ToolKindComposio
		}
		tools = append(tools, OfferedTool{ModelName: tool.ModelName, Kind: kind, Policy: tool.Policy, External: &tool, Schema: schema})
	}
	return tools, dropped
}

// externalKindRank puts MCP tools before Composio tools, whatever their slugs.
func externalKindRank(kind appmodel.SourceKind) int {
	if kind == appmodel.SourceKindComposio {
		return 1
	}
	return 0
}

// decodeExternalSchema reads a stored MCP input schema as the object the provider tool definition wants.
func decodeExternalSchema(raw json.RawMessage) (map[string]any, error) {
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	return schema, nil
}

func compileExternalSchema(raw json.RawMessage) (*jsonschema.Schema, bool) {
	decoded, err := decodeExternalSchema(raw)
	if err != nil {
		return nil, false
	}
	schema, err := appmanifest.CompileInputSchema(decoded)
	return schema, err == nil
}

func newToolset(tools []OfferedTool) (Toolset, error) {
	set := Toolset{Tools: tools, refs: make([]ai.ToolRef, 0, len(tools)), byName: make(map[string]int, len(tools))}
	for i, tool := range tools {
		if _, dup := set.byName[tool.ModelName]; dup {
			return Toolset{}, fmt.Errorf("%w: %s", errors.ErrToolNameDuplicate, tool.ModelName)
		}
		set.byName[tool.ModelName] = i
		set.refs = append(set.refs, newToolRef(tool))
	}
	return set, nil
}

// offeredOn is the policy and channel filter of one App tool (R7).
func offeredOn(app appmodel.OfferedAppTool, channel model.Channel) bool {
	if app.Policy == appmodel.PolicyOff {
		return false
	}
	if isPublicChannel(channel) { // an `ask` tool is never offered: nobody on a public channel can approve it
		return app.Tool.Public && app.OperatorPublic && app.Policy == appmodel.PolicyAuto
	}
	return true
}

func sortedApps(apps []appmodel.OfferedAppTool) []appmodel.OfferedAppTool {
	sorted := slices.Clone(apps)
	slices.SortStableFunc(sorted, func(a, b appmodel.OfferedAppTool) int {
		if c := strings.Compare(a.AppSlug, b.AppSlug); c != 0 {
			return c
		}
		return strings.Compare(a.Tool.Name, b.Tool.Name)
	})
	return sorted
}

// newToolRef is the Genkit tool the model sees. Core runs every tool itself (WithReturnToolRequests), so the function
// body never executes; it fails loudly if a Genkit upgrade ever starts calling it.
func newToolRef(tool OfferedTool) ai.ToolRef {
	description, schema := "", map[string]any(nil)
	switch tool.Kind {
	case ToolKindKB, ToolKindAttachment:
		description, schema = tool.KB.Description, tool.KB.Schema
	case ToolKindMCP, ToolKindComposio:
		description = tool.External.Description
		schema, _ = decodeExternalSchema(tool.External.InputSchema) // compiled once already when the tool was offered
	default:
		description, schema = tool.App.Tool.Description, tool.App.Tool.InputSchema
	}
	return ai.NewTool[any, any](tool.ModelName, description,
		func(*ai.ToolContext, any) (any, error) { return nil, errors.ErrToolRunsInCore },
		ai.WithInputSchema(schema))
}
