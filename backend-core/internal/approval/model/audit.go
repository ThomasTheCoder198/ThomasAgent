package model

// The audit vocabulary of a tool call (R20), shared by the chat run that writes a call's row and by the conversation
// store that writes the row of a call whose approval closed without it ever running (Stop, supersede, expiry). Both
// sides must agree on every word, so they are named once, here, where both already import.
const (
	AuditActionToolCall   = "tool.call"
	AuditTargetTool       = "tool"
	AuditActorAgentPrefix = "agent:"

	AuditSourceApp      = "app"
	AuditSourceMCP      = "mcp"
	AuditSourceComposio = "composio"

	// The statuses of a closed approval double as the audit status of the call it held: "cancelled", "expired" and
	// "superseded" are the Status values themselves. The rest are the run's own outcomes.
	AuditStatusSuccess  = "success"
	AuditStatusError    = "error"
	AuditStatusDenied   = "denied"
	AuditStatusRejected = "rejected"

	// Keys of the audit metadata of a tool call.
	AuditMetaSource     = "source"
	AuditMetaAppID      = "appId"
	AuditMetaAppVersion = "appVersion"
	AuditMetaServerID   = "serverId"
	AuditMetaServerSlug = "serverSlug"
	AuditMetaToolkits   = "toolkits"
	AuditMetaChannel    = "channel"
	// AuditMetaVisitorHash is the short hash of the widget visitor of a tool call (R13); never the visitor id.
	AuditMetaVisitorHash = "vidHash"
	AuditMetaTool        = "tool"
	AuditMetaInputSHA256 = "inputSha256"
	AuditMetaStatus      = "status"
	AuditMetaErrorCode   = "errorCode"
	AuditMetaApprovalID  = "approvalId"
	AuditMetaRunID       = "runId"
	AuditMetaToolCallID  = "toolCallId"
)
