package service

// Audit vocabulary of the MCP server registry (spec §12, R19).
const (
	auditActorUserPrefix = "user:"
	auditActorSystem     = "system"

	auditTargetServer = "mcp_server"

	auditActionServerCreated = "mcp.server.created"
	auditActionServerUpdated = "mcp.server.updated"
	auditActionServerDeleted = "mcp.server.deleted"
	auditActionSecretSet     = "mcp.server.secret.set"

	metaServerID      = "serverId"
	metaSlug          = "slug"
	metaAuthKind      = "authKind"
	metaTransport     = "transport"
	metaFields        = "fields"
	metaStatusReset   = "statusReset"
	metaSecretCleared = "secretCleared"

	// sourceKindMCP is the tool_sources.kind of an MCP server.
	sourceKindMCP = "mcp"
)
