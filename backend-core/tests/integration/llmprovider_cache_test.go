package integration

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmcache "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/cache"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	llmrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	llmservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

func TestLLMProviderCacheLifecycle(t *testing.T) {
	pool, redis := pgtest.Start(t), redistest.Start(t)
	ctx := platformContext(t.Context())
	providers := llmrepository.NewProviderRepo()
	models := llmrepository.NewLLMModelRepo(providers)
	roles := llmrepository.NewRoleRepo()
	storage := llmcache.NewModelCache(redis)
	var logs bytes.Buffer
	log, err := logging.NewLogger(&logs, "debug", "test", "test", nil)
	require.NoError(t, err)
	cached := llmservice.NewModelCacheService(pool, models, storage, time.Hour, 2, log, nil)
	cipher, err := vault.NewCipher("test", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	require.NoError(t, err)
	catalog := &fakeCatalog{models: []llmmodel.RemoteModel{{ModelRef: "remote", DisplayName: "A", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat}}}}
	providerService := llmservice.NewProviderService(pool, vault.NewStore(cipher), providers, catalog, cached)
	modelService := llmservice.NewLLMModelService(pool, models, roles, cached)
	syncService := llmservice.NewModelSyncService(pool, providerService, models, catalog, config.DefaultProviderMaxRemoteModels, cached)
	provider, err := providerService.CreateProvider(ctx, llmmodel.ProviderInput{Kind: llmmodel.KindOpenRouter, Name: "cached"})
	require.NoError(t, err)
	key := llmcache.ModelKeyPrefix + provider.ID.String() + ":current"
	// Test proves connectivity but neither persists models nor touches Redis.
	_, err = providerService.TestProvider(ctx, provider.ID)
	require.NoError(t, err)
	require.Zero(t, redis.Exists(ctx, key).Val())
	page, err := modelService.ListModels(ctx, &provider.ID, nil, "", pagination.Params{Limit: 1})
	require.NoError(t, err)
	require.Empty(t, page.Items)
	emptyVersion := redis.Get(ctx, key).Val()
	result, err := syncService.SyncModels(ctx, provider.ID)
	require.NoError(t, err)
	require.Equal(t, 1, result.Added)
	syncedVersion := redis.Get(ctx, key).Val()
	require.NotEqual(t, emptyVersion, syncedVersion)
	require.Zero(t, redis.Exists(ctx, emptyVersion).Val())
	rows, _, err := storage.Load(ctx, provider.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	remoteID := rows[0].ID
	// Capability edits invalidate; a later sync must retain the operator's choice.
	_, err = modelService.UpdateCapabilities(ctx, remoteID, []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools})
	require.NoError(t, err)
	require.Zero(t, redis.Exists(ctx, syncedVersion).Val())
	_, err = syncService.SyncModels(ctx, provider.ID)
	require.NoError(t, err)
	rows, _, err = storage.Load(ctx, provider.ID)
	require.NoError(t, err)
	require.True(t, rows[0].CapabilitiesEdited)
	require.Contains(t, rows[0].Capabilities, llmmodel.CapabilityTools)
	// Manual models retain their UUID and remain in a refreshed selectable snapshot.
	manual, err := modelService.CreateModel(ctx, llmmodel.LLMModelInput{ProviderID: provider.ID, ModelRef: "manual", DisplayName: "B%_", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat}})
	require.NoError(t, err)
	page, err = modelService.ListModels(ctx, &provider.ID, nil, "", pagination.Params{Limit: 1})
	require.NoError(t, err)
	require.Equal(t, remoteID, page.Items[0].ID)
	require.NotEmpty(t, page.NextCursor)
	page, err = modelService.ListModels(ctx, &provider.ID, nil, "", pagination.Params{Limit: 1, Cursor: page.NextCursor})
	require.NoError(t, err)
	require.Equal(t, manual.ID, page.Items[0].ID)
	require.Equal(t, llmmodel.ModelSourceManual, page.Items[0].Source)
	require.Empty(t, page.NextCursor)
	_, err = syncService.SyncModels(ctx, provider.ID)
	require.NoError(t, err)
	rows, old, err := storage.Load(ctx, provider.ID)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	// Expiry refills only persisted rows even when upstream is unavailable.
	require.NoError(t, redis.Del(ctx, old, key).Err())
	catalog.err = errors.ErrProviderUnavailable
	page, err = modelService.ListModels(ctx, &provider.ID, nil, "%_", pagination.Params{Limit: 1})
	require.NoError(t, err)
	require.Equal(t, manual.ID, page.Items[0].ID)
	require.NoError(t, modelService.DeleteModel(ctx, manual.ID))
	page, err = modelService.ListModels(ctx, &provider.ID, nil, "", pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	beforeDisable := redis.Get(ctx, key).Val()
	disabled := false
	_, err = providerService.UpdateProvider(ctx, provider.ID, llmmodel.ProviderInput{Enabled: &disabled})
	require.NoError(t, err)
	require.Zero(t, redis.Exists(ctx, beforeDisable).Val())
	// The actual HTTP route retains the same page envelope on a cache miss and a Redis failure.
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(log), httpx.LogAccess(log))
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(platformContext(c.Request.Context()))
		c.Next()
	})
	mountProvidersForTest(router, llmServices{providers: providerService, models: modelService, modelSync: syncService}, testMaxBodyBytes)
	response := send(router, http.MethodGet, "/api/v1/models?providerId="+provider.ID.String()+"&limit=1", "", nil)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), remoteID.String())
	require.Contains(t, response.Body.String(), `"limit":1`)
	// A rejected sync leaves the existing selectable snapshot untouched.
	beforeFailure := redis.Get(ctx, key).Val()
	_, err = syncService.SyncModels(ctx, provider.ID)
	require.Error(t, err)
	require.Equal(t, beforeFailure, redis.Get(ctx, key).Val())
	other, err := providerService.CreateProvider(ctx, llmmodel.ProviderInput{Kind: llmmodel.KindOpenRouter, Name: "delete-cache"})
	require.NoError(t, err)
	_, err = modelService.ListModels(ctx, &other.ID, nil, "", pagination.Params{Limit: 1})
	require.NoError(t, err)
	otherKey := llmcache.ModelKeyPrefix + other.ID.String() + ":current"
	otherVersion := redis.Get(ctx, otherKey).Val()
	require.NoError(t, providerService.DeleteProvider(ctx, other.ID))
	require.Zero(t, redis.Exists(ctx, otherVersion).Val())
	otherRows, _, err := storage.Load(ctx, other.ID)
	require.NoError(t, err)
	require.Nil(t, otherRows)
	require.NoError(t, redis.Close())
	response = send(router, http.MethodGet, "/api/v1/models?providerId="+provider.ID.String()+"&limit=1", "", nil)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), remoteID.String())
}
