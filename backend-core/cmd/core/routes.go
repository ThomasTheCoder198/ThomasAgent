package main

import (
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/trace"

	proxymodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/appproxy/model"
	attachmentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/controller"
	authcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/controller"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/service"
	composiocontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/controller"
	appcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/controller"
	evalcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/controller"
	googlecontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/controller"
	inspectorcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/controller"
	jobscontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/controller"
	mcpcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/controller"
	membercontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/controller"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// appProxyRoute is the generic app data plane (spec §14.2); M3a adds other apps beside "ragx".
const appProxyRoute = "/api/v1/orgs/:orgId/apps/ragx/*path"

type middlewares struct {
	authService    authservice.AuthService
	cookieSecure   bool
	health         map[string]httpx.ReadinessDependency
	requestTimeout time.Duration
	// readinessTimeout bounds /healthz and /readyz so a hung dependency cannot pile probes up (CORE_READINESS_TIMEOUT).
	readinessTimeout time.Duration
	// organizations is kept for RequireOrg, which the app proxy route adds behind the session group.
	organizations orgmiddleware.OrganizationLookup
	// members answers RequireMember: which org the signed-in member belongs to, read on every request.
	members membermiddleware.MembershipLookup
	// labels records the permission label of every session route; nil makes registerRoutes create one, and tests pass
	// their own to read it back.
	labels *membermiddleware.LabelRegistry
	// observeHandler is the route tests' seam (see labeledRoutes.observe); nil in production.
	observeHandler func(method, path string, handler gin.HandlerFunc) gin.HandlerFunc
	// tracer opens the chat route's server span (B2-4); nil leaves the route untraced.
	tracer trace.Tracer
}

// mountHealthRoutes keeps the probes outside /api/v1 and the session group, under their own deadline.
func mountHealthRoutes(engine *gin.Engine, mw middlewares) {
	httpx.MountHealth(engine.Group("", httpx.LimitRequestDuration(mw.readinessTimeout)), mw.health)
}

const (
	loginPath   = "/api/v1/auth/login"
	pathOrgs    = "/api/v1/orgs"
	pathOrgByID = "/api/v1/orgs/:orgId"
	// usageOrgQuery is the query parameter that names the org of a /usage read; it equals the usage controller's.
	usageOrgQuery = "orgId"
)

func registerRoutes(engine *gin.Engine, c ControllerContainer, mw middlewares) {
	mountHealthRoutes(engine, mw)
	if mw.labels == nil {
		mw.labels = membermiddleware.NewLabelRegistry(nil)
	}
	// Public by design (OD-1): Apps fetch core's token keys without a session. Like the health routes it sits outside
	// /api/v1 and the session group, and keeps the request-duration limit and the engine's access log.
	engine.GET(appcontroller.JWKSPath, httpx.LimitRequestDuration(mw.requestTimeout), c.SigningKeyController.HandleJWKS)
	api := engine.Group("", httpx.LimitRequestDuration(mw.requestTimeout))
	api.POST(loginPath, c.AuthController.HandleLogin)
	// Member sign-in is public by design: it is how a member gets a session. The callback sits behind the login IP limiter.
	api.GET(authcontroller.ProvidersPath, c.AuthController.HandleProviders)
	api.GET(authcontroller.GoogleStartPath, c.AuthController.HandleGoogleStart)
	api.GET(authcontroller.GoogleCallbackPath, c.AuthController.HandleGoogleCallback)

	// Every group below RequireSession starts with DenyUnlabeled: a route added without Register is refused.
	session := api.Group("", authmiddleware.RequireSession(mw.authService, mw.cookieSecure), membermiddleware.DenyUnlabeled(mw.labels))
	registerSessionRoutes(labeledRoutes{group: session, labels: mw.labels, observe: mw.observeHandler}, c, mw.members)
	// A path with an org is checked for membership first: a non-member gets NOT_FOUND, never ORG_DELETING.
	member := membermiddleware.RequireMember(mw.members)
	registerOrgPathRoutes(labeledRoutes{group: session.Group("", member), labels: mw.labels, observe: mw.observeHandler}, c)

	// Session (with CSRF) first, then membership, then RequireOrg: an unknown or unready org never reaches the proxy.
	orgScoped := labeledRoutes{group: session.Group("", member, orgmiddleware.RequireOrg(mw.organizations)), labels: mw.labels, observe: mw.observeHandler}
	for _, method := range proxymodel.ForwardedMethods() {
		orgScoped.handle(method, appProxyRoute, proxymodel.AppProxyLabel(), c.AppProxyController.HandleForward)
	}
	registerOrgRoutes(orgScoped, c)

	// The chat stream lives as long as a run (CORE_CHAT_RUN_DEADLINE), so it sits outside LimitRequestDuration; its
	// session, CSRF, membership and org checks are the same as every org route's.
	// TraceRequests runs first, so a 401 or 403 on the chat route is traced too.
	stream := engine.Group("", httpx.TraceRequests(mw.tracer),
		authmiddleware.RequireSession(mw.authService, mw.cookieSecure), membermiddleware.DenyUnlabeled(mw.labels),
		member, orgmiddleware.RequireOrg(mw.organizations))
	labeledRoutes{group: stream, labels: mw.labels, observe: mw.observeHandler}.POST("/api/v1/orgs/:orgId/chat", membermiddleware.Perm(permission.ChatUse), c.ChatController.HandleChat)
}

// registerSessionRoutes registers the routes that name no org: the session itself, the org collection, and the
// operator's platform catalog. Only Authenticated lets a member in.
func registerSessionRoutes(r labeledRoutes, c ControllerContainer, members membermiddleware.MembershipLookup) {
	authenticated, admin := membermiddleware.Authenticated(), membermiddleware.PlatformAdmin()
	r.POST("/api/v1/auth/logout", authenticated, c.AuthController.HandleLogout)
	r.GET("/api/v1/auth/me", authenticated, c.AuthController.HandleMe)
	registerPlatformRoutes(r, c, members)
	r.GET(pathOrgs, authenticated, c.OrganizationController.HandleListOrganizations)
	r.POST(pathOrgs, admin, c.OrganizationController.HandleCreateOrganization)
	r.GET(appcontroller.SigningKeysPath, admin, c.SigningKeyController.HandleListSigningKeys)
	// The OAuth callback has no org in its path: the tenant comes from the stored state, not from RequireOrg (R19).
	r.GET(mcpcontroller.CallbackPath, authenticated, c.MCPOAuthController.HandleCallback)
	// Google's callback is the same: session only, the org comes from the stored state (M5 R11).
	r.GET(googlecontroller.CallbackPath, authenticated, c.GoogleController.HandleCallback)
}

// registerOrgPathRoutes registers the org record itself. They sit behind RequireMember but not RequireOrg, because
// restore and delete must reach orgs that RequireOrg refuses.
func registerOrgPathRoutes(r labeledRoutes, c ControllerContainer) {
	admin := membermiddleware.PlatformAdmin()
	r.GET(pathOrgByID, membermiddleware.Authenticated(), c.OrganizationController.HandleGetOrganization)
	r.DELETE(pathOrgByID, admin, c.OrganizationController.HandleDeleteOrganization)
	r.PATCH(pathOrgByID, admin, c.OrganizationController.HandleUpdateOrganization)
	r.POST("/api/v1/orgs/:orgId/restore", admin, c.OrganizationController.HandleRestoreOrganization)
	r.POST("/api/v1/orgs/:orgId/provision", admin, c.OrganizationController.HandleProvisionOrganization)
}

// registerPlatformRoutes registers the operator's platform-level routes: providers, models, roles, budget and usage.
// Members never call them (spec §5.5), except /usage*: with orgId=<own org> a member holding usage.read reads their own
// org's usage (spec §6.4, RBAC B6); without orgId the usage routes stay admin-only.
func registerPlatformRoutes(r labeledRoutes, c ControllerContainer, members membermiddleware.MembershipLookup) {
	admin := membermiddleware.PlatformAdmin()
	usage := membermiddleware.OrgQuery(usageOrgQuery, permission.UsageRead, members)
	r.GET("/api/v1/providers", admin, c.ProviderController.HandleListProviders)
	r.POST("/api/v1/providers", admin, c.ProviderController.HandleCreateProvider)
	r.PATCH("/api/v1/providers/:providerId", admin, c.ProviderController.HandleUpdateProvider)
	r.DELETE("/api/v1/providers/:providerId", admin, c.ProviderController.HandleDeleteProvider)
	r.POST("/api/v1/providers/:providerId/test", admin, c.ProviderController.HandleTestProvider)
	r.POST("/api/v1/providers/:providerId/sync", admin, c.ProviderController.HandleSyncProvider)
	r.GET("/api/v1/models", admin, c.LLMModelController.HandleListModels)
	r.POST("/api/v1/models", admin, c.LLMModelController.HandleCreateModel)
	r.PATCH("/api/v1/models/:modelId", admin, c.LLMModelController.HandleUpdateModel)
	r.DELETE("/api/v1/models/:modelId", admin, c.LLMModelController.HandleDeleteModel)
	r.POST("/api/v1/models/:modelId/reset", admin, c.LLMModelController.HandleResetModel)
	r.POST("/api/v1/models/:modelId/test", admin, c.ModelProbeController.HandleTestModel)
	r.GET("/api/v1/model-roles", admin, c.RoleController.HandleListRoles)
	r.PUT("/api/v1/model-roles/:role", admin, c.RoleController.HandleAssignRole)
	r.DELETE("/api/v1/model-roles/:role", admin, c.RoleController.HandleClearRole)
	r.GET("/api/v1/budget", admin, c.BudgetController.HandleGetBudget)
	r.PUT("/api/v1/budget", admin, c.BudgetController.HandleUpdateLimits)
	r.POST("/api/v1/budget/raise-today", admin, c.BudgetController.HandleRaiseToday)
	r.GET("/api/v1/usage", usage, c.UsageController.HandleGetUsage)
	r.GET("/api/v1/usage/days", usage, c.UsageController.HandleListDays)
	r.GET("/api/v1/usage/models", usage, c.UsageController.HandleListModels)
	r.GET("/api/v1/usage/roles", usage, c.UsageController.HandleListRoles)
	r.GET("/api/v1/usage/tools", usage, c.UsageController.HandleListTools)
}

// registerOrgRoutes registers the business routes that run behind RequireMember and RequireOrg.
func registerOrgRoutes(r labeledRoutes, c ControllerContainer) {
	registerOrgPlatformRoutes(r, c)
	registerAgentRoutes(r, c)
	registerWidgetRoutes(r, c)
	registerMCPKeyRoutes(r, c)
	registerRunRoutes(r, c)
	registerDebugRoutes(r, c)
	registerAppRoutes(r, c)
	registerMCPRoutes(r, c.MCPServerController, c.MCPOAuthController)
	registerComposioRoutes(r, c.ComposioController)
	registerConversationRoutes(r, c)
	registerAttachmentRoutes(r, c.AttachmentController)
	registerGoogleRoutes(r, c.GoogleController, c.KBSourceController)
	registerMemberRoutes(r, c.MemberController)
}

// registerOrgPlatformRoutes are the org's model roles and budget: the owner's money decisions, admin only (spec §5.2).
func registerOrgPlatformRoutes(r labeledRoutes, c ControllerContainer) {
	admin := membermiddleware.PlatformAdmin()
	r.GET("/api/v1/orgs/:orgId/model-roles", admin, c.OrgRoleController.HandleListOrgRoles)
	r.PUT("/api/v1/orgs/:orgId/model-roles/:role", admin, c.OrgRoleController.HandleAssignOrgRole)
	r.DELETE("/api/v1/orgs/:orgId/model-roles/:role", admin, c.OrgRoleController.HandleClearOrgRole)
	r.GET("/api/v1/orgs/:orgId/budget", admin, c.BudgetController.HandleGetOrgBudget)
	r.PUT("/api/v1/orgs/:orgId/budget", admin, c.BudgetController.HandleUpdateOrgLimits)
	r.POST("/api/v1/orgs/:orgId/budget/raise-today", admin, c.BudgetController.HandleRaiseOrgToday)
}

func registerAgentRoutes(r labeledRoutes, c ControllerContainer) {
	r.GET("/api/v1/orgs/:orgId/agents", perm(permission.AgentsRead), c.AgentController.HandleListAgents)
	r.POST("/api/v1/orgs/:orgId/agents", perm(permission.AgentsCreate), c.AgentController.HandleCreateAgent)
	r.GET("/api/v1/orgs/:orgId/agents/:agentId", perm(permission.AgentsRead), c.AgentController.HandleGetAgent)
	r.PATCH("/api/v1/orgs/:orgId/agents/:agentId", perm(permission.AgentsUpdate), c.AgentController.HandleUpdateAgent)
	r.DELETE("/api/v1/orgs/:orgId/agents/:agentId", perm(permission.AgentsDelete), c.AgentController.HandleDeleteAgent)
}

// registerRunRoutes: stopping and steering a run need chat.use; the service checks the run is the caller's own (§6.2).
// The inspector follows the conversation, so another member's run needs conversations.read.
func registerRunRoutes(r labeledRoutes, c ControllerContainer) {
	r.POST("/api/v1/orgs/:orgId/runs/:runId/stop", perm(permission.ChatUse), c.ChatController.HandleStopRun)
	r.POST("/api/v1/orgs/:orgId/runs/:runId/steer", perm(permission.ChatUse), c.SteerController.HandleSteer)
	r.GET(inspectorcontroller.RoutePath, membermiddleware.OwnerOr(permission.ConversationsRead), c.InspectorController.HandleInspectRun)
}

// registerDebugRoutes: eval candidates and the dead-letter and ingest views are the "debug" group.
func registerDebugRoutes(r labeledRoutes, c ControllerContainer) {
	r.POST(evalcontroller.AddPath, perm(permission.DebugCreate), c.CandidateController.HandleAddCandidate)
	r.GET(evalcontroller.ListPath, perm(permission.DebugRead), c.CandidateController.HandleListCandidates)
	r.DELETE(evalcontroller.DeletePath, perm(permission.DebugDelete), c.CandidateController.HandleDeleteCandidate)
	r.GET(jobscontroller.DeadLettersPath, perm(permission.DebugRead), c.JobsController.HandleListDeadLetters)
	r.POST(jobscontroller.ReplayDeadLettersPath, perm(permission.DebugUpdate), c.JobsController.HandleReplayDeadLetters)
	r.DELETE(jobscontroller.DeadLetterPath, perm(permission.DebugDelete), c.JobsController.HandleDiscardDeadLetter)
	r.GET(jobscontroller.IngestSummaryPath, perm(permission.DebugRead), c.JobsController.HandleGetIngestSummary)
}

// registerConversationRoutes: the list is open to every org member (Authenticated; RequireMember already checked the
// membership) because the service scopes it by permission and never refuses it (owner decision 2026-12-06: a member
// with neither chat.use nor conversations.read gets their own conversations, normally none). Reading one conversation is
// OwnerOr(conversations.read) (own with chat.use, others with the read permission); renaming is the owner's own act,
// so it needs chat.use.
func registerConversationRoutes(r labeledRoutes, c ControllerContainer) {
	read := membermiddleware.OwnerOr(permission.ConversationsRead)
	r.GET("/api/v1/orgs/:orgId/conversations", membermiddleware.Authenticated(), c.ConversationController.HandleListConversations)
	r.GET("/api/v1/orgs/:orgId/conversations/:conversationId", read, c.ConversationController.HandleGetConversation)
	r.GET("/api/v1/orgs/:orgId/conversations/:conversationId/messages", read, c.ConversationController.HandleListMessages)
	r.PATCH("/api/v1/orgs/:orgId/conversations/:conversationId", perm(permission.ChatUse), c.ConversationController.HandleRenameConversation)
	r.DELETE("/api/v1/orgs/:orgId/conversations/:conversationId", membermiddleware.OwnerOr(permission.ConversationsDelete), c.ConversationController.HandleDeleteConversation)
}

// registerMemberRoutes mounts the org's members and invitations (RBAC B2). Resend renews an invitation: members.update.
func registerMemberRoutes(r labeledRoutes, members *membercontroller.MemberController) {
	r.GET(membercontroller.CollectionPath, perm(permission.MembersRead), members.HandleListMembers)
	r.POST(membercontroller.CollectionPath, perm(permission.MembersCreate), members.HandleInviteMember)
	r.PATCH(membercontroller.ItemPath, perm(permission.MembersUpdate), members.HandleUpdateMember)
	r.DELETE(membercontroller.ItemPath, perm(permission.MembersDelete), members.HandleDeleteMember)
	r.POST(membercontroller.ResendPath, perm(permission.MembersUpdate), members.HandleResendMember)
}

// registerGoogleRoutes mounts the org's Google connection and the Google sources of its Knowledge Bases (M5 5.4);
// the Drive connection belongs to the Knowledge Base group.
func registerGoogleRoutes(r labeledRoutes, google *googlecontroller.GoogleController, sources *googlecontroller.KBSourceController) {
	r.GET(googlecontroller.ConnectionPath, perm(permission.KnowledgeBasesRead), google.HandleGetConnection)
	r.DELETE(googlecontroller.ConnectionPath, perm(permission.KnowledgeBasesUpdate), google.HandleDeleteConnection)
	r.POST(googlecontroller.StartPath, perm(permission.KnowledgeBasesUpdate), google.HandleStart)
	r.GET(googlecontroller.PickerConfigPath, perm(permission.KnowledgeBasesUpdate), google.HandlePickerConfig)
	r.GET(googlecontroller.SourcesPath, perm(permission.KnowledgeBasesRead), sources.HandleList)
	r.POST(googlecontroller.SourcesPath, perm(permission.KnowledgeBasesUpdate), sources.HandleCreate)
	r.POST(googlecontroller.SourceSyncPath, perm(permission.KnowledgeBasesUpdate), sources.HandleSync)
	r.DELETE(googlecontroller.SourcePath, perm(permission.KnowledgeBasesUpdate), sources.HandleDelete)
}

// registerAttachmentRoutes mounts a conversation's attachments (M5 5.2): app channel only, owned by the conversation.
// Writing is the owner's chat.use; reading follows the conversation; saving to a KB also needs knowledge_bases.update
// (the service adds chat.use and conversation ownership).
func registerAttachmentRoutes(r labeledRoutes, attachments *attachmentcontroller.AttachmentController) {
	read := membermiddleware.OwnerOr(permission.ConversationsRead)
	r.POST(attachmentcontroller.CollectionPath, perm(permission.ChatUse), attachments.HandlePresign)
	r.GET(attachmentcontroller.CollectionPath, read, attachments.HandleList)
	r.GET(attachmentcontroller.ItemPath, read, attachments.HandleGet)
	r.GET(attachmentcontroller.ImagePath, read, attachments.HandleImage)
	r.GET(attachmentcontroller.ContentPath, read, attachments.HandleContent)
	r.DELETE(attachmentcontroller.ItemPath, perm(permission.ChatUse), attachments.HandleDelete)
	r.POST(attachmentcontroller.ConfirmPath, perm(permission.ChatUse), attachments.HandleConfirm)
	r.POST(attachmentcontroller.SaveToKBPath, perm(permission.KnowledgeBasesUpdate), attachments.HandleSaveToKB)
}

func registerMCPKeyRoutes(r labeledRoutes, c ControllerContainer) {
	r.GET("/api/v1/orgs/:orgId/agents/:agentId/mcp-keys", perm(permission.MCPKeysRead), c.MCPKeyController.HandleListKeys)
	r.POST("/api/v1/orgs/:orgId/agents/:agentId/mcp-keys", perm(permission.MCPKeysCreate), c.MCPKeyController.HandleCreateKey)
	r.PATCH("/api/v1/orgs/:orgId/agents/:agentId/mcp-keys/:keyId", perm(permission.MCPKeysUpdate), c.MCPKeyController.HandleUpdateKey)
	r.POST("/api/v1/orgs/:orgId/agents/:agentId/mcp-keys/:keyId/revoke", perm(permission.MCPKeysDelete), c.MCPKeyController.HandleRevokeKey)
}

// registerWidgetRoutes: PUT needs widget.update here; the controller upgrades it to widget.create when the agent has no
// widget yet, because only the service knows that.
func registerWidgetRoutes(r labeledRoutes, c ControllerContainer) {
	const widget = "/api/v1/orgs/:orgId/agents/:agentId/widget"
	r.GET(widget, perm(permission.WidgetRead), c.WidgetController.HandleGetWidget)
	r.PUT(widget, perm(permission.WidgetUpdate), c.WidgetController.HandlePutWidget)
	r.DELETE(widget, perm(permission.WidgetDelete), c.WidgetController.HandleDeleteWidget)
	r.POST(widget+"/rotate-key", perm(permission.WidgetUpdate), c.WidgetController.HandleRotateKey)
	read := perm(permission.ConversationsRead)
	r.GET(widget+"/visitors", read, c.VisitorController.HandleListVisitors)
	r.GET(widget+"/visitors/:visitorId/conversations", read, c.VisitorController.HandleVisitorConversations)
	r.GET(widget+"/visitors/:visitorId/conversations/:conversationId", read, c.VisitorController.HandleVisitorTranscript)
	r.GET(widget+"/visitors/:visitorId/conversations/:conversationId/messages", read, c.VisitorController.HandleVisitorMessages)
	r.DELETE(widget+"/visitors/:visitorId", perm(permission.ConversationsDelete), c.VisitorController.HandleEraseVisitor)
}

// registerComposioRoutes mounts the org's Composio connection (M3b): one per org, so no id is in the path.
func registerComposioRoutes(r labeledRoutes, composio *composiocontroller.ComposioController) {
	r.GET("/api/v1/orgs/:orgId/composio", perm(permission.ToolsRead), composio.HandleGetSettings)
	r.PUT("/api/v1/orgs/:orgId/composio", perm(permission.ToolsUpdate), composio.HandlePutToolkits)
	r.DELETE("/api/v1/orgs/:orgId/composio", perm(permission.ToolsDelete), composio.HandleDelete)
	r.POST("/api/v1/orgs/:orgId/composio/refresh", perm(permission.ToolsUpdate), composio.HandleRefresh)
	r.GET("/api/v1/orgs/:orgId/composio/accounts", perm(permission.ToolsRead), composio.HandleListAccounts)
	r.GET("/api/v1/orgs/:orgId/composio/toolkits", perm(permission.ToolsRead), composio.HandleListToolkits)
	r.GET("/api/v1/orgs/:orgId/composio/toolkits/:slug", perm(permission.ToolsRead), composio.HandleGetToolkit)
	r.POST("/api/v1/orgs/:orgId/composio/toolkits/:slug/connect", perm(permission.ToolsUpdate), composio.HandleConnect)
	r.DELETE("/api/v1/orgs/:orgId/composio/toolkits/:slug/account", perm(permission.ToolsDelete), composio.HandleDisconnect)
}

// registerMCPRoutes mounts the MCP server registry (M3b) on the org-scoped group; kept apart so registerOrgRoutes stays
// within the statement limit.
func registerMCPRoutes(r labeledRoutes, mcp *mcpcontroller.MCPServerController, oauth *mcpcontroller.OAuthController) {
	r.GET("/api/v1/orgs/:orgId/mcp-servers", perm(permission.ToolsRead), mcp.HandleListServers)
	r.POST("/api/v1/orgs/:orgId/mcp-servers", perm(permission.ToolsCreate), mcp.HandleCreateServer)
	r.GET("/api/v1/orgs/:orgId/mcp-servers/:serverId", perm(permission.ToolsRead), mcp.HandleGetServer)
	r.PATCH("/api/v1/orgs/:orgId/mcp-servers/:serverId", perm(permission.ToolsUpdate), mcp.HandleUpdateServer)
	r.DELETE("/api/v1/orgs/:orgId/mcp-servers/:serverId", perm(permission.ToolsDelete), mcp.HandleDeleteServer)
	r.PUT("/api/v1/orgs/:orgId/mcp-servers/:serverId/secret", perm(permission.ToolsUpdate), mcp.HandlePutSecret)
	r.POST("/api/v1/orgs/:orgId/mcp-servers/:serverId/test", perm(permission.ToolsUpdate), mcp.HandleTestServer)
	r.POST("/api/v1/orgs/:orgId/mcp-servers/:serverId/refresh", perm(permission.ToolsUpdate), mcp.HandleRefreshServer)
	r.POST(mcpcontroller.StartPath, perm(permission.ToolsUpdate), oauth.HandleStart)
}

// registerAppRoutes registers Custom App routes and the tool collections they feed. The tool-sources of an Agent
// belong to the agents group, because they edit the Agent.
func registerAppRoutes(r labeledRoutes, c ControllerContainer) {
	r.GET("/api/v1/orgs/:orgId/apps", perm(permission.ToolsRead), c.CustomAppController.HandleListApps)
	r.POST("/api/v1/orgs/:orgId/apps", perm(permission.ToolsCreate), c.CustomAppController.HandleUploadApp)
	r.GET("/api/v1/orgs/:orgId/apps/:appId", perm(permission.ToolsRead), c.CollectionController.HandleAppDetail)
	r.GET("/api/v1/orgs/:orgId/apps/:appId/tools", perm(permission.ToolsRead), c.CollectionController.HandleAppTools)
	r.GET("/api/v1/orgs/:orgId/apps/:appId/versions", perm(permission.ToolsRead), c.CollectionController.HandleAppVersions)
	r.GET("/api/v1/orgs/:orgId/mcp-servers/:serverId/tools", perm(permission.ToolsRead), c.CollectionController.HandleMCPTools)
	r.GET("/api/v1/orgs/:orgId/composio/tools", perm(permission.ToolsRead), c.CollectionController.HandleComposioTools)
	r.DELETE("/api/v1/orgs/:orgId/apps/:appId", perm(permission.ToolsDelete), c.CustomAppController.HandleDeleteApp)
	r.POST("/api/v1/orgs/:orgId/apps/:appId/versions/:versionId/activate", perm(permission.ToolsUpdate), c.CustomAppController.HandleActivateVersion)
	r.PATCH("/api/v1/orgs/:orgId/tools/:toolId", perm(permission.ToolsUpdate), c.CustomAppController.HandleUpdateTool)
	r.GET("/api/v1/orgs/:orgId/agents/:agentId/tool-sources", perm(permission.AgentsRead), c.CollectionController.HandleAgentSources)
	r.GET("/api/v1/orgs/:orgId/agents/:agentId/source-options", perm(permission.AgentsRead), c.SourceOptionController.HandleList)
	r.POST("/api/v1/orgs/:orgId/agents/:agentId/tool-sources/preview", perm(permission.AgentsUpdate), c.CustomAppController.HandlePreviewAgentToolSources)
	r.PUT("/api/v1/orgs/:orgId/agents/:agentId/tool-sources", perm(permission.AgentsUpdate), c.CustomAppController.HandlePutAgentToolSources)
	r.GET("/api/v1/orgs/:orgId/tool-calls", perm(permission.ToolsRead), c.CustomAppController.HandleListToolCalls)
}

func perm(code permission.Code) membermiddleware.Label { return membermiddleware.Perm(code) }
