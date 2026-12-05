package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"time"

	attachmentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/controller"
	attachmentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	attachmentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	membercontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/controller"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	memberservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	agentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/controller"
	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	agentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/service"
	proxycontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/appproxy/controller"
	proxyservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/appproxy/service"
	approvalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/repository"
	authcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/controller"
	authlimiter "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/limiter"
	authrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/repository"
	authservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/service"
	budgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/controller"
	budgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/repository"
	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/control"
	chatcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/runstream"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composiocontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/controller"
	composiorepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/repository"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	convcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/controller"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/controller"
	appmanifest "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/manifest"
	apprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	appservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	evalcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/controller"
	evalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/repository"
	evalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	googlecontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/controller"
	inspectorcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/controller"
	inspectorservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/service"
	jobscontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/controller"
	jobsservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/service"
	llmcache "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/cache"
	llmclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/client"
	llmcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/controller"
	llmrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	llmservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/service"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/controller"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	mcpservercontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/controller"
	mcpserverrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/repository"
	mcpserverservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
	orgcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/controller"
	orgrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/oncegate"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
	usagecontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/controller"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
	widgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
	widgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

// The containers below are the composition root, one per layer, built in this order:
// clients → repositories → services → controllers.

const providerCatalogBreaker = "provider-catalog"

type ClientContainer struct {
	ModelCatalog  *llmclient.HTTPModelCatalog
	Ragx          *ragx.Caller
	CallLog       *calllog.Logger
	ModelRegistry *genkitx.Registry
	ProbeRegistry *genkitx.Registry
	// Signer signs App tokens; the signing-key routes publish its public keys.
	Signer *apptoken.Signer
	// CustomApp makes one Custom App tool call; the worker's run loop calls it for the Agent's `auto` App tools.
	CustomApp *appclient.AppClient
	// KBManifest caches ragx's App manifest, the source of the KB tool definitions the run loop offers; its Count backs
	// the per-Agent tool cap.
	KBManifest *ragx.KBManifest
	// MCPDialer opens sessions to org-registered MCP servers through the SSRF guard (R11).
	MCPDialer mcpx.Dialer
	// MCPHTTP is the same guarded, instrumented transport for OAuth discovery and registration (target "mcp").
	MCPHTTP *http.Client
	// Composio is the REST client of the org's Tool Router session, behind its own SSRF guard (R11).
	Composio *composioclient.RESTClient
}

// customAppToolLogger marks every tool.call line of a Custom App call so the metrics get bounded labels (R21).
type customAppToolLogger struct{ log *calllog.Logger }

func (l customAppToolLogger) Tool(ctx context.Context, call calllog.ToolCall) {
	call.CustomApp = true
	l.log.Tool(ctx, call)
}

// newAppHTTPClient is the transport chain of App calls: the SSRF guard inside the outbound metrics (`target="app"`,
// which also forwards X-Request-Id, R11). It has no client timeout: each call's deadline comes from its context, and
// the connect timeout belongs to the dialer, so a slow tool is not cut off at the connect timeout.
func newAppHTTPClient(cfg config.CustomAppConfig, recorder outbound.Recorder) (*http.Client, error) {
	guarded, err := outbound.NewGuardedClientWith(appclient.GuardConfig(cfg), &net.Resolver{}, &net.Dialer{Timeout: cfg.ConnectTimeout})
	if err != nil {
		return nil, fmt.Errorf("custom app HTTP configuration: %w", err)
	}
	return &http.Client{Transport: outbound.Instrument(guarded.Transport, outbound.TargetApp, recorder, true), CheckRedirect: guarded.CheckRedirect}, nil
}

// newMCPDialer is the transport chain of MCP calls: the SSRF guard inside the outbound metrics (`target="mcp"`). Unlike
// Apps, MCP servers are third parties: X-Request-Id is not forwarded (R17). Timeouts belong to the dialer and each call.
func newMCPDialer(cfg config.MCPConfig, recorder outbound.Recorder, log *slog.Logger) (mcpx.Dialer, error) {
	client, err := newMCPHTTPClient(cfg, recorder)
	if err != nil {
		return nil, err
	}
	return mcpx.NewDialer(client, cfg, log), nil
}

// newMCPHTTPClient is the guarded, instrumented client shared by the dialer and OAuth discovery.
func newMCPHTTPClient(cfg config.MCPConfig, recorder outbound.Recorder) (*http.Client, error) {
	guarded, err := outbound.NewGuardedClientWith(mcpx.GuardConfig(cfg), &net.Resolver{}, &net.Dialer{Timeout: cfg.ConnectTimeout})
	if err != nil {
		return nil, fmt.Errorf("mcp HTTP configuration: %w", err)
	}
	return &http.Client{Transport: outbound.Instrument(guarded.Transport, outbound.TargetMCP, recorder, false), CheckRedirect: guarded.CheckRedirect}, nil
}

// newComposioClient is the transport chain of Composio REST calls: the SSRF guard inside the outbound metrics
// (`target="composio"`). Composio is a third party, so X-Request-Id is not forwarded (R17).
func newComposioClient(cfg config.ComposioConfig, allowlist []string, recorder outbound.Recorder, log *slog.Logger) (*composioclient.RESTClient, error) {
	guarded, err := outbound.NewGuardedClientWith(composioclient.GuardConfig(cfg, allowlist), &net.Resolver{}, &net.Dialer{Timeout: cfg.Timeout})
	if err != nil {
		return nil, fmt.Errorf("composio HTTP configuration: %w", err)
	}
	client := &http.Client{Transport: outbound.Instrument(guarded.Transport, outbound.TargetComposio, recorder, false), CheckRedirect: guarded.CheckRedirect}
	return composioclient.NewComposioRESTClient(client, cfg, log), nil
}

