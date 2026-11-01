package service

// Audit vocabulary of the MCP server registry (spec §12, R19).
const (
	auditActorUserPrefix = "user:"
	auditActorSystem     = "system"

	auditTargetServer = "mcp_server"
	auditTargetTool   = "tool"

	auditActionServerCreated = "mcp.server.created"
	auditActionServerUpdated = "mcp.server.updated"
	auditActionServerDeleted = "mcp.server.deleted"
	auditActionSecretSet     = "mcp.server.secret.set"

	// One row per tool a sync finds new, changed or gone (R6).
	auditActionToolDiscovered = "tool.discovered"
	auditActionToolChanged    = "tool.changed"
	auditActionToolMissing    = "tool.missing"

	metaServerID      = "serverId"
	metaSlug          = "slug"
	metaAuthKind      = "authKind"
	metaTransport     = "transport"
	metaFields        = "fields"
	metaStatusReset   = "statusReset"
	metaSecretCleared = "secretCleared"
	metaTool          = "tool"
	metaFingerprint   = "fingerprint"

	// sourceKindMCP is the tool_sources.kind of an MCP server.
	sourceKindMCP = "mcp"
)
