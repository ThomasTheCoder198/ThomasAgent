package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

const (
	loginPath = "/login"
	// Outcomes logged by the handler. Logs name the member id and one of these, never the address, subject or body.
	outcomeSent          = "sent"
	outcomeAlreadySent   = "already_sent"
	outcomeInProgress    = "in_progress"
	outcomeMemberGone    = "member_gone"
	outcomeAlreadyActive = "already_active"
	outcomeFailed        = "failed"
	outcomeWillRetry     = "will_retry"
	logFieldMemberID     = "member_id"
	logFieldOutcome      = "outcome"
	logFieldDeliveries   = "deliveries"
)

// InviteEmailHandler consumes members.invite-email. It satisfies platformjobs.Handler through Handle.
type InviteEmailHandler interface {
	Handle(ctx context.Context, m platformjobs.Message) error
}

// SentMarker is the idempotency port, declared here by the consumer; client.SentMarker implements it.
type SentMarker interface {
	Claim(ctx context.Context, outboxID string, lease time.Duration) (client.ClaimState, error)
	Complete(ctx context.Context, outboxID string, ttl time.Duration) error
	Release(ctx context.Context, outboxID string) error
}

// InviteEmailSettings are the typed-config values the handler needs.
type InviteEmailSettings struct {
	// PublicWebURL is the web origin the login link points at.
	PublicWebURL string
	// MaxDeliveries is the consumer's delivery limit: the delivery that reaches it is the last one.
	MaxDeliveries int
	// SentTTL is how long a sent row is remembered; the invitation's own lifetime is enough.
	SentTTL time.Duration
	// ClaimLease bounds one handler run (all in-process attempts), after which a crashed claim frees itself.
	ClaimLease time.Duration
	Retry      retry.Policy
}

type inviteEmailHandler struct {
	db       postgres.DBTX
	newRepo  func(postgres.DBTX) repository.MemberRepo
	mailer   mailer.Mailer
	sent     SentMarker
	settings InviteEmailSettings
	log      *slog.Logger
	now      func() time.Time
}

// NewInviteEmailHandler reads through db (the pool): the job writes one row, so it needs no transaction.
func NewInviteEmailHandler(db postgres.DBTX, newRepo func(postgres.DBTX) repository.MemberRepo, m mailer.Mailer, sent SentMarker, settings InviteEmailSettings, log *slog.Logger, now func() time.Time) InviteEmailHandler {
	return &inviteEmailHandler{db: db, newRepo: newRepo, mailer: m, sent: sent, settings: settings, log: log, now: now}
}

func (h *inviteEmailHandler) Handle(ctx context.Context, msg platformjobs.Message) error {
	payload, memberID, err := parseInviteEmailPayload(msg.Payload)
	if err != nil {
		// A payload nobody can read never improves: final, so it goes straight to the DLQ.
		return errors.ErrInternalError.WithCause(errors.ErrInviteEmailPayloadInvalid)
	}
	repo := h.newRepo(h.db)
	member, err := repo.Get(ctx, memberID)
	if stderrors.Is(err, errors.ErrMemberNotFound) {
		h.logOutcome(ctx, memberID, outcomeMemberGone)
		return nil
	}
	if err != nil {
		return errors.Normalize(err)
	}
	if member.Status == model.StatusActive {
		h.logOutcome(ctx, memberID, outcomeAlreadyActive)
		return nil
	}
	return h.sendOnce(ctx, repo, member, msg, payload.Locale)
}