func (rt *coreRuntime) initClientContainer(signingKey ed25519.PrivateKey) (ClientContainer, error) {
	httpClient, err := outbound.NewClient(rt.cfg.ProviderHTTPTimeout, rt.cfg.ProviderPrivateAllowlist)
	if err != nil {
		return ClientContainer{}, fmt.Errorf("provider HTTP configuration: %w", err)
	}
	breaker := retry.NewBreaker(providerCatalogBreaker, rt.cfg.ProviderBreaker)
	modelCatalog := llmclient.NewHTTPModelCatalogWithClient(retry.NewPolicy(rt.cfg.Retry), httpClient, rt.cfg.ProviderMaxResponseBytes, breaker, rt.log, rt.cfg.ProviderMaxBreakers)
	modelCatalog.Metrics = rt.metrics
	var recorder outbound.Recorder
	var llmRecorder calllog.LLMRecorder
	if rt.metrics != nil { // a nil *Metrics inside an interface would panic on the first call
		recorder, llmRecorder = rt.metrics, rt.metrics
	}
	llmHTTP := *httpClient
	llmHTTP.Timeout = 0
	llmHTTP.Transport = outbound.Instrument(httpClient.Transport, outbound.TargetLLM, recorder, false)
	llmHTTP.Transport = genkitx.CountAttempts(llmHTTP.Transport)
	modelRegistry := genkitx.NewModelRegistry(genkitx.Config{
		CacheSize: rt.cfg.LLM.GenkitCacheSize, HTTPClient: &llmHTTP, MaxRetries: rt.cfg.Retry.MaxAttempts - 1,
	})
	// The Settings Test button is one attempt bounded by its timeout, so it never uses the run's retry budget.
	probeRegistry := genkitx.NewModelRegistry(genkitx.Config{CacheSize: rt.cfg.LLM.GenkitCacheSize, HTTPClient: &llmHTTP})
	callLog := calllog.New(rt.log, llmRecorder, rt.cfg.LLMLog)
	// The JWKS lists these keys, so a typo must stop startup (serve, worker and eval alike), not publish a short list.
	if _, err := apptoken.ParsePreviousPublicKeys(rt.cfg.App.PreviousPublicKeys); err != nil {
		return ClientContainer{}, err
	}
	signer := apptoken.NewAppTokenSigner(signingKey, rt.cfg.App, time.Now, uuid.NewString)
	ragxCaller, err := ragx.NewRagxCaller(rt.cfg.Ragx, signer, recorder, rt.log, callLog)
	if err != nil {
		return ClientContainer{}, fmt.Errorf("ragx client: %w", err)
	}
	appHTTP, err := newAppHTTPClient(rt.cfg.CustomApp, recorder)
	if err != nil {
		return ClientContainer{}, err
	}
	customApp := appclient.NewAppClient(rt.cfg.CustomApp, appHTTP, signer, rt.log, customAppToolLogger{log: callLog})
	kbManifest := ragx.NewKBManifest(ragxCaller.GetManifest, rt.cfg.Ragx.ManifestTTL, time.Now, rt.log,
		ragx.WithManifestLimits(appmanifest.Limits{MaxBytes: rt.cfg.CustomApp.ManifestMaxBytes, MaxTimeout: rt.cfg.CustomApp.MaxTimeout}))
	mcpHTTP, err := newMCPHTTPClient(rt.cfg.MCP, recorder)
	if err != nil {
		return ClientContainer{}, err
	}
	mcpDialer := mcpx.NewDialer(mcpHTTP, rt.cfg.MCP, rt.log)
	composio, err := newComposioClient(rt.cfg.Composio, rt.cfg.MCP.PrivateAllowlist, recorder, rt.log)
	if err != nil {
		return ClientContainer{}, err
	}
	return ClientContainer{ModelCatalog: modelCatalog, Ragx: ragxCaller, CallLog: callLog, ModelRegistry: modelRegistry, ProbeRegistry: probeRegistry, Signer: signer, CustomApp: customApp,
		KBManifest: kbManifest, MCPDialer: mcpDialer, MCPHTTP: mcpHTTP, Composio: composio}, nil
}

// kbToolCountStatic is the number of KB tools every Agent offers (the four ragx.ToolKB* tools) until ragx's manifest has
// been read; it counts toward the per-Agent tool cap.
const kbToolCountStatic = 4

// kbToolCount is the manifest's KB tool count, or the static four before the manifest has been read (the process that
// serves the API never fetches it: only a run does).
func kbToolCount(manifest *ragx.KBManifest) func() int {
	return func() int {
		if n := manifest.Count(); n > 0 {
			return n
		}
		return kbToolCountStatic
	}
}

type RepositoryContainer struct {
	AgentRepo        agentrepository.AgentRepo
	WidgetRepo       widgetrepository.WidgetRepo
	MCPKeyRepo       mcpserverrepository.KeyRepo
	ApprovalRepo     approvalrepository.ApprovalRepo
	ConversationRepo convrepository.ConversationRepo
	AttachmentRepo   attachmentrepository.AttachmentRepo
	MessageRepo      convrepository.MessageRepo
	RunRepo          convrepository.RunRepo
	UserRepo         authrepository.UserRepo
	SessionRepo      authrepository.SessionRepo
	ProviderRepo     llmrepository.ProviderRepo
	LLMModelRepo     llmrepository.LLMModelRepo
	RoleRepo         llmrepository.RoleRepo
	UsageRepo        usagerepository.UsageRepo
	BudgetRepo       budgetrepository.BudgetRepo
	CandidateRepo    evalrepository.CandidateRepo
	CustomAppRepo    apprepository.AppRepo
	CustomToolRepo   apprepository.ToolRepo
	AgentSourceRepo  apprepository.AgentSourceRepo
	ToolCallRepo     apprepository.ToolCallRepo
	MCPServerRepo    mcprepository.ServerRepo
	MCPOAuthRepo     mcprepository.OAuthClientRepo
	ComposioRepo     composiorepository.ConnectionRepo

	OrganizationRepo orgrepository.OrganizationRepo
}

func (rt *coreRuntime) initRepositoryContainer(pool *pgxpool.Pool) RepositoryContainer {
	providerRepo := llmrepository.NewProviderRepo()
	return RepositoryContainer{
		AgentRepo:        agentrepository.NewAgentRepo(),
		WidgetRepo:       widgetrepository.NewWidgetRepo(),
		MCPKeyRepo:       mcpserverrepository.NewKeyRepo(),
		ApprovalRepo:     approvalrepository.NewApprovalRepo(),
		ConversationRepo: convrepository.NewConversationRepo(),
		AttachmentRepo:   attachmentrepository.NewAttachmentRepo(),
		MessageRepo:      convrepository.NewMessageRepo(),
		RunRepo:          convrepository.NewRunRepo(),
		UserRepo:         authrepository.NewUserRepo(pool),
		SessionRepo:      authrepository.NewSessionRepo(pool, rt.cfg.Auth.SessionTouchInterval),
		ProviderRepo:     providerRepo,
		LLMModelRepo:     llmrepository.NewLLMModelRepo(providerRepo),
		RoleRepo:         llmrepository.NewRoleRepo(),
		UsageRepo:        usagerepository.NewUsageRepo(),
		BudgetRepo:       budgetrepository.NewBudgetRepo(),
		CandidateRepo:    evalrepository.NewCandidateRepo(),
		CustomAppRepo:    apprepository.NewAppRepo(),
		CustomToolRepo:   apprepository.NewToolRepo(),
		AgentSourceRepo:  apprepository.NewAgentSourceRepo(),
		ToolCallRepo:     apprepository.NewToolCallRepo(),
		MCPServerRepo:    mcprepository.NewMCPServerRepo(),
		MCPOAuthRepo:     mcprepository.NewOAuthClientRepo(),
		ComposioRepo:     composiorepository.NewComposioRepo(),

		OrganizationRepo: orgrepository.NewOrganizationRepo(),
	}
}

