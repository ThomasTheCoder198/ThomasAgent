package main

import (
	"context"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	chatworker "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
	orgclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/client"
	orgrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

const organizationDeleteGroup = "organization-delete-workers"

func (rt *coreRuntime) newOrganizationService(pool *pgxpool.Pool, redisClient *redis.Client, clients ClientContainer, repositories RepositoryContainer) orgservice.OrganizationService {
	return orgservice.NewOrganizationService(pool, repositories.OrganizationRepo, clients.Ragx, rt.provisionPolicy(), uuid.NewString,
		orgservice.WithDeletionRetention(rt.cfg.OrganizationDelete.Retention, time.Now),
		orgservice.WithMemberOrgs(newMembershipDirectory(pool)),
		orgservice.WithWorkStopper(orgclient.NewDeletionCache(pool, orgrepository.NewDeletionRepo(), redisClient, rt.cfg.Stream.BatchSize, []byte(rt.cfg.Widget.LimiterKey))))
}

func (rt *coreRuntime) organizationDeleteConsumer(pool *pgxpool.Pool, client *redis.Client) (*jobs.Consumer, jobs.Handler, error) {
	key, err := apptoken.LoadSigningKey(rt.cfg.App, os.ReadFile)
	if err != nil {
		return nil, nil, err
	}
	signer := apptoken.NewAppTokenSigner(key, rt.cfg.App, time.Now, uuid.NewString)
	var recorder outbound.Recorder
	if rt.metrics != nil {
		recorder = rt.metrics
	}
	caller, err := ragx.NewRagxCaller(rt.cfg.Ragx, signer, recorder, rt.log, nil)
	if err != nil {
		return nil, nil, err
	}
	organizations := orgservice.NewOrganizationService(pool, orgrepository.NewOrganizationRepo(), caller, rt.provisionPolicy(), uuid.NewString)
	handler := orgservice.NewDeletionService(pool, organizations, caller, orgclient.NewDeletionCache(pool, orgrepository.NewDeletionRepo(), client, rt.cfg.Stream.BatchSize, []byte(rt.cfg.Widget.LimiterKey)), rt.cfg.OrganizationDelete.BatchSize, rt.cfg.Chat.FinishTimeout)
	consumer := &jobs.Consumer{Redis: client, Stream: orgservice.StreamOrganizationDeletes, GroupName: organizationDeleteGroup,
		ConsumerName: workerOwner(), MaxDeliveries: rt.cfg.Stream.MaxDeliveries, VisibilityTimeout: rt.cfg.Stream.VisibilityTimeout,
		BlockTimeout: rt.cfg.Stream.BlockTimeout, BatchSize: 1, Concurrency: 1, DrainTimeout: rt.cfg.Worker.DrainTimeout, Log: rt.log}
	consumer.Retryable = retry.IsRetryable
	if rt.metrics != nil {
		consumer.Metrics = rt.metrics
	}
	policy := retry.NewPolicy(rt.cfg.Retry)
	return consumer, func(ctx context.Context, message jobs.Message) error {
		return retry.Do(ctx, policy, func(ctx context.Context) error { return handler.Handle(ctx, message) })
	}, nil
}

func (rt *coreRuntime) workerConsumers(ctx context.Context, pool *pgxpool.Pool, redisClient *redis.Client, executor chatworker.Executor) (*jobs.Consumer, *chatworker.Handler, *jobs.Consumer, jobs.Handler, error) {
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
