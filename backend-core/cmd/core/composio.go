package main

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

// newComposioService is the org's Composio connection for the API (settings, refresh) and for the worker (the run's MCP
// endpoint, R12). The meta tools are listed through the shared MCP dialer, so they get the MCP guard and metrics too.
func (rt *coreRuntime) newComposioService(pool *pgxpool.Pool, cipher *vault.Cipher, clients ClientContainer, repositories RepositoryContainer) composioservice.ComposioService {
	return composioservice.NewComposioService(repositories.ComposioRepo, repositories.CustomToolRepo, rt.cfg.Composio.APIKey, clients.Composio,
		postgres.NewTransactor(pool), audit.NewWriter(), rt.cfg.Composio.MaxToolkits, rt.log,
		composioservice.WithSync(repositories.CustomToolRepo, composioclient.NewToolLister(clients.MCPDialer), time.Now),
		composioservice.WithConnectLinks(rt.cfg.Composio.ConnectHosts, rt.cfg.Composio.ConnectLinkTTL),
		composioservice.WithCatalog(rt.cfg.Composio.CatalogTTL, rt.cfg.Composio.CatalogCacheEntries, rt.cfg.Composio.CallbackURL))
}