// WidgetServices groups the widget services: the operator's registry, the operator's visitor views, and the
// visitor-facing public side (registry and chat). The public ones are nil unless CORE_WIDGET_ENABLED: they need the
// widget secrets.
type WidgetServices struct {
	WidgetService       widgetservice.WidgetService
	VisitorService      widgetservice.VisitorService
	PublicWidgetService widgetservice.PublicWidgetService
	PublicChatService   widgetservice.PublicChatService
}

type ServiceContainer struct {
	AgentMCPServices
	SourceOptionService appservice.SourceOptionService
	CollectionService   appservice.CollectionService
	AgentService        agentservice.AgentService
	WidgetServices
	ConversationService convservice.ConversationService
	RetentionService    convservice.RetentionService
	AttachmentService   attachmentservice.AttachmentService
	Google              GoogleServices
	// ChatStore is the persistence port of the chat run; RunService is its loop and pre-run checks (`core worker` runs
	// Execute, ChatService calls Validate, CheckBudget and CheckModel before BeginRun); ChatService is the API side: begin, relay, stop.
	ChatStore         convservice.ChatStore
	RunService        chatservice.RunService
	ChatService       chatservice.ChatService
	SteerService      chatservice.SteerService
	AuthService       authservice.AuthService
	ProviderService   llmservice.ProviderService
	LLMModelService   llmservice.LLMModelService
	ModelSyncService  llmservice.ModelSyncService
	RoleService       llmservice.RoleService
	ResolveService    llmservice.ResolveService
	ModelProbeService llmservice.ModelProbeService
	OrgRoleService    llmservice.OrgRoleService
	BudgetService     budgetservice.BudgetService
	UsageService      usageservice.UsageService
	InspectorService  inspectorservice.InspectorService
	CandidateService  evalservice.CandidateService
	DeadLetterService jobsservice.DeadLetterService
	CustomAppService  appservice.AppService
	MCPClientServices
	ComposioService composioservice.ComposioService

	OrganizationService orgservice.OrganizationService
	AppProxyService     proxyservice.AppProxyService
	MemberService       memberservice.MemberService
	// MembershipDirectory answers the request principal, /auth/me and the member's org list.
	MembershipDirectory memberservice.MembershipDirectory
}

// newModelServices builds the provider vault service and the role resolver; `core serve` and `core worker` share them.
func newModelServices(pool *pgxpool.Pool, cipher *vault.Cipher, clients ClientContainer, repositories RepositoryContainer, cache ...llmservice.ModelCacheService) (llmservice.ProviderService, llmservice.ResolveService) {
	providerService := llmservice.NewProviderService(pool, vault.NewStore(cipher), repositories.ProviderRepo, clients.ModelCatalog, cache...)
	return providerService, llmservice.NewResolveService(pool, providerService, repositories.LLMModelRepo, repositories.RoleRepo)
}

// newLedgerService is the cost ledger the run loop and the model Test write to; it prices a call without a provider
// cost from the platform's models table (R3).
func newLedgerService(pool *pgxpool.Pool, repositories RepositoryContainer) usageservice.LedgerService {
	return usageservice.NewLedgerService(pool, repositories.UsageRepo, usageservice.NewModelPriceLookup(pool, repositories.LLMModelRepo), time.Now)
}

// newBudgetService is the budget guard the API (daily check, Settings) and the worker (run cap) share; the spend it
// reads is the ledger's.
func (rt *coreRuntime) newBudgetService(pool *pgxpool.Pool, repositories RepositoryContainer) budgetservice.BudgetService {
	return budgetservice.NewBudgetService(pool, repositories.BudgetRepo, repositories.UsageRepo, rt.cfg.Budget, time.Now)
}

// newRunService is the one place the run loop is assembled, so the API's pre-run checks and the worker's executor use
// the same model resolution and ragx caller.
func (rt *coreRuntime) newRunService(store convservice.ChatStore, agents agentservice.AgentService, resolve llmservice.ResolveService, ledger usageservice.LedgerService, budget budgetservice.BudgetService, clients ClientContainer, appTools chatservice.AppToolSource, externalTools chatservice.ExternalToolSource, externalCalls chatservice.ExternalCallerFactory, attachments chatservice.AttachmentResolver, vision chatservice.VisionDescriber, auditDB postgres.DBTX, toolQuotaRedis *redis.Client) (chatservice.RunService, error) {
	// Without a database the auditor stays nil (audits nothing) instead of writing through a nil DBTX.
	var auditor chatservice.ToolAuditor
	if auditDB != nil {
		auditor = audit.NewWriter()
	}
	embedded, err := chatservice.KBToolDefs()
	if err != nil {
		return nil, err
	}
	deps := chatservice.RunDeps{
		KBTools: chatservice.NewManifestKBSource(embedded, clients.KBManifest),
		Store:   store, Agents: agents, Models: resolve, Registry: clients.ModelRegistry, Tools: clients.Ragx, AppTools: appTools, ExternalTools: externalTools, ExternalCalls: externalCalls, Apps: clients.CustomApp,
		Audit: auditor, AuditDB: auditDB, Calls: clients.CallLog, Ledger: ledger, Budget: budget,
		Attachments: attachments, AttachmentTools: clients.Ragx, AttachmentMaxPerMessage: rt.cfg.Attachment.MaxPerMessage, Vision: vision,
		Config: rt.cfg.Chat, SnippetMaxRunes: rt.cfg.Widget.SnippetMaxRunes, ToolTimeout: rt.cfg.Ragx.ToolTimeout, ApprovalTTL: rt.cfg.ToolApproval.TTL, DecisionTimeout: rt.cfg.LLM.DecisionTimeout, Log: rt.log,
		Tracer: rt.tracer(), LogContent: rt.cfg.LLMLog.Content, LogContentMaxBytes: rt.cfg.LLMLog.ContentMaxBytes,
	}
	// Only the worker executes runs, so only it meters a widget visitor's tool calls (addendum §3.5).
	if deps.ToolLimiter = rt.newToolLimiter(toolQuotaRedis); deps.ToolLimiter != nil {
		deps.WidgetToolCallsPerHour = rt.cfg.Widget.ToolCallsPerVisitorPerHour
		deps.MCPToolCallsPerKeyPerHour = rt.cfg.MCPServer.ToolCallsPerKeyPerHour
		if rt.metrics != nil { // a nil *Metrics inside the interface would panic on the first refusal
			deps.Metrics = rt.metrics
		}
	}
	return chatservice.NewRunService(deps)
}

