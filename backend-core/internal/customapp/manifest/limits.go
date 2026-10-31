package manifest

import "time"

// Limits are the per-call bounds Parse enforces. They come from CustomAppConfig; the schema and the constants
// below hold the numbers that are part of the contract itself.
type Limits struct {
	MaxBytes   int
	MaxTimeout time.Duration
	// RequireService is true for uploaded apps; ragx's own manifest has no service.
	RequireService bool
	// PrivateAllowlist is CORE_CUSTOM_APP_PRIVATE_ALLOWLIST: exact host:port destinations that may use http/private IPs.
	PrivateAllowlist []string
}

const (
	// maxSchemaDepth bounds nested subschemas of one inputSchema (root = 1); it keeps validation cost predictable.
	maxSchemaDepth = 8
	// defaultTimeoutMS applies when a tool omits timeoutMs (contracts/app-manifest.schema.json "default").
	defaultTimeoutMS = 10000

	schema2020URI = "https://json-schema.org/draft/2020-12/schema"
	// manifestSchemaURL is the schema's own $id: the compiler resolves "#/$defs/tool" against it.
	manifestSchemaURL = "https://thomasagent.local/contracts/app-manifest.schema.json"
	// inputSchemaURL is a reserved-TLD base for compiling one inputSchema alone; it is never fetched.
	inputSchemaURL = "https://input.thomas.invalid/schema.json"
)

// Field paths in details.fields[] are JSON-pointer-like: tokens joined by pathSeparator.
const (
	pathSeparator    = "/"
	fieldManifest    = "manifest"
	fieldService     = "service"
	fieldBaseURL     = "service/baseUrl"
	keyTools         = "tools"
	keyInputSchema   = "inputSchema"
	keyName          = "name"
	keyRoute         = "route"
	keyTimeout       = "timeoutMs"
	keyRef           = "$ref"
	keyDynamicRef    = "$dynamicRef"
	keyID            = "$id"
	keySchema        = "$schema"
	keyType          = "type"
	keyProperties    = "properties"
	keyPatternMap    = "patternProperties"
	keyAdditionalMap = "additionalProperties"
	schemaTypeObject = "object"
	localRefPrefix   = "#/$defs/"
	routeParentDots  = ".."
	routeEmptyPart   = "//"
	keyBaseURL       = "baseUrl"

	yamlTagString    = "!!str"
	yamlTagTimestamp = "!!timestamp"
	yamlTagBinary    = "!!binary"
)