// sendOnce sends the mail unless an earlier delivery of the same outbox row already did.
func (h *inviteEmailHandler) sendOnce(ctx context.Context, repo repository.MemberRepo, member model.Member, msg platformjobs.Message, locale string) error {
	// Entries written outside the outbox carry no outbox id; the stream entry id is then the best key there is.
	dedupeKey := msg.OutboxID
	if dedupeKey == "" {
		dedupeKey = msg.StreamEntryID
	}
	state, err := h.sent.Claim(ctx, dedupeKey, h.settings.ClaimLease)
	if err != nil {
		return errors.ErrDependencyTimeout.WithCause(err)
	}
	switch state {
	case client.AlreadySent:
		// A redelivery after a crash between the send and the status write: finish the bookkeeping only.
		return h.finishSent(ctx, repo, member, outcomeAlreadySent)
	case client.InProgress:
		h.logOutcome(ctx, member.ID, outcomeInProgress)
		return nil
	case client.Claimed:
	}
	if err := h.sendMail(ctx, repo, member, locale); err != nil {
		_ = h.sent.Release(ctx, dedupeKey)
		if stderrors.Is(err, errors.ErrMemberNotFound) { // the org was deleted between the two reads
			h.logOutcome(ctx, member.ID, outcomeMemberGone)
			return nil
		}
		return h.failed(ctx, repo, member, msg, err)
	}
	if err := h.sent.Complete(ctx, dedupeKey, h.settings.SentTTL); err != nil {
		// The mail is out; a lost marker risks one duplicate on redelivery, which beats losing the invitation.
		h.log.WarnContext(ctx, "invite email sent marker not stored", logFieldMemberID, member.ID, "error_code", errors.CodeOf(err))
	}
	return h.finishSent(ctx, repo, member, outcomeSent)
}

func parseInviteEmailPayload(raw []byte) (model.InviteEmailPayload, uuid.UUID, error) {
	var payload model.InviteEmailPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return payload, uuid.Nil, fmt.Errorf("decode payload: %w", err)
	}
	id, err := uuid.Parse(payload.MemberID)
	if err != nil {
		return payload, uuid.Nil, fmt.Errorf("member id: %w", err)
	}
	return payload, id, nil
}

func (h *inviteEmailHandler) sendMail(ctx context.Context, repo repository.MemberRepo, member model.Member, locale string) error {
	mc, err := repo.InviteMailContext(ctx, member.ID)
	if err != nil {
		return err
	}
	email, err := model.BuildInviteEmail(model.InviteEmailData{
		Locale: locale, OrgName: mc.OrgName, InviterName: mc.InviterName, Email: member.Email,
		LoginURL: strings.TrimRight(h.settings.PublicWebURL, "/") + loginPath, ExpiresAt: member.InviteExpiresAt,
	})
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	message := mailer.Message{To: member.Email, Subject: email.Subject, Text: email.Text, HTML: email.HTML}
	return retry.Do(ctx, h.settings.Retry, func(ctx context.Context) error { return h.mailer.Send(ctx, message) })
}

func (h *inviteEmailHandler) finishSent(ctx context.Context, repo repository.MemberRepo, member model.Member, outcome string) error {
	if outcome == outcomeAlreadySent && member.EmailStatus == model.EmailSent {
		h.logOutcome(ctx, member.ID, outcome)
		return nil
	}
	sentAt := h.now()
	if err := repo.SetEmailStatus(ctx, member.ID, model.EmailSent, &sentAt); err != nil {
		if stderrors.Is(err, errors.ErrMemberNotFound) {
			h.logOutcome(ctx, member.ID, outcomeMemberGone)
			return nil
		}
		return errors.Normalize(err)
	}
	h.logOutcome(ctx, member.ID, outcome)
	return nil
}

// failed records the final failure (a final error, or the last delivery) and hands the error back to the consumer,
// which retries or dead-letters it. The error carries only a catalog code and a reply class.
func (h *inviteEmailHandler) failed(ctx context.Context, repo repository.MemberRepo, member model.Member, msg platformjobs.Message, sendErr error) error {
	final := !retry.IsRetryable(sendErr) || msg.Deliveries >= int64(h.settings.MaxDeliveries)
	if !final {
		h.log.WarnContext(ctx, "invite email attempt failed", logFieldMemberID, member.ID, logFieldOutcome, outcomeWillRetry, "error_code", errors.CodeOf(sendErr), logFieldDeliveries, msg.Deliveries)
		return sendErr
	}
	if err := repo.SetEmailStatus(ctx, member.ID, model.EmailFailed, nil); err != nil && !stderrors.Is(err, errors.ErrMemberNotFound) {
		return fmt.Errorf("mark invite email failed: %w", err)
	}
	h.log.WarnContext(ctx, "invite email failed", logFieldMemberID, member.ID, logFieldOutcome, outcomeFailed, "error_code", errors.CodeOf(sendErr), logFieldDeliveries, msg.Deliveries)
	return sendErr
}

func (h *inviteEmailHandler) logOutcome(ctx context.Context, memberID uuid.UUID, outcome string) {
	h.log.InfoContext(ctx, "invite email handled", logFieldMemberID, memberID, logFieldOutcome, outcome)
}