// newChatService wires the API side of a chat run. The relay here only publishes the one job a run just enqueued
// (PublishOne); the batch loop that backs it up runs in `core worker`.
func (rt *coreRuntime) newChatService(pool *pgxpool.Pool, redisClient *redis.Client, store convservice.ChatStore, checks chatservice.RunService, attachments chatservice.AttachmentGate) chatservice.ChatService {
	publisher := &platformjobs.OutboxRelay{Pool: pool, Redis: redisClient, BatchSize: rt.cfg.OutboxRelay.BatchSize, StreamMaxLen: rt.cfg.OutboxRelay.StreamMaxLen, Log: rt.log}
	if rt.metrics != nil { // a nil *Metrics inside the interface would panic on the first publish
		publisher.Metrics = rt.metrics
	}
	reader := &runstream.Reader{
		Redis: redisClient, BlockTimeout: rt.cfg.Stream.BlockTimeout, StatusCheck: rt.cfg.Chat.RelayStatusCheck,
		Status: func(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error) {
			run, err := store.RunStatus(ctx, runID)
			return run.Status, err
		},
	}
	return chatservice.NewChatService(chatservice.ChatDeps{
		Attachments: attachments, Checks: checks, Store: store, Jobs: publisher, Stream: reader, Control: control.NewBus(redisClient), Config: rt.cfg.Chat, Log: rt.log, Principals: membermiddleware.ContextPrincipalReader{},
	})
}

// newAttachmentResolver is what the API's Begin and the worker's prompt read attachments through.
func (rt *coreRuntime) newAttachmentResolver(pool *pgxpool.Pool, repositories RepositoryContainer, clients ClientContainer) attachmentservice.AttachmentResolver {
	return attachmentservice.NewAttachmentResolver(pool, repositories.AttachmentRepo, clients.Ragx, rt.cfg.Attachment, time.Now)
}

// newVisionDescriber is the vision role of chat images: the API asks it whether one can read an image, the worker asks it
// to describe one. It records its calls on the same ledger as the run loop.
func (rt *coreRuntime) newVisionDescriber(pool *pgxpool.Pool, repositories RepositoryContainer, clients ClientContainer, resolve llmservice.ResolveService, ledger usageservice.LedgerService) attachmentservice.VisionDescriber {
	return attachmentservice.NewVisionDescriber(attachmentservice.VisionDeps{
		DB: pool, Repo: repositories.AttachmentRepo, Ragx: clients.Ragx, Models: resolve, Registry: clients.ModelRegistry, Ledger: ledger,
		Config: rt.cfg.Attachment, Log: rt.log, Now: time.Now,
	})
}

// newAttachmentService is the API side of chat attachments: ownership of the conversation, the upload limits and the
// reads that combine core's row with ragx's status.
func (rt *coreRuntime) newAttachmentService(pool *pgxpool.Pool, repositories RepositoryContainer, clients ClientContainer, agents agentservice.AgentService) attachmentservice.AttachmentService {
	return attachmentservice.NewAttachmentService(attachmentservice.Deps{
		DB: pool, Tx: postgres.NewTransactor(pool), Repo: repositories.AttachmentRepo, Ragx: clients.Ragx, Agents: agents,
		Audit: audit.NewWriter(), Config: rt.cfg.Attachment, Log: rt.log, Now: time.Now, Principals: membermiddleware.ContextPrincipalReader{},
	})
}

// newCustomAppService is the Custom App registry the API serves and the worker reads Agent tools from.
func (rt *coreRuntime) newCustomAppService(pool *pgxpool.Pool, repositories RepositoryContainer, clients ClientContainer) appservice.AppService {
	return appservice.NewAppService(repositories.CustomAppRepo, repositories.CustomToolRepo, repositories.AgentSourceRepo,
		repositories.ToolCallRepo, agentLookup{pool: pool, repo: repositories.AgentRepo}, postgres.NewTransactor(pool), audit.NewWriter(), rt.cfg.CustomApp,
		kbToolCount(clients.KBManifest), rt.cfg.Chat.MaxTools, time.Now)
}

// initWorkerRunService builds the run loop for `core worker` without the API's owner bootstrap.
func (rt *coreRuntime) initWorkerRunService(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, signingKey ed25519.PrivateKey) (chatservice.RunService, attachmentservice.AttachmentPurgeService, error) {
	clients, err := rt.initClientContainer(signingKey)
	if err != nil {
		return nil, nil, err
	}
	repositories := rt.initRepositoryContainer(pool)
	_, resolveService := newModelServices(pool, cipher, clients, repositories)
	agentService := agentservice.NewAgentService(pool, repositories.AgentRepo, clients.Ragx, resolveService, rt.log)
	chatStore := convservice.NewChatStore(pool, repositories.ConversationRepo, repositories.MessageRepo, repositories.RunRepo, repositories.AgentRepo, repositories.ApprovalRepo, repositories.CustomToolRepo, rt.cfg.Chat.FinishTimeout, rt.log)
	// Only the worker executes runs, so only it reads the Agent's App and MCP tools; `core serve` uses the service for pre-run checks.
	appService := rt.newCustomAppService(pool, repositories, clients)
	runService, err := rt.newRunService(chatStore, agentService, resolveService, newLedgerService(pool, repositories), rt.newBudgetService(pool, repositories), clients,
		appService, appService, rt.newExternalCallerFactory(pool, redisClient, cipher, clients, repositories), rt.newAttachmentResolver(pool, repositories, clients), rt.newVisionDescriber(pool, repositories, clients, resolveService, newLedgerService(pool, repositories)), pool, redisClient)
	if err != nil {
		return nil, nil, err
	}
	purge := attachmentservice.NewAttachmentPurgeService(attachmentservice.PurgeDeps{DB: pool, Repo: repositories.AttachmentRepo, Ragx: clients.Ragx, Config: rt.cfg.Attachment, Log: rt.log, Now: time.Now})
	return runService, purge, nil
}

// runCallerFactory adapts the MCP run caller to the chat's consumer-declared factory interface.
type runCallerFactory struct{ factory *mcpclient.RunCallerFactory }

func (f runCallerFactory) NewRunCaller(ctx context.Context) chatservice.ExternalCaller {
	return f.factory.NewRunCaller(ctx)
}

