package main

import (
	"time"

	attachmentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/controller"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/trace"

	proxymodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/appproxy/model"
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
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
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
	// tracer opens the chat route's server span (B2-4); nil leaves the route untraced.
	tracer trace.Tracer
}

// mountHealthRoutes keeps the probes outside /api/v1 and the session group, under their own deadline.
func mountHealthRoutes(engine *gin.Engine, mw middlewares) {
	httpx.MountHealth(engine.Group("", httpx.LimitRequestDuration(mw.readinessTimeout)), mw.health)
}

func registerRoutes(engine *gin.Engine, c ControllerContainer, mw middlewares) {
	mountHealthRoutes(engine, mw)
	// Public by design (OD-1): Apps fetch core's token keys without a session. Like the health routes it sits outside
	// /api/v1 and the session group, and keeps the request-duration limit and the engine's access log.
	engine.GET(appcontroller.JWKSPath, httpx.LimitRequestDuration(mw.requestTimeout), c.SigningKeyController.HandleJWKS)
	api := engine.Group("", httpx.LimitRequestDuration(mw.requestTimeout))
	api.POST("/api/v1/auth/login", c.AuthController.HandleLogin)

	session := api.Group("", authmiddleware.RequireSession(mw.authService, mw.cookieSecure))
	session.POST("/api/v1/auth/logout", c.AuthController.HandleLogout)
	session.GET("/api/v1/auth/me", c.AuthController.HandleMe)
	registerPlatformRoutes(session, c)
	session.GET("/api/v1/orgs", c.OrganizationController.HandleListOrganizations)
	session.POST("/api/v1/orgs", c.OrganizationController.HandleCreateOrganization)
	session.DELETE("/api/v1/orgs/:orgId", c.OrganizationController.HandleDeleteOrganization)
	session.POST("/api/v1/orgs/:orgId/restore", c.OrganizationController.HandleRestoreOrganization)
	session.GET("/api/v1/orgs/:orgId", c.OrganizationController.HandleGetOrganization)
	session.PATCH("/api/v1/orgs/:orgId", c.OrganizationController.HandleUpdateOrganization)
	session.POST("/api/v1/orgs/:orgId/provision", c.OrganizationController.HandleProvisionOrganization)
	session.GET(appcontroller.SigningKeysPath, c.SigningKeyController.HandleListSigningKeys)
	// The OAuth callback has no org in its path: the tenant comes from the stored state, not from RequireOrg (R19).
	session.GET(mcpcontroller.CallbackPath, c.MCPOAuthController.HandleCallback)
	// Google's callback is the same: session only, the org comes from the stored state (M5 R11).
	session.GET(googlecontroller.CallbackPath, c.GoogleController.HandleCallback)

	// Session (with CSRF) first, then RequireOrg: an unknown or unready org never reaches the proxy.
	orgScoped := session.Group("", orgmiddleware.RequireOrg(mw.organizations))
	for _, method := range proxymodel.ForwardedMethods() {
		orgScoped.Handle(method, appProxyRoute, c.AppProxyController.HandleForward)
	}
	registerOrgRoutes(orgScoped, c)

	// The chat stream lives as long as a run (CORE_CHAT_RUN_DEADLINE), so it sits outside LimitRequestDuration; its
	// session, CSRF and org checks are the same as every org route's.
	// TraceRequests runs first, so a 401 or 403 on the chat route is traced too.
	stream := engine.Group("", httpx.TraceRequests(mw.tracer),
		authmiddleware.RequireSession(mw.authService, mw.cookieSecure), orgmiddleware.RequireOrg(mw.organizations))
	stream.POST("/api/v1/orgs/:orgId/chat", c.ChatController.HandleChat)
}

