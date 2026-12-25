package main

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	attachmentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	googleservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	approvalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/repository"
	approvalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/service"
	authrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/repository"
	authservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/control"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/runstream"
	chatworker "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	apprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/periodic"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
	widgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
	widgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	// workerLoopCount is the number of background loops serveWorker starts next to the probe server: the outbox
	// relay, the periodic jobs and the chat.runs, organization-delete and invite-email consumers (the last only with SMTP).
	workerLoopCount = 5
	// chatRunsGroup is the consumer group every worker replica joins on chat.runs.
	chatRunsGroup = "chat-run-workers"
	// chatConsumerDependency is the readiness check that the chat.runs group exists.
	chatConsumerDependency = "chat_runs_group"
	// chatBatchSize is one entry per poll: a poller runs its batch serially, and a run lasts minutes.
	chatBatchSize = 1
	// ownerSuffixLength shortens a uuid into a per-process suffix for the lease owner and consumer name.
	ownerSuffixLength = 8
)

// workerOwner names this process in lease_owner, logs and as its consumer name; it is unique per process.
func workerOwner() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	return fmt.Sprintf("%s-%d-%s", host, os.Getpid(), uuid.NewString()[:ownerSuffixLength])
}

// chatRunConsumer wires the chat.runs consumer to the run handler; the executor is the run loop (chat/service).
func (rt *coreRuntime) chatRunConsumer(pool *pgxpool.Pool, redisClient *redis.Client, executor chatworker.Executor) (*platformjobs.Consumer, *chatworker.Handler) {
	owner := workerOwner()
	store := rt.newChatStore(pool)
	handler := &chatworker.Handler{
		Store: store, Control: control.NewBus(redisClient),
		Stream:   runstream.NewWriter(redisClient, rt.cfg.Chat.FinishTimeout, rt.cfg.Chat.RunStreamGrace),
		Executor: executor,
		Cfg:      rt.cfg.Chat, Log: rt.log, Owner: owner,
	}
	consumer := &platformjobs.Consumer{
		Redis: redisClient, Stream: convmodel.StreamChatRuns, GroupName: chatRunsGroup, ConsumerName: owner,
		MaxDeliveries: rt.cfg.Stream.MaxDeliveries, VisibilityTimeout: rt.cfg.Chat.JobVisibilityTimeout, BlockTimeout: rt.cfg.Stream.BlockTimeout,
		BatchSize: chatBatchSize, Concurrency: rt.cfg.Worker.ChatConcurrency, DrainTimeout: rt.cfg.Worker.DrainTimeout, Log: rt.log,
	}
	if rt.metrics != nil { // a nil *Metrics inside the interface would panic on the first call
		handler.Metrics = rt.metrics
		consumer.Metrics = rt.metrics
	}
	return consumer, handler
}

// newSerialConsumer is a consumer that takes one job at a time and retries only retryable failures.
func (rt *coreRuntime) newSerialConsumer(client *redis.Client, stream, group string) *platformjobs.Consumer {
	consumer := &platformjobs.Consumer{Redis: client, Stream: stream, GroupName: group,
		ConsumerName: workerOwner(), MaxDeliveries: rt.cfg.Stream.MaxDeliveries, VisibilityTimeout: rt.cfg.Stream.VisibilityTimeout,
		BlockTimeout: rt.cfg.Stream.BlockTimeout, BatchSize: 1, Concurrency: 1, DrainTimeout: rt.cfg.Worker.DrainTimeout, Log: rt.log}
	consumer.Retryable = retry.IsRetryable
	if rt.metrics != nil { // a nil *Metrics inside the interface would panic on the first call
		consumer.Metrics = rt.metrics
	}
	return consumer
}

func (rt *coreRuntime) workerConsumers(ctx context.Context, pool *pgxpool.Pool, redisClient *redis.Client, executor chatworker.Executor) (*platformjobs.Consumer, *chatworker.Handler, *platformjobs.Consumer, platformjobs.Handler, error) {
	chatConsumer, chatHandler := rt.chatRunConsumer(pool, redisClient, executor)
	if err := chatConsumer.EnsureGroup(ctx); err != nil {
		return nil, nil, nil, nil, err
	}
	deleteConsumer, deleteHandler, err := rt.organizationDeleteConsumer(pool, redisClient)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if err := deleteConsumer.EnsureGroup(ctx); err != nil {
		return nil, nil, nil, nil, err
	}
	return chatConsumer, chatHandler, deleteConsumer, deleteHandler, nil
}