// newExternalCallerFactory is the MCP side of a run: it reads the server row and its auth header through the registry
// on every dial, and logs each call through the shared call logger (`tool.call`, bounded metric labels).
func (rt *coreRuntime) newExternalCallerFactory(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, clients ClientContainer, repositories RepositoryContainer) chatservice.ExternalCallerFactory {
	oauth := rt.newMCPOAuthService(pool, redisClient, cipher, clients.MCPHTTP, repositories.MCPServerRepo, repositories.MCPOAuthRepo)
	registry := mcpservice.NewMCPServerService(repositories.MCPServerRepo, repositories.CustomToolRepo, repositories.AgentSourceRepo,
		vault.NewStore(cipher), postgres.NewTransactor(pool), audit.NewWriter(), rt.cfg.MCP.PrivateAllowlist, mcpservice.WithOAuthTokens(oauth))
	return runCallerFactory{factory: mcpclient.NewRunCallerFactory(clients.MCPDialer, registry, registry, registry, rt.cfg.Chat.ToolOutputMaxChars, clients.CallLog, rt.log,
		mcpclient.WithComposio(rt.newComposioService(pool, cipher, clients, repositories)), mcpclient.WithOAuthRenewal(oauth))}
}

// newMCPServices builds the MCP registry and its sync. The tool client reads the auth header (or the OAuth bearer)
// through the registry on every request, so a rotated secret or a new token applies at once.
// MCPClientServices are the services of the MCP servers an org registers for its Agents to call (core as a client).
type MCPClientServices struct {
	MCPServerService mcpservice.MCPServerService
	MCPSyncService   mcpservice.MCPSyncService
	MCPOAuthService  mcpservice.OAuthService
}

func (rt *coreRuntime) newMCPClientServices(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, clients ClientContainer, repositories RepositoryContainer) MCPClientServices {
	registry, sync, oauth := rt.newMCPServices(pool, redisClient, cipher, clients, repositories)
	return MCPClientServices{MCPServerService: registry, MCPSyncService: sync, MCPOAuthService: oauth}
}

func (rt *coreRuntime) newMCPServices(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, clients ClientContainer, repositories RepositoryContainer) (mcpservice.MCPServerService, mcpservice.MCPSyncService, mcpservice.OAuthService) {
	transactor := postgres.NewTransactor(pool)
	oauth := rt.newMCPOAuthService(pool, redisClient, cipher, clients.MCPHTTP, repositories.MCPServerRepo, repositories.MCPOAuthRepo)
	registry := mcpservice.NewMCPServerService(repositories.MCPServerRepo, repositories.CustomToolRepo, repositories.AgentSourceRepo,
		vault.NewStore(cipher), transactor, audit.NewWriter(), rt.cfg.MCP.PrivateAllowlist, mcpservice.WithOAuthTokens(oauth))
	toolClient := mcpclient.NewMCPToolClient(clients.MCPDialer, registry, rt.cfg.MCP.ToolTimeout, rt.log)
	sync := mcpservice.NewMCPSyncService(repositories.MCPServerRepo, repositories.CustomToolRepo, toolClient, transactor, audit.NewWriter(), time.Now,
		mcpservice.WithOAuthDiscovery(oauth))
	return registry, sync, oauth
}

// newChatServices builds the API side of the chat run: its store, the run service whose pre-run checks the API makes (the
// worker executes the loop) and the chat service the app, the widget and the MCP server share.
func (rt *coreRuntime) newChatServices(pool *pgxpool.Pool, redisClient *redis.Client, repositories RepositoryContainer, clients ClientContainer, agents agentservice.AgentService, resolve llmservice.ResolveService, ledger usageservice.LedgerService, budget budgetservice.BudgetService) (convservice.ChatStore, chatservice.RunService, chatservice.ChatService, error) {
	chatStore := convservice.NewChatStore(pool, repositories.ConversationRepo, repositories.MessageRepo, repositories.RunRepo, repositories.AgentRepo, repositories.ApprovalRepo, repositories.CustomToolRepo, rt.cfg.Chat.FinishTimeout, rt.log)
	runService, err := rt.newRunService(chatStore, agents, resolve, ledger, budget, clients, nil, nil, nil, nil, rt.newVisionDescriber(pool, repositories, clients, resolve, ledger), nil, nil) // the API only runs the pre-run checks
	if err != nil {
		return nil, nil, nil, err
	}
	return chatStore, runService, rt.newChatService(pool, redisClient, chatStore, runService, rt.newAttachmentResolver(pool, repositories, clients)), nil
}

// initServiceContainer also bootstraps the owner account, so startup fails before serving if it cannot.
// provisionPolicy uses CORE_RAGX_PROVISION_ATTEMPTS, not cfg.Retry.MaxAttempts: the config checks this budget against the request timeout.
func (rt *coreRuntime) provisionPolicy() retry.Policy {
	return retry.NewPolicy(config.RetryConfig{
		MaxAttempts: rt.cfg.Ragx.ProvisionAttempts, BaseDelay: rt.cfg.Retry.BaseDelay, MaxDelay: rt.cfg.Retry.MaxDelay,
	})
}