// registerPlatformRoutes registers the operator's platform-level routes: providers, models, roles, budget and usage.
func registerPlatformRoutes(session *gin.RouterGroup, c ControllerContainer) {
	session.GET("/api/v1/providers", c.ProviderController.HandleListProviders)
	session.POST("/api/v1/providers", c.ProviderController.HandleCreateProvider)
	session.PATCH("/api/v1/providers/:providerId", c.ProviderController.HandleUpdateProvider)
	session.DELETE("/api/v1/providers/:providerId", c.ProviderController.HandleDeleteProvider)
	session.POST("/api/v1/providers/:providerId/test", c.ProviderController.HandleTestProvider)
	session.POST("/api/v1/providers/:providerId/sync", c.ProviderController.HandleSyncProvider)
	session.GET("/api/v1/models", c.LLMModelController.HandleListModels)
	session.POST("/api/v1/models", c.LLMModelController.HandleCreateModel)
	session.PATCH("/api/v1/models/:modelId", c.LLMModelController.HandleUpdateModel)
	session.DELETE("/api/v1/models/:modelId", c.LLMModelController.HandleDeleteModel)
	session.POST("/api/v1/models/:modelId/reset", c.LLMModelController.HandleResetModel)
	session.POST("/api/v1/models/:modelId/test", c.ModelProbeController.HandleTestModel)
	session.GET("/api/v1/model-roles", c.RoleController.HandleListRoles)
	session.PUT("/api/v1/model-roles/:role", c.RoleController.HandleAssignRole)
	session.DELETE("/api/v1/model-roles/:role", c.RoleController.HandleClearRole)
	session.GET("/api/v1/budget", c.BudgetController.HandleGetBudget)
	session.PUT("/api/v1/budget", c.BudgetController.HandleUpdateLimits)
	session.POST("/api/v1/budget/raise-today", c.BudgetController.HandleRaiseToday)
	session.GET("/api/v1/usage", c.UsageController.HandleGetUsage)
	session.GET("/api/v1/usage/days", c.UsageController.HandleListDays)
	session.GET("/api/v1/usage/models", c.UsageController.HandleListModels)
	session.GET("/api/v1/usage/roles", c.UsageController.HandleListRoles)
	session.GET("/api/v1/usage/tools", c.UsageController.HandleListTools)
}

// registerOrgRoutes registers the business routes that run behind RequireOrg.
func registerOrgRoutes(orgScoped *gin.RouterGroup, c ControllerContainer) {
	orgScoped.GET("/api/v1/orgs/:orgId/model-roles", c.OrgRoleController.HandleListOrgRoles)
	orgScoped.PUT("/api/v1/orgs/:orgId/model-roles/:role", c.OrgRoleController.HandleAssignOrgRole)
	orgScoped.DELETE("/api/v1/orgs/:orgId/model-roles/:role", c.OrgRoleController.HandleClearOrgRole)
	orgScoped.GET("/api/v1/orgs/:orgId/budget", c.BudgetController.HandleGetOrgBudget)
	orgScoped.PUT("/api/v1/orgs/:orgId/budget", c.BudgetController.HandleUpdateOrgLimits)
	orgScoped.POST("/api/v1/orgs/:orgId/budget/raise-today", c.BudgetController.HandleRaiseOrgToday)
	orgScoped.GET("/api/v1/orgs/:orgId/agents", c.AgentController.HandleListAgents)
	orgScoped.POST("/api/v1/orgs/:orgId/agents", c.AgentController.HandleCreateAgent)
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId", c.AgentController.HandleGetAgent)
	orgScoped.PATCH("/api/v1/orgs/:orgId/agents/:agentId", c.AgentController.HandleUpdateAgent)
	orgScoped.DELETE("/api/v1/orgs/:orgId/agents/:agentId", c.AgentController.HandleDeleteAgent)
	registerWidgetRoutes(orgScoped, c)
	registerMCPKeyRoutes(orgScoped, c)
	orgScoped.POST("/api/v1/orgs/:orgId/runs/:runId/stop", c.ChatController.HandleStopRun)
	orgScoped.POST("/api/v1/orgs/:orgId/runs/:runId/steer", c.SteerController.HandleSteer)
	orgScoped.GET(inspectorcontroller.RoutePath, c.InspectorController.HandleInspectRun)
	orgScoped.POST(evalcontroller.AddPath, c.CandidateController.HandleAddCandidate)
	orgScoped.GET(evalcontroller.ListPath, c.CandidateController.HandleListCandidates)
	orgScoped.DELETE(evalcontroller.DeletePath, c.CandidateController.HandleDeleteCandidate)
	orgScoped.GET(jobscontroller.DeadLettersPath, c.JobsController.HandleListDeadLetters)
	orgScoped.POST(jobscontroller.ReplayDeadLettersPath, c.JobsController.HandleReplayDeadLetters)
	orgScoped.DELETE(jobscontroller.DeadLetterPath, c.JobsController.HandleDiscardDeadLetter)
	orgScoped.GET(jobscontroller.IngestSummaryPath, c.JobsController.HandleGetIngestSummary)
	registerAppRoutes(orgScoped, c)
	registerMCPRoutes(orgScoped, c.MCPServerController, c.MCPOAuthController)
	registerComposioRoutes(orgScoped, c.ComposioController)
	orgScoped.GET("/api/v1/orgs/:orgId/conversations", c.ConversationController.HandleListConversations)
	orgScoped.GET("/api/v1/orgs/:orgId/conversations/:conversationId", c.ConversationController.HandleGetConversation)
	orgScoped.GET("/api/v1/orgs/:orgId/conversations/:conversationId/messages", c.ConversationController.HandleListMessages)
	orgScoped.PATCH("/api/v1/orgs/:orgId/conversations/:conversationId", c.ConversationController.HandleRenameConversation)
	orgScoped.DELETE("/api/v1/orgs/:orgId/conversations/:conversationId", c.ConversationController.HandleDeleteConversation)
	registerAttachmentRoutes(orgScoped, c.AttachmentController)
	registerGoogleRoutes(orgScoped, c.GoogleController, c.KBSourceController)
	registerMemberRoutes(orgScoped, c.MemberController)
}

