package model

// Audit vocabulary shared by member management (membership/service) and the sign-in that activates an invitation
// (auth/service); the values are stored in audit_events and must not change.
const (
	AuditTargetMember   = "member"
	AuditActionActivate = "member.activate"
)