func (rt *coreRuntime) initServiceContainer(ctx context.Context, pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, clients ClientContainer, repositories RepositoryContainer) (ServiceContainer, error) {
	authService := authservice.NewAuthService(repositories.UserRepo, repositories.SessionRepo, pool, rt.cfg.Auth, time.Now)
	if err := authService.EnsureOwner(tenant.WithID(ctx, tenant.PlatformID)); err != nil {
		return ServiceContainer{}, err
	}
	modelCache := rt.newModelCacheService(pool, redisClient, repositories)
	providerService, resolveService := newModelServices(pool, cipher, clients, repositories, modelCache)
	organizationService := rt.newOrganizationService(pool, redisClient, clients, repositories)
	agentService := agentservice.NewAgentService(pool, repositories.AgentRepo, clients.Ragx, resolveService, rt.log)
	ledger, budgetService := newLedgerService(pool, repositories), rt.newBudgetService(pool, repositories)
	chatStore, runService, chatService, err := rt.newChatServices(pool, redisClient, repositories, clients, agentService, resolveService, ledger, budgetService)
	if err != nil {
		return ServiceContainer{}, err
	}
	agentMCP, err := rt.newAgentMCPServices(pool, redisClient, repositories, chatService, budgetService)
	if err != nil {
		return ServiceContainer{}, err
	}
	services := ServiceContainer{
		AgentService:      agentService,
		AgentMCPServices:  agentMCP,
		MCPClientServices: rt.newMCPClientServices(pool, redisClient, cipher, clients, repositories),
		WidgetServices:    rt.newWidgetServices(pool, redisClient, repositories, chatService, clients.Ragx, budgetService),
		ConversationService: convservice.NewConversationService(pool, repositories.ConversationRepo, repositories.MessageRepo, repositories.RunRepo,
			repositories.AgentRepo, clients.Ragx, rt.cfg.Conversation, membermiddleware.ContextPrincipalReader{}, rt.log),
		RetentionService:  convservice.NewRetentionService(pool, repositories.ConversationRepo, rt.cfg.Conversation, time.Now),
		AttachmentService: rt.newAttachmentService(pool, repositories, clients, agentService), Google: rt.newGoogleServices(pool, redisClient, cipher, clients.Ragx),
		ChatStore:         chatStore,
		RunService:        runService,
		ChatService:       chatService,
		SteerService:      chatservice.NewSteerService(chatStore, control.NewBus(redisClient), rt.cfg.Chat, rt.log),
		AuthService:       authService,
		ProviderService:   providerService,
		LLMModelService:   llmservice.NewLLMModelService(pool, repositories.LLMModelRepo, repositories.RoleRepo, modelCache),
		ModelSyncService:  llmservice.NewModelSyncService(pool, providerService, repositories.LLMModelRepo, clients.ModelCatalog, rt.cfg.ProviderMaxRemoteModels, modelCache),
		RoleService:       llmservice.NewRoleService(pool, repositories.LLMModelRepo, repositories.RoleRepo),
		ResolveService:    resolveService,
		ModelProbeService: llmservice.NewModelProbeService(resolveService, clients.ProbeRegistry, clients.CallLog, ledger, rt.cfg.LLM.ProbeTimeout, rt.log),
		OrgRoleService:    llmservice.NewOrgRoleService(pool, repositories.LLMModelRepo, repositories.RoleRepo),
		BudgetService:     budgetService,
		UsageService:      usageservice.NewUsageService(pool, repositories.UsageRepo, rt.cfg.Usage, time.Now),
		InspectorService:  inspectorservice.NewInspectorService(pool, repositories.RunRepo, repositories.ConversationRepo, repositories.UsageRepo, membermiddleware.ContextPrincipalReader{}, rt.cfg.PhoenixURL),
		CandidateService:  evalservice.NewCandidateService(pool, repositories.RunRepo, repositories.ConversationRepo, repositories.MessageRepo, repositories.CandidateRepo, rt.cfg.Eval.CandidateMaxRunes, time.Now),
		DeadLetterService: jobsservice.NewDeadLetterService(pool, platformjobs.NewDeadLetters(redisClient, rt.cfg.Jobs.DeadLetterScanLimit), clients.Ragx),
		ComposioService:   rt.newComposioService(pool, cipher, clients, repositories),

		OrganizationService: organizationService,
		AppProxyService:     proxyservice.NewAppProxyService(clients.Ragx),
	}
	rt.addOrgServices(&services, pool, repositories, clients)
	return services, nil
}

// addOrgServices wires the services that hang off the org: Custom Apps and the members.
func (rt *coreRuntime) addOrgServices(services *ServiceContainer, pool *pgxpool.Pool, repositories RepositoryContainer, clients ClientContainer) {
	rt.addCustomAppServices(services, pool, repositories, clients)
	services.MemberService = rt.newMemberService(pool, repositories)
	services.MembershipDirectory = newMembershipDirectory(pool)
}

func newMembershipDirectory(pool *pgxpool.Pool) memberservice.MembershipDirectory {
	return memberservice.NewMembershipDirectory(pool, memberrepository.NewMemberRepo)
}

// newMemberService wires the org member service. Its principal is the one RequireMember loaded for the request.
func (rt *coreRuntime) newMemberService(pool *pgxpool.Pool, repositories RepositoryContainer) memberservice.MemberService {
	return memberservice.NewMemberService(memberservice.MemberServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), NewRepo: memberrepository.NewMemberRepo, Users: repositories.UserRepo,
		Principals: membermiddleware.ContextPrincipalReader{}, Audit: audit.NewWriter(),
		Enqueue: platformjobs.EnqueueOutbox, Mail: rt.cfg.Mail, Members: rt.cfg.Members, Now: time.Now,
	})
}

// addCustomAppServices wires the Custom App service with the Agent tool-source pickers that read from it.
func (rt *coreRuntime) addCustomAppServices(services *ServiceContainer, pool *pgxpool.Pool, repositories RepositoryContainer, clients ClientContainer) {
	services.CustomAppService = rt.newCustomAppService(pool, repositories, clients)
	services.CollectionService = appservice.NewCollectionService(pool, apprepository.NewCollectionRepo(), services.CustomAppService)
	services.SourceOptionService = appservice.NewSourceOptionService(pool, apprepository.NewSourceOptionRepo())
}

type ControllerContainer struct {
	SourceOptionController *appcontroller.SourceOptionController
	CollectionController   *appcontroller.CollectionController
	AgentController        *agentcontroller.AgentController
	WidgetController       *widgetcontroller.WidgetController
	VisitorController      *widgetcontroller.VisitorController
	MCPKeyController       *mcpservercontroller.MCPKeyController
	// PublicWidgetController is nil unless CORE_WIDGET_ENABLED.
	PublicWidgetController *widgetcontroller.PublicWidgetController
	// PublicChatController is nil unless CORE_WIDGET_ENABLED.
	PublicChatController   *widgetcontroller.PublicChatController
	FrameController        *widgetcontroller.FrameController
	ChatController         *chatcontroller.ChatController
	SteerController        *chatcontroller.SteerController
	ConversationController *convcontroller.ConversationController
	AttachmentController   *attachmentcontroller.AttachmentController
	GoogleController       *googlecontroller.GoogleController
	KBSourceController     *googlecontroller.KBSourceController
	AuthController         *authcontroller.AuthController
	ProviderController     *llmcontroller.ProviderController
	LLMModelController     *llmcontroller.LLMModelController
	ModelProbeController   *llmcontroller.ModelProbeController
	RoleController         *llmcontroller.RoleController
	OrgRoleController      *llmcontroller.OrgRoleController
	BudgetController       *budgetcontroller.BudgetController
	UsageController        *usagecontroller.UsageController
	InspectorController    *inspectorcontroller.InspectorController
	CandidateController    *evalcontroller.CandidateController
	JobsController         *jobscontroller.JobsController
	CustomAppController    *appcontroller.AppController
	SigningKeyController   *appcontroller.SigningKeyController
	MCPServerController    *mcpcontroller.MCPServerController
	MCPOAuthController     *mcpcontroller.OAuthController
	ComposioController     *composiocontroller.ComposioController

	OrganizationController *orgcontroller.OrganizationController
	AppProxyController     *proxycontroller.AppProxyController
	MemberController       *membercontroller.MemberController
}

