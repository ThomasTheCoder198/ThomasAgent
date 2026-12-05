package main

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const (
	postgresDependency   = "postgres"
	redisDependency      = "redis"
	coreListeningMessage = "core listening"
)

func (rt *coreRuntime) serveHTTP(ctx context.Context) error {
	cipher, err := vault.NewCipher(rt.cfg.Vault.KeyID, rt.cfg.Vault.MasterKey)
	if err != nil {
		return fmt.Errorf("CORE_VAULT_MASTER_KEY: %w", err)
	}
	signingKey, err := apptoken.LoadSigningKey(rt.cfg.App, os.ReadFile)
	if err != nil {
		return fmt.Errorf("CORE_APP_SIGNING_KEY: %w", err)
	}
	pool, err := rt.openPostgres(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	redisClient, err := rt.openRedis(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = redisClient.Close() }()
	probeClient := newProbeClient(redisClient)
	defer func() { _ = probeClient.Close() }()
	clients, err := rt.initClientContainer(signingKey)
	if err != nil {
		return err
	}
	repositories := rt.initRepositoryContainer(pool)
	services, err := rt.initServiceContainer(ctx, pool, redisClient, cipher, clients, repositories)
	if err != nil {
		return err
	}
	controllers, err := rt.initControllerContainer(services, clients, redisClient)
	if err != nil {
		return err
	}
	gin.SetMode(gin.ReleaseMode)
	engine := httpx.NewRouter(httpx.NewSlogErrorLogger(rt.log), httpx.LogAccess(rt.log), httpx.RecordMetrics(rt.metrics))
	registerRoutes(engine, controllers, rt.routeMiddlewares(services, rt.readinessChecks(pool, probeClient)))
	widgetEngine, mcpEngine := rt.widgetEngine(controllers, services), rt.mcpEngine(services)
	go rt.serveMetrics(ctx)
	return rt.serveListeners(ctx, engine,
		publicListener{addr: rt.cfg.Widget.ListenAddr, engine: widgetEngine},
		publicListener{addr: rt.cfg.MCPServer.ListenAddr, engine: mcpEngine})
}

// routeMiddlewares gathers what registerRoutes needs: the session, the org and membership lookups, and the label
// registry that records every route's permission label (its log line is the boundary log of a refusal).
func (rt *coreRuntime) routeMiddlewares(services ServiceContainer, health map[string]httpx.ReadinessDependency) middlewares {
	return middlewares{
		authService:      services.AuthService,
		cookieSecure:     rt.cfg.Auth.CookieSecure,
		health:           health,
		requestTimeout:   rt.cfg.HTTP.RequestTimeout,
		readinessTimeout: rt.cfg.ReadinessTimeout,
		organizations:    services.OrganizationService,
		members:          services.MembershipDirectory,
		labels:           membermiddleware.NewLabelRegistry(rt.log),
		tracer:           rt.tracer(),
	}
}

func parseTrustedProxyCIDRs(cidrs []string) ([]netip.Prefix, error) {
	networks := make([]netip.Prefix, 0, len(cidrs))
	for _, cidr := range cidrs {
		network, err := netip.ParsePrefix(cidr)
		if err != nil {
			return nil, fmt.Errorf("CORE_AUTH_TRUSTED_PROXY_CIDRS: %w", err)
		}
		networks = append(networks, network)
	}
	return networks, nil
}

func (rt *coreRuntime) listenAndServe(ctx context.Context, addr string, handler http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: rt.cfg.ReadHeaderTimeout,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	rt.log.InfoContext(ctx, coreListeningMessage, logging.FieldAddr, addr)
	select {
	case err := <-errCh:
		if stderrors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), rt.cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
		return nil
	}
}

func (rt *coreRuntime) readinessChecks(pool *pgxpool.Pool, redisClient *redis.Client) map[string]httpx.ReadinessDependency {
	return map[string]httpx.ReadinessDependency{
		postgresDependency: pool,
		redisDependency:    redisx.ReadinessProbe{Client: redisClient},
	}
}
