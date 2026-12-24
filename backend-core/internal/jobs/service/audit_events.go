package service

// Audit vocabulary of this domain; the values are stored in audit_events and must not change.
const (
	auditTargetDeadLetter = "dead_letter"
	auditActionReplayed   = "jobs.dead_letter_replayed"
	auditActionDiscarded  = "jobs.dead_letter_discarded"
	auditMetaSource       = "source"
	auditMetaEntryIDs     = "entryIds"
	auditMetaCount        = "count"
)

// Redis stream entry ids are "<unix millis>-<sequence>".
const (
	entryIDSeparator = "-"
	decimalBase      = 10
	bitSize64        = 64
)
