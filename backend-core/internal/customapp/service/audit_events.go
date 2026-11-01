package service

// Audit vocabulary of the App registry (spec §12, R15, R16, R20).
const (
	auditActorUserPrefix = "user:"
	auditActorSystem     = "system"

	auditTargetApp   = "app"
	auditTargetTool  = "tool"
	auditTargetAgent = "agent"

	auditActionVersionUploaded  = "app.version.uploaded"
	auditActionVersionActivated = "app.version.activated"
	auditActionAppDeleted       = "app.deleted"
	auditActionPolicyChanged    = "tool.policy.changed"
	auditActionPublicChanged    = "tool.public.changed"
	auditActionToolReviewed     = "tool.reviewed"
	auditActionSourcesChanged   = "agent.tool_sources.changed"

	reasonFingerprintChanged = "fingerprint_changed"
	reasonManifest           = "manifest"
	reasonOperator           = "operator"

	// How a changed external tool was confirmed (R6): the explicit reviewed flag, or any policy PATCH.
	viaReviewed = "reviewed"
	viaPolicy   = "policy"

	metaAppID   = "appId"
	metaSlug    = "slug"
	metaVersion = "version"
	metaSHA256  = "sha256"
	metaToolID  = "toolId"
	metaFrom    = "from"
	metaTo      = "to"
	metaReason  = "reason"
	metaVia     = "via"
	metaAgentID = "agentId"
	metaSources = "sourceIds"
)
