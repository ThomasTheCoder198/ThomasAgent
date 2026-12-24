package service

// Audit vocabulary of member management (the target and the sign-in activation are in model); the values are stored in
// audit_events and must not change.
const (
	auditActionInvite            = "member.invite"
	auditActionResend            = "member.invite_resend"
	auditActionUpdate            = "member.permissions_update"
	auditActionRemove            = "member.remove"
	auditMetaEmail               = "email"
	auditMetaPermissions         = "permissions"
	auditMetaPreviousPermissions = "previousPermissions"
	auditMetaSessionsRevoked     = "sessionsRevoked"
	auditMetaEmailStatus         = "emailStatus"
)
