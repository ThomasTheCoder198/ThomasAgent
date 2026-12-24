package service

// Audit vocabulary of this domain; the values are stored in audit_events and must not change.
const (
	auditTargetOrganization = "organization"
	auditActionCreate       = "organization.create"
	auditActionUpdate       = "organization.update"
	auditActionProvision    = "organization.provision"
	auditActionDelete       = "organization.delete"
	auditActionRestore      = "organization.restore"
)