// registerMemberRoutes mounts the org's members and invitations (RBAC B2); B3 puts the members.* labels on them.
func registerMemberRoutes(orgScoped *gin.RouterGroup, members *membercontroller.MemberController) {
	orgScoped.GET(membercontroller.CollectionPath, members.HandleListMembers)
	orgScoped.POST(membercontroller.CollectionPath, members.HandleInviteMember)
	orgScoped.PATCH(membercontroller.ItemPath, members.HandleUpdateMember)
	orgScoped.DELETE(membercontroller.ItemPath, members.HandleDeleteMember)
	orgScoped.POST(membercontroller.ResendPath, members.HandleResendMember)
}

// registerGoogleRoutes mounts the org's Google connection and the Google sources of its Knowledge Bases (M5 5.4).
func registerGoogleRoutes(orgScoped *gin.RouterGroup, google *googlecontroller.GoogleController, sources *googlecontroller.KBSourceController) {
	orgScoped.GET(googlecontroller.ConnectionPath, google.HandleGetConnection)
	orgScoped.DELETE(googlecontroller.ConnectionPath, google.HandleDeleteConnection)
	orgScoped.POST(googlecontroller.StartPath, google.HandleStart)
	orgScoped.GET(googlecontroller.PickerConfigPath, google.HandlePickerConfig)
	orgScoped.GET(googlecontroller.SourcesPath, sources.HandleList)
	orgScoped.POST(googlecontroller.SourcesPath, sources.HandleCreate)
	orgScoped.POST(googlecontroller.SourceSyncPath, sources.HandleSync)
	orgScoped.DELETE(googlecontroller.SourcePath, sources.HandleDelete)
}

// registerAttachmentRoutes mounts a conversation's attachments (M5 5.2): app channel only, owned by the conversation.
func registerAttachmentRoutes(orgScoped *gin.RouterGroup, attachments *attachmentcontroller.AttachmentController) {
	orgScoped.POST(attachmentcontroller.CollectionPath, attachments.HandlePresign)
	orgScoped.GET(attachmentcontroller.CollectionPath, attachments.HandleList)
	orgScoped.GET(attachmentcontroller.ItemPath, attachments.HandleGet)
	orgScoped.GET(attachmentcontroller.ImagePath, attachments.HandleImage)
	orgScoped.GET(attachmentcontroller.ContentPath, attachments.HandleContent)
	orgScoped.DELETE(attachmentcontroller.ItemPath, attachments.HandleDelete)
	orgScoped.POST(attachmentcontroller.ConfirmPath, attachments.HandleConfirm)
	orgScoped.POST(attachmentcontroller.SaveToKBPath, attachments.HandleSaveToKB)
}

func registerMCPKeyRoutes(orgScoped *gin.RouterGroup, c ControllerContainer) {
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId/mcp-keys", c.MCPKeyController.HandleListKeys)
	orgScoped.POST("/api/v1/orgs/:orgId/agents/:agentId/mcp-keys", c.MCPKeyController.HandleCreateKey)
	orgScoped.PATCH("/api/v1/orgs/:orgId/agents/:agentId/mcp-keys/:keyId", c.MCPKeyController.HandleUpdateKey)
	orgScoped.POST("/api/v1/orgs/:orgId/agents/:agentId/mcp-keys/:keyId/revoke", c.MCPKeyController.HandleRevokeKey)
}

func registerWidgetRoutes(orgScoped *gin.RouterGroup, c ControllerContainer) {
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId/widget", c.WidgetController.HandleGetWidget)
	orgScoped.PUT("/api/v1/orgs/:orgId/agents/:agentId/widget", c.WidgetController.HandlePutWidget)
	orgScoped.DELETE("/api/v1/orgs/:orgId/agents/:agentId/widget", c.WidgetController.HandleDeleteWidget)
	orgScoped.POST("/api/v1/orgs/:orgId/agents/:agentId/widget/rotate-key", c.WidgetController.HandleRotateKey)
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId/widget/visitors", c.VisitorController.HandleListVisitors)
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId/widget/visitors/:visitorId/conversations", c.VisitorController.HandleVisitorConversations)
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId/widget/visitors/:visitorId/conversations/:conversationId", c.VisitorController.HandleVisitorTranscript)
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId/widget/visitors/:visitorId/conversations/:conversationId/messages", c.VisitorController.HandleVisitorMessages)
	orgScoped.DELETE("/api/v1/orgs/:orgId/agents/:agentId/widget/visitors/:visitorId", c.VisitorController.HandleEraseVisitor)
}

