package main

import (
	"crypto/ed25519"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	googleservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/periodic"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

// newGoogleSyncService is the worker's periodic re-sync. It builds its own ragx caller: the worker's run service keeps its
// clients to itself, and the import needs only the signer.
func (rt *coreRuntime) newGoogleSyncService(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, signingKey ed25519.PrivateKey) (googleservice.SyncService, error) {
	var recorder outbound.Recorder
	var llmRecorder calllog.LLMRecorder
	if rt.metrics != nil {
		recorder, llmRecorder = rt.metrics, rt.metrics
	}
	signer := apptoken.NewAppTokenSigner(signingKey, rt.cfg.App, time.Now, uuid.NewString)
	importer, err := ragx.NewRagxCaller(rt.cfg.Ragx, signer, recorder, rt.log, calllog.New(rt.log, llmRecorder, rt.cfg.LLMLog))
	if err != nil {
		return nil, fmt.Errorf("ragx client: %w", err)
	}
	httpClient := rt.newGoogleHTTPClient()
	auth := rt.newGoogleAuthService(pool, redisClient, cipher, httpClient)
	return googleservice.NewSyncService(rt.newGoogleSourceDeps(pool, redisClient, auth, httpClient, importer)), nil
}

// googleSyncJob re-imports the Drive files that changed (M5 R11). Its deadline is its own (CORE_GOOGLE_SYNC_TIMEOUT): each
// source is a Drive read and possibly a ragx import.
func (rt *coreRuntime) googleSyncJob(service googleservice.SyncService) periodic.Job {
	return periodic.Job{Name: googleservice.SyncJobName, Interval: rt.cfg.Google.SyncInterval, Timeout: rt.cfg.Google.SyncTimeout, Run: service.SyncDue}
}

// newWorkerGoogleSync is nil while Google is not configured: the sync job is then not registered at all, so a worker
// without an OAuth client schedules nothing and logs nothing about Google.
func (rt *coreRuntime) newWorkerGoogleSync(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher, signingKey ed25519.PrivateKey) (googleservice.SyncService, error) {
	if !rt.cfg.Google.Configured() {
		return nil, nil
	}
	return rt.newGoogleSyncService(pool, redisClient, cipher, signingKey)
}
