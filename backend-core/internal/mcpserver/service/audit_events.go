package service

const (
	auditActorOwner = "owner"
	auditTargetKey  = "mcp_key"

	auditActionCreated = "mcp_key.created"
	auditActionUpdated = "mcp_key.updated"
	auditActionRevoked = "mcp_key.revoked"

	// Metadata keys. The rows name fields, never values: no secret, hash, name or limit reaches the audit log.
	auditFieldAgentID = "agentId"
	auditFieldChanged = "changed"
)