// registerComposioRoutes mounts the org's Composio connection (M3b): one per org, so no id is in the path.
func registerComposioRoutes(orgScoped *gin.RouterGroup, composio *composiocontroller.ComposioController) {
	orgScoped.GET("/api/v1/orgs/:orgId/composio", composio.HandleGetSettings)
	orgScoped.PUT("/api/v1/orgs/:orgId/composio", composio.HandlePutToolkits)
	orgScoped.DELETE("/api/v1/orgs/:orgId/composio", composio.HandleDelete)
	orgScoped.POST("/api/v1/orgs/:orgId/composio/refresh", composio.HandleRefresh)
	orgScoped.GET("/api/v1/orgs/:orgId/composio/accounts", composio.HandleListAccounts)
	orgScoped.GET("/api/v1/orgs/:orgId/composio/toolkits", composio.HandleListToolkits)
	orgScoped.GET("/api/v1/orgs/:orgId/composio/toolkits/:slug", composio.HandleGetToolkit)
	orgScoped.POST("/api/v1/orgs/:orgId/composio/toolkits/:slug/connect", composio.HandleConnect)
	orgScoped.DELETE("/api/v1/orgs/:orgId/composio/toolkits/:slug/account", composio.HandleDisconnect)
}

// registerMCPRoutes mounts the MCP server registry (M3b) on the org-scoped group; kept apart so registerOrgRoutes stays
// within the statement limit.
func registerMCPRoutes(orgScoped *gin.RouterGroup, mcp *mcpcontroller.MCPServerController, oauth *mcpcontroller.OAuthController) {
	orgScoped.GET("/api/v1/orgs/:orgId/mcp-servers", mcp.HandleListServers)
	orgScoped.POST("/api/v1/orgs/:orgId/mcp-servers", mcp.HandleCreateServer)
	orgScoped.GET("/api/v1/orgs/:orgId/mcp-servers/:serverId", mcp.HandleGetServer)
	orgScoped.PATCH("/api/v1/orgs/:orgId/mcp-servers/:serverId", mcp.HandleUpdateServer)
	orgScoped.DELETE("/api/v1/orgs/:orgId/mcp-servers/:serverId", mcp.HandleDeleteServer)
	orgScoped.PUT("/api/v1/orgs/:orgId/mcp-servers/:serverId/secret", mcp.HandlePutSecret)
	orgScoped.POST("/api/v1/orgs/:orgId/mcp-servers/:serverId/test", mcp.HandleTestServer)
	orgScoped.POST("/api/v1/orgs/:orgId/mcp-servers/:serverId/refresh", mcp.HandleRefreshServer)
	orgScoped.POST(mcpcontroller.StartPath, oauth.HandleStart)
}

// registerAppRoutes registers Custom App routes and the tool collections they feed.
func registerAppRoutes(orgScoped *gin.RouterGroup, c ControllerContainer) {
	orgScoped.GET("/api/v1/orgs/:orgId/apps", c.CustomAppController.HandleListApps)
	orgScoped.POST("/api/v1/orgs/:orgId/apps", c.CustomAppController.HandleUploadApp)
	orgScoped.GET("/api/v1/orgs/:orgId/apps/:appId", c.CollectionController.HandleAppDetail)
	orgScoped.GET("/api/v1/orgs/:orgId/apps/:appId/tools", c.CollectionController.HandleAppTools)
	orgScoped.GET("/api/v1/orgs/:orgId/apps/:appId/versions", c.CollectionController.HandleAppVersions)
	orgScoped.GET("/api/v1/orgs/:orgId/mcp-servers/:serverId/tools", c.CollectionController.HandleMCPTools)
	orgScoped.GET("/api/v1/orgs/:orgId/composio/tools", c.CollectionController.HandleComposioTools)
	orgScoped.DELETE("/api/v1/orgs/:orgId/apps/:appId", c.CustomAppController.HandleDeleteApp)
	orgScoped.POST("/api/v1/orgs/:orgId/apps/:appId/versions/:versionId/activate", c.CustomAppController.HandleActivateVersion)
	orgScoped.PATCH("/api/v1/orgs/:orgId/tools/:toolId", c.CustomAppController.HandleUpdateTool)
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId/tool-sources", c.CollectionController.HandleAgentSources)
	orgScoped.GET("/api/v1/orgs/:orgId/agents/:agentId/source-options", c.SourceOptionController.HandleList)
	orgScoped.POST("/api/v1/orgs/:orgId/agents/:agentId/tool-sources/preview", c.CustomAppController.HandlePreviewAgentToolSources)
	orgScoped.PUT("/api/v1/orgs/:orgId/agents/:agentId/tool-sources", c.CustomAppController.HandlePutAgentToolSources)
	orgScoped.GET("/api/v1/orgs/:orgId/tool-calls", c.CustomAppController.HandleListToolCalls)
}