func (rt *coreRuntime) workerJobs(pool *pgxpool.Pool, refresh *mcpservice.MCPRefreshJob, attachments attachmentservice.AttachmentPurgeService, googleSync googleservice.SyncService) []periodic.Job {
	auth := authservice.NewAuthService(authrepository.NewUserRepo(pool), authrepository.NewSessionRepo(pool, rt.cfg.Auth.SessionTouchInterval), pool, rt.cfg.Auth, time.Now)
	retention := convservice.NewRetentionService(pool, convrepository.NewConversationRepo(), rt.cfg.Conversation, time.Now)
	approvals := approvalservice.NewApprovalService(approvalrepository.NewApprovalRepo(), pool, rt.newChatStore(pool), rt.log)
	orgRetention := orgservice.NewRetentionService(pool, time.Now, rt.cfg.OrganizationDelete.BatchSize)
	auditRetention := audit.NewRetention(pool, rt.cfg.Audit, time.Now, rt.log)
	jobs := []periodic.Job{{Name: orgservice.OrganizationPurgeJob, Interval: rt.cfg.OrganizationDelete.Interval, Timeout: rt.cfg.OrganizationDelete.Timeout, Run: orgRetention.EnqueueDue}, rt.sessionPurgeJob(auth), rt.conversationPurgeJob(retention), rt.approvalSweepJob(approvals), {
		Name: audit.ToolCallPurgeJob, Interval: rt.cfg.Audit.RetentionInterval, Timeout: rt.cfg.Audit.RetentionTimeout, Run: auditRetention.PurgeToolCalls,
	}, {
		Name: mcpservice.MCPRefreshJobName, Interval: rt.cfg.MCP.RefreshInterval, Timeout: rt.cfg.MCP.RefreshInterval, Run: refresh.Run,
	}}
	if attachments != nil {
		jobs = append(jobs, rt.attachmentPurgeJob(attachments))
	}
	if googleSync != nil {
		jobs = append(jobs, rt.googleSyncJob(googleSync))
	}
	if rt.cfg.MCPServer.Enabled {
		jobs = append(jobs, rt.mcpPurgeJob(convservice.NewMCPRetentionService(pool, convrepository.NewConversationRepo(), rt.cfg.MCPServer, time.Now)))
	}
	if rt.cfg.Widget.Enabled {
		widgetRetention := widgetservice.NewRetentionService(pool, postgres.NewTransactor(pool), widgetrepository.NewRetentionRepo(), rt.cfg.Widget, time.Now, rt.log)
		jobs = append(jobs, rt.widgetPurgeJob(widgetRetention))
	}
	return jobs
}

func (rt *coreRuntime) newMCPRefreshJob(pool *pgxpool.Pool, redisClient *redis.Client, cipher *vault.Cipher) (*mcpservice.MCPRefreshJob, error) {
	mcpHTTP, err := newMCPHTTPClient(rt.cfg.MCP, rt.outboundRecorder())
	if err != nil {
		return nil, err
	}
	servers := mcprepository.NewMCPServerRepo()
	// The job probes OAuth servers too: it discovers one that starts asking for authorization and sends the stored bearer.
	oauth := rt.newMCPOAuthService(pool, redisClient, cipher, mcpHTTP, servers, mcprepository.NewOAuthClientRepo())
	// The job owns the per-server failure log; HTTP metrics still come from the instrumented transport.
	client := mcpclient.NewMCPToolClient(mcpx.NewDialer(mcpHTTP, rt.cfg.MCP), rt.newMCPRegistry(pool, cipher, oauth), rt.cfg.MCP.ToolTimeout, nil)
	sync := mcpservice.NewMCPSyncService(servers, apprepository.NewToolRepo(), client, postgres.NewTransactor(pool), audit.NewWriter(), time.Now,
		mcpservice.WithOAuthDiscovery(oauth))
	return mcpservice.NewMCPRefreshJob(mcprepository.NewMCPRefreshRepo(), pool, sync, rt.log, time.Now), nil
}

func (rt *coreRuntime) runWorker(ctx context.Context) error {
	ctx = tenant.WithID(ctx, tenant.PlatformID)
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
	runService, attachmentPurge, err := rt.initWorkerRunService(pool, redisClient, cipher, signingKey)
	if err != nil {
		return err
	}
	refresh, err := rt.newMCPRefreshJob(pool, redisClient, cipher)
	if err != nil {
		return err
	}
	googleSync, err := rt.newWorkerGoogleSync(pool, redisClient, cipher, signingKey)
	if err != nil {
		return err
	}
	return rt.serveWorker(ctx, pool, redisClient, rt.workerJobs(pool, refresh, attachmentPurge, googleSync), runService)
}

