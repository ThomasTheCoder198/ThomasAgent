package service

const (
	auditActorOwner   = "owner"
	auditTargetWidget = "widget"

	auditActionCreated    = "widget.created"
	auditActionUpdated    = "widget.updated"
	auditActionKeyRotated = "widget.key_rotated"
	auditActionDeleted    = "widget.deleted"
	// auditActionBudgetExceeded is the first block of a day for a platform, org or widget cap (R14); the actor is the system.
	auditActionBudgetExceeded = "widget.budget_exceeded"
	auditActorSystem          = "system"
	auditFieldScope           = "scope"
	auditFieldDay             = "day"

	// Metadata keys. The rows name fields, never values: no greeting, origin or key reaches the audit log.
	auditFieldAgentID              = "agentId"
	auditFieldChanged              = "changed"
	auditFieldRemovedConversations = "removedConversations"
)
