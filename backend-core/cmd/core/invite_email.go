package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	memberclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/client"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	memberservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

// inviteEmailGroup is the consumer group every worker replica joins on members.invite-email.
const inviteEmailGroup = "invite-email-workers"

// inviteEmailConsumer wires members.invite-email to the SMTP mailer. It returns a nil consumer when SMTP is not
// configured: invites are then stored as not_configured and nothing is enqueued. The group starts at "0"
// (Consumer.EnsureGroup), so invitations queued before the first worker with SMTP started are delivered too.
func (rt *coreRuntime) inviteEmailConsumer(ctx context.Context, pool *pgxpool.Pool, redisClient *redis.Client) (*jobs.Consumer, jobs.Handler, error) {
	if !rt.cfg.Mail.Enabled() {
		return nil, nil, nil
	}
	smtpMailer, err := mailer.NewSMTPMailer(rt.cfg.Mail)
	if err != nil {
		return nil, nil, err
	}
	policy := retry.NewPolicy(rt.cfg.Retry)
	attempts := time.Duration(rt.cfg.Retry.MaxAttempts)
	handler := memberservice.NewInviteEmailHandler(pool, memberrepository.NewMemberRepo,
		smtpMailer, memberclient.NewSentMarker(redisClient), memberservice.InviteEmailSettings{
			PublicWebURL: rt.cfg.PublicWebURL, MaxDeliveries: rt.cfg.Stream.MaxDeliveries, SentTTL: rt.cfg.Members.InviteTTL,
			// One run is at most MaxAttempts sends, each bounded by the SMTP timeout plus the longest backoff wait.
			ClaimLease: attempts * (rt.cfg.Mail.Timeout + rt.cfg.Retry.MaxDelay), Retry: policy,
		}, rt.log, time.Now)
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