// serveWorker runs the HTTP probe server, the outbox relay, the chat.runs, organization-delete and (when SMTP is
// configured) invite-email consumers and the periodic jobs until ctx
// ends or the listener fails. Either way the background loops are stopped and drained before it returns, because the
// caller closes the database pool right after.
func (rt *coreRuntime) serveWorker(ctx context.Context, pool *pgxpool.Pool, redisClient *redis.Client, jobs []periodic.Job, executor chatworker.Executor) error {
	chatConsumer, chatHandler, deleteConsumer, deleteHandler, err := rt.workerConsumers(ctx, pool, redisClient, executor)
	if err != nil {
		return err
	}
	inviteConsumer, inviteHandler, err := rt.inviteEmailConsumer(ctx, pool, redisClient)
	if err != nil {
		return err
	}
	relay := &platformjobs.OutboxRelay{Pool: pool, Redis: redisClient, BatchSize: rt.cfg.OutboxRelay.BatchSize, PollInterval: rt.cfg.OutboxRelay.PollInterval, StreamMaxLen: rt.cfg.OutboxRelay.StreamMaxLen, Log: rt.log, Metrics: rt.metrics}
	runner := periodic.Runner{Redis: redisClient, Log: rt.log, Metrics: rt.metrics}
	probeClient := newProbeClient(redisClient)
	defer func() { _ = probeClient.Close() }()
	server := &http.Server{Addr: rt.cfg.Worker.Addr, Handler: rt.workerHandler(pool, probeClient), ReadHeaderTimeout: rt.cfg.ReadHeaderTimeout}
	loopCtx, stopLoops := context.WithCancel(ctx)
	defer stopLoops()
	listenResult := make(chan error, 1)
	loopFailed := make(chan error, workerLoopCount)
	go func() { listenResult <- server.ListenAndServe() }()
	var loops sync.WaitGroup
	startLoop := func(run func() error) {
		loops.Add(1)
		go func() { defer loops.Done(); reportLoopFailure(loopFailed, run()) }()
	}
	startLoop(func() error { return relay.Run(loopCtx) })
	startLoop(func() error { return runner.Run(loopCtx, jobs) })
	startLoop(func() error { return deleteConsumer.Run(loopCtx, deleteHandler) })
	startLoop(func() error { return chatConsumer.Run(loopCtx, chatHandler.Handle) })
	if inviteConsumer != nil {
		startLoop(func() error { return inviteConsumer.Run(loopCtx, inviteHandler) })
	}
	rt.log.InfoContext(ctx, "worker started", logging.FieldAddr, rt.cfg.Worker.Addr)
	var runErr error
	select {
	case err := <-listenResult:
		if !stderrors.Is(err, http.ErrServerClosed) {
			runErr = fmt.Errorf("worker listener: %w", err)
		}
	case err := <-loopFailed:
		runErr = fmt.Errorf("worker background loop: %w", err)
	case <-ctx.Done():
	}
	stopLoops()
	runErr = stderrors.Join(runErr, rt.stopWorker(ctx, server, &loops))
	rt.log.InfoContext(ctx, "worker stopped")
	return runErr
}

func reportLoopFailure(failed chan<- error, err error) {
	if err != nil {
		failed <- err
	}
}

// stopWorker waits for the loops up to the drain timeout, then stops the probe server. Probes stay up while draining.
func (rt *coreRuntime) stopWorker(ctx context.Context, server *http.Server, loops *sync.WaitGroup) error {
	drained := make(chan struct{})
	go func() { loops.Wait(); close(drained) }()
	timer := time.NewTimer(rt.cfg.Worker.DrainTimeout)
	defer timer.Stop()
	select {
	case <-drained:
	case <-timer.C:
		rt.log.WarnContext(ctx, "worker drain timed out", "drain_timeout_ms", rt.cfg.Worker.DrainTimeout.Milliseconds())
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rt.cfg.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown worker HTTP: %w", err)
	}
	return nil
}

func (rt *coreRuntime) workerHandler(pool *pgxpool.Pool, redisClient *redis.Client) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(rt.log), httpx.LogAccess(rt.log), httpx.RecordMetrics(rt.metrics))
	checks := rt.readinessChecks(pool, redisClient)
	checks[chatConsumerDependency] = redisx.GroupProbe{Client: redisClient, Stream: convmodel.StreamChatRuns, Group: chatRunsGroup}
	httpx.MountHealth(router.Group("", httpx.LimitRequestDuration(rt.cfg.ReadinessTimeout)), checks)
	router.GET("/metrics", gin.WrapH(rt.metrics.Handler()))
	return router
}
