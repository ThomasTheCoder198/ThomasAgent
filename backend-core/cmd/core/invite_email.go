package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	memberservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

const (
	// inviteEmailGroup is the consumer group every worker replica joins on members.invite-email.
	inviteEmailGroup       = "invite-email-workers"
	inviteSentMarkerPrefix = "core:invite-email:"
)

// inviteEmailConsumer wires members.invite-email to the configured mailer and generic delivery pipeline. It returns a
// nil consumer when mail is not configured: invites are then stored as not_configured and nothing is enqueued. The
// group starts at "0" (Consumer.EnsureGroup), so invitations queued before the first worker with mail started are
// delivered too.
func (rt *coreRuntime) inviteEmailConsumer(ctx context.Context, pool *pgxpool.Pool, redisClient *redis.Client) (*jobs.Consumer, jobs.Handler, error) {
	if !mailer.Enabled(rt.cfg.Mail) {
		return nil, nil, nil
	}
	mailClient, err := mailer.New(rt.cfg.Mail)
	if err != nil {
		return nil, nil, err
	}
	policy := retry.NewPolicy(rt.cfg.Retry)
	attempts := time.Duration(rt.cfg.Retry.MaxAttempts)
	source := memberservice.NewInviteEmailSource(pool, memberrepository.NewMemberRepo, rt.cfg.PublicWebURL)
	var recorder mailer.DeliveryRecorder
	if rt.metrics != nil {
		recorder = rt.metrics
	}
	handler := mailer.NewDeliveryHandler(mailer.DeliveryParams{
		Source:  source,
		Mailer:  mailClient,
		Sent:    mailer.NewRedisSentMarker(redisClient, inviteSentMarkerPrefix),
		Metrics: recorder,
		Settings: mailer.DeliverySettings{
			Provider:      rt.cfg.Mail.Provider,
			MaxDeliveries: rt.cfg.Stream.MaxDeliveries,
			SentTTL:       rt.cfg.Members.InviteTTL,
			// One run is at most MaxAttempts sends, each bounded by the provider timeout plus the longest backoff wait.
			ClaimLease: attempts * (rt.cfg.Mail.Timeout + rt.cfg.Retry.MaxDelay),
			Retry:      policy,
		},
		Log: rt.log,
		Now: time.Now,
	})
	consumer := &jobs.Consumer{Redis: redisClient, Stream: membermodel.StreamInviteEmail, GroupName: inviteEmailGroup,
		ConsumerName: workerOwner(), MaxDeliveries: rt.cfg.Stream.MaxDeliveries, VisibilityTimeout: rt.cfg.Stream.VisibilityTimeout,
		BlockTimeout: rt.cfg.Stream.BlockTimeout, BatchSize: 1, Concurrency: 1, DrainTimeout: rt.cfg.Worker.DrainTimeout, Log: rt.log}
	consumer.Retryable = retry.IsRetryable
	if rt.metrics != nil {
		consumer.Metrics = rt.metrics
	}
	if err := consumer.EnsureGroup(ctx); err != nil {
		return nil, nil, err
	}
	return consumer, handler.Handle, nil
}