func (rt *coreRuntime) initControllerContainer(services ServiceContainer, clients ClientContainer, redisClient *redis.Client) (ControllerContainer, error) {
	proxyNetworks, err := parseTrustedProxyCIDRs(rt.cfg.Auth.TrustedProxyCIDRs)
	if err != nil {
		return ControllerContainer{}, err
	}
	maxBodyBytes := rt.cfg.HTTP.MaxBodyBytes
	listLimits := pagination.Limits{Default: rt.cfg.Pagination.DefaultLimit, Max: rt.cfg.Pagination.MaxLimit}
	publicWidget, publicChat := rt.newPublicWidgetControllers(services, proxyNetworks, maxBodyBytes)
	controllers := ControllerContainer{
		AgentController:        agentcontroller.NewAgentController(services.AgentService, maxBodyBytes, listLimits),
		WidgetController:       widgetcontroller.NewWidgetController(services.WidgetService, maxBodyBytes),
		VisitorController:      widgetcontroller.NewVisitorController(services.VisitorService, listLimits, pagination.Limits{Default: rt.cfg.Conversation.PageDefaultLimit, Max: rt.cfg.Conversation.PageMaxLimit}, pagination.Limits{Default: rt.cfg.Widget.ConversationsListLimit, Max: rt.cfg.Widget.ConversationsListLimit}),
		MCPKeyController:       rt.newMCPKeyController(services.MCPKeyService, listLimits, maxBodyBytes),
		PublicWidgetController: publicWidget,
		PublicChatController:   publicChat,
		ChatController:         chatcontroller.NewChatController(services.ChatService, rt.cfg.HTTP, maxBodyBytes),
		SteerController:        chatcontroller.NewSteerController(services.SteerService, maxBodyBytes),
		ConversationController: convcontroller.NewConversationController(services.ConversationService, rt.cfg.Conversation, maxBodyBytes),
		AttachmentController:   attachmentcontroller.NewAttachmentController(services.AttachmentService, listLimits, maxBodyBytes, rt.attachmentRecorder(), rt.cfg.Attachment.ImageCacheMaxAge),
		GoogleController:       googlecontroller.NewGoogleController(services.Google.Auth, rt.cfg.Google.ConnectedURL),
		KBSourceController:     googlecontroller.NewKBSourceController(services.Google.Sources, listLimits, maxBodyBytes),
		AuthController: authcontroller.NewAuthController(authcontroller.AuthControllerParams{
			AuthService:        services.AuthService,
			Limiter:            authlimiter.NewLoginLimiter(redisClient, rt.cfg.Auth, []byte(rt.cfg.Auth.LoginLimiterKey)),
			CookieSecure:       rt.cfg.Auth.CookieSecure,
			TrustedProxyHeader: rt.cfg.Auth.TrustedProxyHeader,
			TrustedProxyCIDRs:  proxyNetworks,
			Logger:             rt.log,
			Memberships:        services.MembershipDirectory,
		}),
		ProviderController:   llmcontroller.NewProviderController(services.ProviderService, services.ModelSyncService, maxBodyBytes, listLimits),
		LLMModelController:   llmcontroller.NewLLMModelController(services.LLMModelService, maxBodyBytes, listLimits),
		ModelProbeController: llmcontroller.NewModelProbeController(services.ModelProbeService),
		RoleController:       llmcontroller.NewRoleController(services.RoleService, maxBodyBytes),
		OrgRoleController:    llmcontroller.NewOrgRoleController(services.OrgRoleService, maxBodyBytes),
		BudgetController:     budgetcontroller.NewBudgetController(services.BudgetService, maxBodyBytes),
		UsageController:      usagecontroller.NewUsageController(services.UsageService, listLimits),
		InspectorController:  inspectorcontroller.NewInspectorController(services.InspectorService),
		CandidateController:  evalcontroller.NewCandidateController(services.CandidateService, rt.cfg.Conversation, maxBodyBytes),
		JobsController:       jobscontroller.NewJobsController(services.DeadLetterService, maxBodyBytes, pagination.Limits{Default: rt.cfg.Jobs.DeadLetterPageLimit, Max: rt.cfg.Jobs.DeadLetterPageLimit}),
		SigningKeyController: appcontroller.NewSigningKeyController(clients.Signer, rt.cfg.App.JWKSMaxAge),
		MCPServerController:  mcpcontroller.NewMCPServerController(services.MCPServerService, services.MCPSyncService, maxBodyBytes, listLimits, mcpcontroller.WithOAuth(services.MCPOAuthService)),
		MCPOAuthController:   mcpcontroller.NewOAuthController(services.MCPOAuthService),
		ComposioController:   composiocontroller.NewComposioController(services.ComposioService, maxBodyBytes, listLimits),

		OrganizationController: orgcontroller.NewOrganizationController(services.OrganizationService, maxBodyBytes, listLimits, rt.cfg.OrganizationDelete.Retention),
		AppProxyController:     proxycontroller.NewAppProxyController(services.AppProxyService, maxBodyBytes),
	}
	rt.initCustomAppControllers(&controllers, services, listLimits)
	controllers.MemberController = membercontroller.NewMemberController(services.MemberService, maxBodyBytes, listLimits)
	return controllers, nil
}

func (rt *coreRuntime) initCustomAppControllers(controllers *ControllerContainer, services ServiceContainer, limits pagination.Limits) {
	toolLimits := pagination.Limits{Default: rt.cfg.CustomApp.ToolCallsPageLimit, Max: rt.cfg.CustomApp.ToolCallsPageMax}
	controllers.SourceOptionController = appcontroller.NewSourceOptionController(services.SourceOptionService, limits)
	controllers.CollectionController = appcontroller.NewCollectionController(services.CollectionService, limits)
	controllers.CustomAppController = appcontroller.NewAppController(services.CustomAppService, rt.cfg.CustomApp.ManifestMaxBytes, limits, toolLimits)
}

// newPublicWidgetControllers builds the visitor-facing controllers; both are nil unless CORE_WIDGET_ENABLED.
func (rt *coreRuntime) newPublicWidgetControllers(services ServiceContainer, proxyNetworks []netip.Prefix, maxBodyBytes int64) (*widgetcontroller.PublicWidgetController, *widgetcontroller.PublicChatController) {
	if services.PublicWidgetService == nil {
		return nil, nil
	}
	clientIPs := httpx.NewClientIPResolver(rt.cfg.Auth.TrustedProxyHeader, proxyNetworks)
	return widgetcontroller.NewPublicWidgetController(services.PublicWidgetService, clientIPs, maxBodyBytes),
		widgetcontroller.NewPublicChatController(services.PublicChatService, clientIPs, rt.cfg.HTTP, maxBodyBytes)
}

