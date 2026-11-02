package main

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

// newMCPOAuthService builds OAuth over the guarded MCP client: discovery, the authorization flow and the token store.
// `core serve` (clicks, the callback) and `core worker` (the periodic refresh, which sends the bearer) share it.
func (rt *coreRuntime) newMCPOAuthService(pool *pgxpool.Pool, cipher *vault.Cipher, httpClient *http.Client, servers mcprepository.ServerRepo,
	clients mcprepository.OAuthClientRepo) mcpservice.OAuthService {
	discovery := mcpclient.NewOAuthDiscovery(httpClient, rt.cfg.MCP.MaxResponseBytes, rt.cfg.MCP.ToolTimeout, rt.log)
	flow := mcpservice.OAuthFlow{States: mcprepository.NewOAuthStateRepo(), Tokens: mcprepository.NewOAuthTokenRepo(),
		Exchanger: mcpclient.NewOAuthTokenClient(httpClient, rt.cfg.MCP.ToolTimeout, rt.log), StateTTL: rt.cfg.MCP.OAuthStateTTL, Now: time.Now}
	return mcpservice.NewOAuthService(servers, clients, discovery, vault.NewStore(cipher), postgres.NewTransactor(pool), audit.NewWriter(),
		rt.cfg.MCP.OAuthRedirectURL, mcpservice.WithAuthorizationFlow(flow))
}
