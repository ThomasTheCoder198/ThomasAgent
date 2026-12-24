package service

// Audit vocabulary of this domain; the values are stored in audit_events and must not change.
const (
	auditTargetAgent  = "agent"
	auditActionCreate = "agent.create"
	auditActionUpdate = "agent.update"
	auditActionDelete = "agent.delete"
)
