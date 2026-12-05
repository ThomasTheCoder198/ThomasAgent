package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	memberclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/client"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	memberservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

const (
	inviteWebURL        = "https://app.example.test/"
	inviteMaxDeliveries = 4
)

// recordingMailer captures every message and answers with a scripted error.
type recordingMailer struct {
	mu       sync.Mutex
	messages []mailer.Message
	err      error
}

func (r *recordingMailer) Send(_ context.Context, m mailer.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, m)
	return r.err
}

func (r *recordingMailer) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.messages) }

type inviteEmailFixture struct {
	*membersFixture
	mailer *recordingMailer
	redis  *redis.Client
	logs   *bytes.Buffer
	now    time.Time
	handle func(ctx context.Context, m platformjobs.Message) error
}

func newInviteEmailFixture(t *testing.T) *inviteEmailFixture {
	t.Helper()
	f := &inviteEmailFixture{membersFixture: newMembersFixture(t, mailOn), mailer: &recordingMailer{}, redis: redistest.Start(t), logs: &bytes.Buffer{}}
	_, err := f.pool.Exec(context.Background(), `UPDATE users SET display_name = 'Olivia Owner' WHERE id = $1`, f.admin)
	require.NoError(t, err)
	log := slog.New(slog.NewTextHandler(f.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	noWait := retry.Policy{RetryConfig: config.RetryConfig{MaxAttempts: 2, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond},
		Sleep: func(context.Context, time.Duration) error { return nil }, Rand: func() float64 { return 0 }}
	f.now = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	handler := memberservice.NewInviteEmailHandler(f.pool, func(db postgres.DBTX) memberrepository.MemberRepo { return memberrepository.NewMemberRepo(db) },
		f.mailer, memberclient.NewSentMarker(f.redis), memberservice.InviteEmailSettings{
			PublicWebURL: inviteWebURL, MaxDeliveries: inviteMaxDeliveries, SentTTL: time.Hour, ClaimLease: time.Minute, Retry: noWait,
		}, log, func() time.Time { return f.now })
	f.handle = handler.Handle
	return f
}

// invite creates a pending member through the real service and returns it with the job message the relay would deliver.
func (f *inviteEmailFixture) invite(t *testing.T, email, locale string) (membermodel.Member, platformjobs.Message) {
	t.Helper()
	member, err := f.svc.Invite(f.ctx, email, []string{"chat.use"}, locale)
	require.NoError(t, err)
	var outboxID, payload string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id::text, payload::text FROM outbox WHERE topic = $1 AND tenant_id = $2 AND payload->>'memberId' = $3`,
		membermodel.StreamInviteEmail, membersOrg, member.ID.String()).Scan(&outboxID, &payload))
	return member, platformjobs.Message{TenantID: membersOrg, OutboxID: outboxID, Stream: membermodel.StreamInviteEmail, Payload: []byte(payload),
		RequestID: requestid.NewJob(), Deliveries: 1}
}

func (f *inviteEmailFixture) status(t *testing.T, id uuid.UUID) (string, *time.Time) {
	t.Helper()
	m, err := f.repo.Get(f.ctx, id)
	require.NoError(t, err)
	return m.EmailStatus, m.EmailSentAt
}

func TestInviteEmail_HandlerIsIdempotentByOutboxID(t *testing.T) {
	f := newInviteEmailFixture(t)
	member, msg := f.invite(t, "idem@example.test", "en")

	require.NoError(t, f.handle(f.ctx, msg))
	require.NoError(t, f.handle(f.ctx, msg), "the relay may deliver the same outbox row twice")
	require.Equal(t, 1, f.mailer.count(), "one outbox row sends one mail")
	status, sentAt := f.status(t, member.ID)
	require.Equal(t, membermodel.EmailSent, status)
	require.NotNil(t, sentAt)
	require.WithinDuration(t, f.now, *sentAt, time.Second)

	// A resend is a new outbox row and sends again.
	renewed, err := f.svc.Resend(f.ctx, member.ID, "en")
	require.NoError(t, err)
	require.Equal(t, membermodel.EmailPending, renewed.EmailStatus)
	var secondID string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id::text FROM outbox WHERE topic = $1 AND id::text <> $2 AND payload->>'memberId' = $3`,
		membermodel.StreamInviteEmail, msg.OutboxID, member.ID.String()).Scan(&secondID))
	second := msg
	second.OutboxID = secondID
	require.NoError(t, f.handle(f.ctx, second))
	require.Equal(t, 2, f.mailer.count())

	// A crash after the send but before the status write: the redelivery repairs the status without a third mail.
	_, err = f.pool.Exec(context.Background(), `UPDATE org_members SET email_status = 'pending', email_sent_at = NULL WHERE id = $1`, member.ID)
	require.NoError(t, err)
	require.NoError(t, f.handle(f.ctx, second))
	require.Equal(t, 2, f.mailer.count())
	status, _ = f.status(t, member.ID)
	require.Equal(t, membermodel.EmailSent, status)
}

