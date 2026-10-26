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

// fieldSource is the request field (the API's JSON name) reported in VALIDATION_FAILED for an unknown source.
const fieldSource = "source"

// Redis stream entry ids are "<unix millis>-<sequence>".
const (
	entryIDSeparator = "-"
	decimalBase      = 10
	bitSize64        = 64
)
