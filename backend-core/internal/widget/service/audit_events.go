package service

const (
	auditActorOwner   = "owner"
	auditTargetWidget = "widget"

	auditActionCreated    = "widget.created"
	auditActionUpdated    = "widget.updated"
	auditActionKeyRotated = "widget.key_rotated"
	auditActionDeleted    = "widget.deleted"

	// Metadata keys. The rows name fields, never values: no greeting, origin or key reaches the audit log.
	auditFieldAgentID              = "agentId"
	auditFieldChanged              = "changed"
	auditFieldRemovedConversations = "removedConversations"
)
