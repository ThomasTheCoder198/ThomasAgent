package service

// Audit vocabulary of member management (the target and the sign-in activation are in model); the values are stored in
// audit_events and must not change.
const (
	auditActionInvite = "member.invite"
	auditActionResend = "member.invite_resend"
	auditActionUpdate = "member.permissions_update"
	auditActionRemove = "member.remove"
	// auditActorOwner is only the fallback: audit.Record writes the signed-in user from the request context instead.
	auditActorOwner          = "owner"
	auditMetaEmail           = "email"
	auditMetaPermissions     = "permissions"
	auditMetaPreviousPerms   = "previousPermissions"
	auditMetaSessionsRevoked = "sessionsRevoked"
	auditMetaEmailStatus     = "emailStatus"
)
