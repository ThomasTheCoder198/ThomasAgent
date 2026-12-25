package service

// Audit vocabulary of the MCP server registry (spec §12, R19).
const (
	auditTargetServer = "mcp_server"
	auditTargetTool   = "tool"

	auditActionServerCreated = "mcp.server.created"
	auditActionServerUpdated = "mcp.server.updated"
	auditActionServerDeleted = "mcp.server.deleted"
	auditActionSecretSet     = "mcp.server.secret.set"

	// OAuth client lifecycle (M3b.4): registered by core through DCR, or entered by the operator. Never a secret value.
	auditActionOAuthRegistered = "mcp.server.oauth.registered"
	auditActionOAuthClientSet  = "mcp.server.oauth.client.set"
	// The operator finished the authorization; the row never names a token.
	auditActionOAuthConnected = "mcp.server.oauth.connected"

	// The rows of a sync (one per tool found new, changed or gone, R6) are toolsync's actions.

	metaServerID      = "serverId"
	metaSlug          = "slug"
	metaAuthKind      = "authKind"
	metaTransport     = "transport"
	metaFields        = "fields"
	metaStatusReset   = "statusReset"
	metaSecretCleared = "secretCleared"
	metaSecretSet     = "secretSet"
	metaTool          = "tool"
	metaFingerprint   = "fingerprint"

	// The bearer scheme of the Authorization header an OAuth server receives.
)

// Error messages the API returns from more than one place.
const (
	messageNoFieldsToUpdate  = "at least one field is required"
	messageRedirectURLUnset  = "CORE_MCP_OAUTH_REDIRECT_URL is not configured"
	messageDiscoveryRequired = "test the server first so its OAuth metadata is discovered"
)