func TestInviteEmail_FinalFailureMarksFailed(t *testing.T) {
	f := newInviteEmailFixture(t)
	f.mailer.err = errors.ErrDependencyTimeout.WithCause(errors.ErrMailServerFailed)
	member, msg := f.invite(t, "fail@example.test", "vi")

	// Early deliveries stay pending and release the claim so the redelivery really tries again.
	for delivery := int64(1); delivery < inviteMaxDeliveries; delivery++ {
		msg.Deliveries = delivery
		require.Error(t, f.handle(f.ctx, msg))
		status, _ := f.status(t, member.ID)
		require.Equal(t, membermodel.EmailPending, status, "delivery %d is not the last", delivery)
	}
	require.Equal(t, 2*(inviteMaxDeliveries-1), f.mailer.count(), "each delivery retries in-process with the retry policy")
	msg.Deliveries = inviteMaxDeliveries
	require.Error(t, f.handle(f.ctx, msg), "the consumer needs the error to dead-letter the entry")
	status, sentAt := f.status(t, member.ID)
	require.Equal(t, membermodel.EmailFailed, status)
	require.Nil(t, sentAt)

	// A final (non-retryable) error marks failed at the first delivery.
	other, otherMsg := f.invite(t, "rejected@example.test", "vi")
	f.mailer.err = errors.ErrInternalError.WithCause(errors.ErrMailRejected)
	otherMsg.Deliveries = 1
	require.Error(t, f.handle(f.ctx, otherMsg))
	status, _ = f.status(t, other.ID)
	require.Equal(t, membermodel.EmailFailed, status)

	// After the mailer recovers, a replayed entry sends: the failed attempts released their claims.
	f.mailer.err = nil
	require.NoError(t, f.handle(f.ctx, otherMsg))
	status, _ = f.status(t, other.ID)
	require.Equal(t, membermodel.EmailSent, status)
}

func TestInviteEmail_RemovedMemberIsNoop(t *testing.T) {
	f := newInviteEmailFixture(t)
	member, msg := f.invite(t, "gone@example.test", "vi")
	require.NoError(t, f.svc.Remove(f.ctx, member.ID))
	require.NoError(t, f.handle(f.ctx, msg))
	require.Zero(t, f.mailer.count())

	_, active := f.seedActiveMember(t, "active@example.test", perms(t, "chat.use"))
	payload, err := json.Marshal(membermodel.InviteEmailPayload{MemberID: active.ID.String(), Locale: "vi"})
	require.NoError(t, err)
	require.NoError(t, f.handle(f.ctx, platformjobs.Message{TenantID: membersOrg, OutboxID: "ob-active", Payload: payload, Deliveries: 1}))
	require.Zero(t, f.mailer.count(), "an already active member gets no invitation")

	// A payload that cannot be read is final.
	err = f.handle(f.ctx, platformjobs.Message{TenantID: membersOrg, OutboxID: "ob-bad", Payload: []byte(`{"memberId":"nope"}`), Deliveries: 1})
	require.ErrorIs(t, err, errors.ErrInternalError)
	require.False(t, retry.IsRetryable(err))
}

var urlPattern = regexp.MustCompile(`https?://[^\s"<>]+`)

