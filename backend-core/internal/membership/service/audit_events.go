package service

// Audit vocabulary of this domain; the values are stored in audit_events and must not change.
const (
	auditTargetMember = "member"
	auditActionInvite = "member.invite"
	auditActionResend = "member.invite_resend"
	auditActionUpdate = "member.permissions_update"
	auditActionRemove = "member.remove"
	// auditActorOwner is the existing actor constant (organization uses the same); B3 replaces it with the actor read
	// from the request context (plan D6), which names the acting user.
	auditActorOwner          = "owner"
	auditMetaEmail           = "email"
	auditMetaPermissions     = "permissions"
	auditMetaPreviousPerms   = "previousPermissions"
	auditMetaSessionsRevoked = "sessionsRevoked"
	auditMetaEmailStatus     = "emailStatus"
)
