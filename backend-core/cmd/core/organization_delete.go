package main

import (
	"context"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	orgclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/client"
	orgrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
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
	caller, err := ragx.NewRagxCaller(rt.cfg.Ragx, signer, rt.outboundRecorder(), rt.log, nil)
	if err != nil {
		return nil, nil, err
	}
	organizations := orgservice.NewOrganizationService(pool, orgrepository.NewOrganizationRepo(), caller, rt.provisionPolicy(), uuid.NewString)
	handler := orgservice.NewDeletionService(pool, organizations, caller, orgclient.NewDeletionCache(pool, orgrepository.NewDeletionRepo(), client, rt.cfg.Stream.BatchSize, []byte(rt.cfg.Widget.LimiterKey)), rt.cfg.OrganizationDelete.BatchSize, rt.cfg.Chat.FinishTimeout)
	consumer := rt.newSerialConsumer(client, orgservice.StreamOrganizationDeletes, organizationDeleteGroup)
	policy := retry.NewPolicy(rt.cfg.Retry)
	return consumer, func(ctx context.Context, message jobs.Message) error {
		return retry.Do(ctx, policy, func(ctx context.Context) error { return handler.Handle(ctx, message) })
	}, nil
}
