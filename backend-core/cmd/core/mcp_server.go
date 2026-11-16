package main

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/trace"

	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	mcpservercontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/controller"
	mcpservermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	mcpserverservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
)

const (
	channelMCP = "mcp"
	// mcpRedisKeyPrefix starts every MCP server limiter key in Redis.
	mcpRedisKeyPrefix = "thomas:mcp"
)

// AgentMCPServices are the services of the per-Agent MCP endpoint: the operator's key registry, which is always built, and
// the ask flow and bearer verification, which are nil unless CORE_MCP_SERVER_ENABLED because they need its limiter secret.
type AgentMCPServices struct {
	MCPKeyService  mcpserverservice.MCPKeyService
	MCPAskService  mcpserverservice.AskService
	MCPAuthService mcpserverservice.MCPAuthService
	MCPAgentReader mcpserverservice.AgentReader
}

// registerMCPListenerRoutes mounts the one MCP route. The listener has its own engine with no session, CSRF or /api/v1
// route, like the widget's, so an operator cookie that reaches this host opens nothing. The route sits outside the
// request-duration limit because a call lasts as long as its run.
func registerMCPListenerRoutes(engine *gin.Engine, handler http.Handler, tracer trace.Tracer) {
	endpoint := engine.Group("", httpx.TraceRequests(tracer), httpx.TraceAttribute(attrChannel, channelMCP))
	endpoint.Any(mcpservermodel.EndpointRoute, mcpservercontroller.ServeMCP(handler))
}

// mcpEngine builds the MCP listener's engine, or nil when the MCP server is off. It shares the main listener's request
// id, access log, metrics and recovery middleware.
func (rt *coreRuntime) mcpEngine(services ServiceContainer) *gin.Engine {
	if !rt.cfg.MCPServer.Enabled {
		return nil
	}
	engine := rt.mcpRouter()
	handler := mcpservercontroller.NewMCPToolHandler(mcpservercontroller.MCPToolHandlerParams{
		Ask: services.MCPAskService, Agents: services.MCPAgentReader, Verifier: services.MCPAuthService, Log: rt.log, Metrics: rt.metrics,
		Version: mcpx.CoreVersion(), QuestionMaxRunes: rt.cfg.Chat.MessageMaxRunes,
	})
	registerMCPListenerRoutes(engine, handler, rt.tracer())
	return engine
}

// mcpRouter is the MCP listener's bare router: outside clients never choose a request id.
func (rt *coreRuntime) mcpRouter() *gin.Engine {
	return httpx.NewUntrustedRouter(httpx.NewSlogErrorLogger(rt.log), httpx.LogAccess(rt.log), httpx.RecordMetrics(rt.metrics))
}

// newAgentMCPServices wires bearer verification, the per-call limits and the ask flow over the chat service the app and
// the widget share. It builds nothing when the MCP server is off.
func (rt *coreRuntime) newAgentMCPServices(pool *pgxpool.Pool, redisClient *redis.Client, repositories RepositoryContainer, chat chatservice.ChatService, budget budgetservice.BudgetService) (AgentMCPServices, error) {
	keys := rt.newMCPKeyService(pool, repositories)
	if !rt.cfg.MCPServer.Enabled {
		return AgentMCPServices{MCPKeyService: keys}, nil
	}
	proxyNetworks, err := parseTrustedProxyCIDRs(rt.cfg.Auth.TrustedProxyCIDRs)
	if err != nil {
		return AgentMCPServices{}, err
	}
	agents := agentLookup{pool: pool, repo: repositories.AgentRepo}
	limiter := ratelimit.NewRedisLimiter(redisClient, mcpRedisKeyPrefix, []byte(rt.cfg.MCPServer.LimiterKey))
	auth := mcpserverservice.NewMCPAuthService(mcpserverservice.MCPAuthServiceParams{
		DB: pool, Keys: repositories.MCPKeyRepo, Agents: agents, Failures: limiter,
		ClientIP: httpx.NewClientIPResolver(rt.cfg.Auth.TrustedProxyHeader, proxyNetworks).Resolve,
		Cfg:      rt.cfg.MCPServer, Log: rt.log, Now: time.Now,
	})
	limits := mcpserverservice.NewLimits(mcpserverservice.LimitsParams{
		DB: pool, Limiter: limiter, Usage: repositories.MCPKeyRepo, Budget: budget, Cfg: rt.cfg.MCPServer, Now: time.Now,
	})
	ask := mcpserverservice.NewAskService(mcpserverservice.AskServiceParams{
		Runner: chat, Limits: limits, MessageMaxRunes: rt.cfg.Chat.MessageMaxRunes, Cfg: rt.cfg.MCPServer,
	})
	return AgentMCPServices{MCPKeyService: keys, MCPAskService: ask, MCPAuthService: auth, MCPAgentReader: agents}, nil
}

// toolLimiterKey is the HMAC key of the per-caller tool-quota identities. The widget's key is used when it is set and
// the MCP server's otherwise, so a stack with only the MCP server on still meters its keys' tool calls.
func (rt *coreRuntime) toolLimiterKey() string {
	if rt.cfg.Widget.LimiterKey != "" {
		return rt.cfg.Widget.LimiterKey
	}
	return rt.cfg.MCPServer.LimiterKey
}

// newToolLimiter is the worker's per-(caller, tool) hourly limiter for the public channels; nil when neither the widget
// nor the MCP server is on, or without Redis.
func (rt *coreRuntime) newToolLimiter(redisClient *redis.Client) ratelimit.Limiter {
	if redisClient == nil || (!rt.cfg.Widget.Enabled && !rt.cfg.MCPServer.Enabled) || rt.toolLimiterKey() == "" {
		return nil
	}
	return ratelimit.NewRedisLimiter(redisClient, widgetRedisKeyPrefix, []byte(rt.toolLimiterKey()))
}