// newWidgetService is the operator's widget registry. The Agent check reads the agent repository directly (no ragx KB
// lookup), like the Custom App service's.
func (rt *coreRuntime) newWidgetService(pool *pgxpool.Pool, repositories RepositoryContainer) widgetservice.WidgetService {
	return widgetservice.NewWidgetService(widgetservice.WidgetServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), Widgets: repositories.WidgetRepo,
		Agents: agentLookup{pool: pool, repo: repositories.AgentRepo}, Audit: audit.NewWriter(),
		Cfg: rt.cfg.Widget, Random: rand.Reader, Now: time.Now,
	})
}

// newMCPKeyService is the operator's MCP key registry. Like the widget registry it reads the agent repository
// directly for the existence check.
func (rt *coreRuntime) newMCPKeyService(pool *pgxpool.Pool, repositories RepositoryContainer) mcpserverservice.MCPKeyService {
	return mcpserverservice.NewMCPKeyService(mcpserverservice.MCPKeyServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), Keys: repositories.MCPKeyRepo,
		Agents: agentLookup{pool: pool, repo: repositories.AgentRepo}, Audit: audit.NewWriter(),
		Cfg: rt.cfg.MCPServer, Random: rand.Reader, Now: time.Now,
	})
}

func (rt *coreRuntime) newMCPKeyController(keys mcpserverservice.MCPKeyService, limits pagination.Limits, maxBodyBytes int64) *mcpservercontroller.MCPKeyController {
	return mcpservercontroller.NewMCPKeyController(keys, mcpservercontroller.KeyControllerParams{
		MaxBodyBytes: maxBodyBytes, Limits: limits, PublicOrigin: rt.cfg.MCPServer.PublicOrigin, Enabled: rt.cfg.MCPServer.Enabled,
	})
}

func (rt *coreRuntime) newVisitorService(pool *pgxpool.Pool, redisClient *redis.Client, repositories RepositoryContainer, previews widgetservice.SourcePreviewer) widgetservice.VisitorService {
	return widgetservice.NewVisitorService(widgetservice.VisitorServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), Widgets: repositories.WidgetRepo,
		Visitors: widgetrepository.NewVisitorRepo(), Audit: audit.NewWriter(), Stopper: control.NewBus(redisClient),
		Messages:      repositories.MessageRepo,
		Previews:      previews,
		ScanLimit:     rt.cfg.Conversation.PageMaxLimit,
		FinishTimeout: rt.cfg.Chat.FinishTimeout,
		HistoryLimit:  rt.cfg.Conversation.PageDefaultLimit,
	})
}

func (rt *coreRuntime) newWidgetServices(pool *pgxpool.Pool, redisClient *redis.Client, repositories RepositoryContainer, chat chatservice.ChatService, previews widgetservice.SourcePreviewer, budget budgetservice.BudgetService) WidgetServices {
	visitors := rt.newVisitorService(pool, redisClient, repositories, previews)
	return WidgetServices{
		WidgetService: rt.newWidgetService(pool, repositories), VisitorService: visitors,
		PublicWidgetService: rt.newPublicWidgetService(pool, redisClient, repositories, visitors),
		PublicChatService:   rt.newPublicChatService(pool, redisClient, repositories, chat, budget),
	}
}

// newPublicChatService is the visitor's chat: the same chat service as the app, behind identity and rate limits. Like
// the public registry it needs the widget secrets, so a disabled widget builds nothing.
func (rt *coreRuntime) newPublicChatService(pool *pgxpool.Pool, redisClient *redis.Client, repositories RepositoryContainer, chat chatservice.ChatService, budget budgetservice.BudgetService) widgetservice.PublicChatService {
	if !rt.cfg.Widget.Enabled {
		return nil
	}
	return widgetservice.NewPublicChatService(widgetservice.PublicChatParams{
		DB: pool, Widgets: repositories.WidgetRepo, Visitors: widgetrepository.NewVisitorRepo(), Chat: chat,
		Limiter: ratelimit.NewRedisLimiter(redisClient, widgetRedisKeyPrefix, []byte(rt.cfg.Widget.LimiterKey)),
		Budget: widgetservice.NewWidgetBudget(widgetservice.WidgetBudgetParams{
			DB: pool, Platform: budget, Widgets: repositories.WidgetRepo, Visitors: widgetrepository.NewVisitorRepo(),
			Gate: oncegate.New(redisClient, widgetRedisKeyPrefix), Audit: audit.NewWriter(), Metrics: rt.metrics, Log: rt.log, Now: time.Now,
		}),
		Metrics: rt.metrics, Cfg: rt.cfg.Widget,
	})
}

// widgetRedisKeyPrefix starts every public-widget limiter key in Redis.
const widgetRedisKeyPrefix = "thomas:widget"

// newPublicWidgetService is the visitor side of the widget. It needs the widget secrets, which config validation
// demands only when the widget is enabled, so a disabled widget builds nothing.
func (rt *coreRuntime) newPublicWidgetService(pool *pgxpool.Pool, redisClient *redis.Client, repositories RepositoryContainer, visitors widgetservice.VisitorService) widgetservice.PublicWidgetService {
	if !rt.cfg.Widget.Enabled {
		return nil
	}
	return widgetservice.NewPublicWidgetService(widgetservice.PublicWidgetServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), Widgets: repositories.WidgetRepo, Visitors: widgetrepository.NewVisitorRepo(),
		Agents:  agentLookup{pool: pool, repo: repositories.AgentRepo},
		Tokens:  widgetservice.NewVisitorTokens(rt.cfg.Widget, time.Now, uuid.NewString),
		Limiter: ratelimit.NewRedisLimiter(redisClient, widgetRedisKeyPrefix, []byte(rt.cfg.Widget.LimiterKey)),
		Eraser:  visitors, Metrics: rt.metrics, Cfg: rt.cfg.Widget, Random: rand.Reader, Now: time.Now, Log: rt.log,
	})
}

func (rt *coreRuntime) newModelCacheService(pool *pgxpool.Pool, redisClient *redis.Client, repositories RepositoryContainer) llmservice.ModelCacheService {
	if redisClient == nil {
		return nil
	}
	var recorder llmservice.ModelCacheRecorder
	if rt.metrics != nil {
		recorder = rt.metrics
	}
	return llmservice.NewModelCacheService(pool, repositories.LLMModelRepo, llmcache.NewModelCache(redisClient), rt.cfg.LLM.ModelCacheTTL, rt.cfg.Pagination.MaxLimit, rt.log, recorder)
}
