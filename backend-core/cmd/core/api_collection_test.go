package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"

	customappdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

func TestAPI_GeneratedPostmanCollection(t *testing.T) {
	pool := pgtest.Start(t)
	redisContainer, err := tcredis.Run(t.Context(), "redis:8.10.2")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, redisContainer.Terminate(context.Background())) })
	redisURL, err := redisContainer.ConnectionString(t.Context())
	require.NoError(t, err)
	setIdentityEnv(t)
	t.Setenv("CORE_DATABASE_URL", pool.Config().ConnConfig.ConnString())
	t.Setenv("CORE_REDIS_URL", redisURL)
	t.Setenv("CORE_AUTH_OWNER_EMAIL", "api-test@example.com")
	t.Setenv("CORE_AUTH_OWNER_PASSWORD", "fixture-password-collection")
	t.Setenv("CORE_AUTH_LOGIN_LIMITER_KEY", "fixture-api-login-limiter-key-with-at-least-32-characters")
	t.Setenv("CORE_RAGX_URL", newCollectionRagx(t).URL)
	cfg, err := config.Load()
	require.NoError(t, err)
	app := &coreRuntime{
		cfg:     cfg,
		log:     slog.New(slog.NewJSONHandler(io.Discard, nil)),
		metrics: metrics.New(cfg.Metrics.HTTPBuckets, cfg.Metrics.LLMBuckets),
	}
	redisClient, err := app.openRedis(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	cipher, err := vault.NewCipher(cfg.Vault.KeyID, cfg.Vault.MasterKey)
	require.NoError(t, err)
	signingKey, err := apptoken.LoadSigningKey(cfg.App, os.ReadFile)
	require.NoError(t, err)
	clients, err := app.initClientContainer(signingKey)
	require.NoError(t, err)
	services, err := app.initServiceContainer(t.Context(), pool, redisClient, cipher, clients, app.initRepositoryContainer(pool))
	require.NoError(t, err)
	controllers, err := app.initControllerContainer(services, clients, redisClient)
	require.NoError(t, err)
	gin.SetMode(gin.ReleaseMode)
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(app.log))
	registerRoutes(router, controllers, middlewares{authService: services.AuthService, cookieSecure: cfg.Auth.CookieSecure, health: app.readinessChecks(pool, redisClient), requestTimeout: cfg.HTTP.RequestTimeout, readinessTimeout: cfg.ReadinessTimeout, organizations: services.OrganizationService, members: services.MembershipDirectory})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	checkSigningKeyRoutes(t, server.URL, cfg)
	runCollection(t, server.URL)
}

// The generated runner excludes Custom Apps, so these routes need explicit checks with the real session service.
func checkSigningKeyRoutes(t *testing.T, baseURL string, cfg config.Config) {
	t.Helper()
	client := &http.Client{Timeout: time.Second * 5}
	get := func(path string, status int, body any) {
		t.Helper()
		response, err := client.Get(baseURL + path)
		require.NoError(t, err)
		defer response.Body.Close()
		require.Equal(t, status, response.StatusCode)
		if body != nil {
			require.NoError(t, json.NewDecoder(response.Body).Decode(body))
		}
	}
	var jwks customappdto.JWKS
	get("/.well-known/jwks.json", http.StatusOK, &jwks)
	require.NotEmpty(t, jwks.Keys)
	require.Equal(t, cfg.App.SigningKeyID, jwks.Keys[0].Kid)
	get("/api/v1/apps/signing-keys", http.StatusUnauthorized, nil)

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	client.Jar = jar
	body, err := json.Marshal(map[string]string{"email": cfg.Auth.OwnerEmail, "password": cfg.Auth.OwnerPassword})
	require.NoError(t, err)
	response, err := client.Post(baseURL+"/api/v1/auth/login", "application/json", strings.NewReader(string(body)))
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusOK, response.StatusCode)
	var listed struct {
		Data customappdto.SigningKeysResponse `json:"data"`
	}
	get("/api/v1/apps/signing-keys", http.StatusOK, &listed)
	require.Equal(t, "/.well-known/jwks.json", listed.Data.JWKSPath)
	require.Len(t, listed.Data.Keys, len(jwks.Keys))
	require.True(t, listed.Data.Keys[0].Current)
	for index, key := range listed.Data.Keys {
		require.Equal(t, jwks.Keys[index].Kid, key.Kid)
		decoded, err := base64.StdEncoding.DecodeString(key.PublicKey)
		require.NoError(t, err)
		require.Equal(t, jwks.Keys[index].X, base64.RawURLEncoding.EncodeToString(decoded))
	}
}

const (
	collectionOrgPrefix  = "/v1/orgs/"
	collectionKBPrefix   = "/v1/knowledge-bases/"
	collectionJobsPrefix = "/v1/jobs/"
	collectionKBID       = "8f14e45f-ceea-467a-9af2-7a1b2c3d4e5f"
)

// newCollectionRagx answers the ragx calls the collection needs: provisioning an org (so it ends ready and its
// org-scoped requests, the Agents folder among them, pass RequireOrg), reading the default KB, and the Jobs folder's
// dead letter list and ingest summary (both empty). It does not verify App tokens; the integration suite's fake ragx does.
func newCollectionRagx(t *testing.T) *httptest.Server {
	t.Helper()
	reply := func(w http.ResponseWriter, r *http.Request, data map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": map[string]any{"requestId": r.Header.Get("X-Request-Id")}})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT "+collectionOrgPrefix+"{orgId}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name            string `json:"name"`
			ExternalParsing bool   `json:"externalParsing"`
			SettingsVersion int64  `json:"settingsVersion"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		reply(w, r, map[string]any{"orgId": r.PathValue("orgId"), "name": body.Name, "externalParsing": body.ExternalParsing,
			"settingsVersion": body.SettingsVersion, "defaultKbId": collectionKBID, "createdAt": time.Now().UTC().Format(time.RFC3339)})
	})
	mux.HandleFunc("GET "+collectionKBPrefix+"{kbId}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("kbId") != collectionKBID {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "KB_NOT_FOUND"},
				"meta": map[string]any{"requestId": r.Header.Get("X-Request-Id")}})
			return
		}
		reply(w, r, map[string]any{"id": r.PathValue("kbId"), "name": "Mặc định", "isDefault": true, "embeddingModel": "m", "embeddingDims": 1536,
			"fileCount": 0, "createdAt": "2026-10-10T00:00:00Z", "updatedAt": "2026-10-10T00:00:00Z"})
	})
	mux.HandleFunc("GET "+collectionJobsPrefix+"dead-letters", func(w http.ResponseWriter, r *http.Request) { reply(w, r, nil) })
	mux.HandleFunc("GET "+collectionJobsPrefix+"ingest-summary", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, map[string]any{"byStatus": map[string]any{}, "oldestPendingAt": nil})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func TestCollectionRagxRejectsUnknownKB(t *testing.T) {
	server := newCollectionRagx(t)
	response, err := http.Get(server.URL + collectionKBPrefix + uuid.NewString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	require.Equal(t, http.StatusNotFound, response.StatusCode)
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
	require.Equal(t, "KB_NOT_FOUND", body.Error.Code)
}

func runCollection(t *testing.T, baseURL string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	nodePath, err := exec.LookPath("node")
	require.NoError(t, err)
	command := exec.CommandContext(ctx, nodePath, "postman/run.mjs")
	command.Dir = "../../../contracts"
	command.Env = append(os.Environ(), "CORE_API_TEST_BASE_URL="+baseURL)
	output, err := command.CombinedOutput()
	t.Log(string(output))
	require.NoError(t, err, "generated collection must pass against an isolated real API")
}