func TestInviteEmail_BodyHasOrgInviterAndLoginLinkOnly(t *testing.T) {
	f := newInviteEmailFixture(t)
	const orgName = `Acme <b>&"Co"</b>`
	_, err := f.pool.Exec(context.Background(), `UPDATE organizations SET name = $2 WHERE id = $1`, membersOrg, orgName)
	require.NoError(t, err)
	member, msg := f.invite(t, "body@example.test", "en")
	require.NoError(t, f.handle(f.ctx, msg))
	require.Equal(t, 1, f.mailer.count())
	sent := f.mailer.messages[0]

	require.Equal(t, member.Email, sent.To)
	require.Contains(t, sent.Subject, "Olivia Owner")
	require.Contains(t, sent.Subject, orgName)
	expiry := member.InviteExpiresAt.UTC().Format("2 January 2006")
	for name, body := range map[string]string{"text": sent.Text, "html": sent.HTML} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, body, "Olivia Owner")
			require.Contains(t, body, "https://app.example.test/login")
			require.Contains(t, body, expiry)
			require.Contains(t, strings.ToLower(body), "google")
			require.Contains(t, body, member.Email)
			require.NotContains(t, strings.ToLower(body), "token")
			for _, link := range urlPattern.FindAllString(body, -1) {
				require.Equal(t, "https://app.example.test/login", link, "the login page is the only link, and it has no query or fragment")
			}
		})
	}
	require.Contains(t, sent.Text, orgName)
	require.NotContains(t, sent.HTML, orgName, "every inserted value is escaped in the HTML version")
	require.Contains(t, sent.HTML, "Acme &lt;b&gt;&amp;")
	require.NotContains(t, sent.HTML, "<img")
	require.NotContains(t, sent.HTML, "<script")

	viMember, viMsg := f.invite(t, "vi@example.test", "vi")
	require.NoError(t, f.handle(f.ctx, viMsg))
	vi := f.mailer.messages[1]
	require.Contains(t, vi.Subject, "mời bạn")
	require.Contains(t, vi.Text, viMember.InviteExpiresAt.UTC().Format("02/01/2006"))
	require.Contains(t, vi.Text, "Đăng nhập với Google")
}

func TestInviteEmail_LogsCarryNoAddressSubjectOrBody(t *testing.T) {
	f := newInviteEmailFixture(t)
	const email = "secret.person@example.test"
	member, msg := f.invite(t, email, "en")
	require.NoError(t, f.handle(f.ctx, msg))
	sent := f.mailer.messages[0]

	f.mailer.err = errors.ErrDependencyTimeout.WithCause(errors.ErrMailServerFailed)
	_, failing := f.invite(t, "other.person@example.test", "en")
	failing.Deliveries = inviteMaxDeliveries
	require.Error(t, f.handle(f.ctx, failing))
	// An error that came back from the SMTP layer must not smuggle text into the log either.
	_, early := f.invite(t, "third.person@example.test", "en")
	require.Error(t, f.handle(f.ctx, early))

	logs := f.logs.String()
	require.Contains(t, logs, member.ID.String(), "the member id is how an operator follows a job")
	require.Contains(t, logs, "outcome=sent")
	require.Contains(t, logs, "outcome=failed")
	for name, secret := range map[string]string{
		"address": "example.test", "local part": "secret.person", "subject": sent.Subject, "text body": strings.Split(sent.Text, "\n")[0],
		"login link": "app.example.test", "inviter": "Olivia",
	} {
		require.NotContains(t, logs, secret, "%s must not be logged", name)
	}
}

// A group created at "0" delivers invitations that were queued before any consumer existed (plan B2 notes).
func TestInviteEmail_QueuedBeforeTheConsumerGroupExistedIsDelivered(t *testing.T) {
	f := newInviteEmailFixture(t)
	member, _ := f.invite(t, "early@example.test", "vi")
	relay := &platformjobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, PollInterval: time.Millisecond, Log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
	published, err := relay.PublishBatch(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, published)

	consumer := &platformjobs.Consumer{Redis: f.redis, Stream: membermodel.StreamInviteEmail, GroupName: "invite-email-workers", ConsumerName: "test",
		MaxDeliveries: inviteMaxDeliveries, VisibilityTimeout: time.Minute, BlockTimeout: 50 * time.Millisecond, BatchSize: 1, Concurrency: 1,
		Log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Retryable: retry.IsRetryable}
	require.NoError(t, consumer.EnsureGroup(context.Background()))
	require.NoError(t, consumer.PollOnce(context.Background(), f.handle))
	require.Equal(t, 1, f.mailer.count())
	status, _ := f.status(t, member.ID)
	require.Equal(t, membermodel.EmailSent, status)
}
