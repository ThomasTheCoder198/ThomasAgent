package main

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

// newMCPOAuthService builds OAuth discovery over the guarded MCP client and the service that stores what it learns.
// `core serve` (test and refresh clicks) and `core worker` (the periodic refresh) share it.
func (rt *coreRuntime) newMCPOAuthService(pool *pgxpool.Pool, cipher *vault.Cipher, httpClient *http.Client, servers mcprepository.ServerRepo,
	clients mcprepository.OAuthClientRepo) mcpservice.OAuthService {
	discovery := mcpclient.NewOAuthDiscovery(httpClient, rt.cfg.MCP.MaxResponseBytes, rt.cfg.MCP.ToolTimeout, rt.log)
	return mcpservice.NewOAuthService(servers, clients, discovery, vault.NewStore(cipher), postgres.NewTransactor(pool), audit.NewWriter(), rt.cfg.MCP.OAuthRedirectURL)
}
