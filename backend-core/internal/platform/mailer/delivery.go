package mailer

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

const (
	// Outcomes logged by the pipeline. Logs name the target id and one of these, never the address, subject or body.
	outcomeSent        = metrics.MailOutcomeSent
	outcomeAlreadySent = metrics.MailOutcomeAlreadySent
	outcomeInProgress  = metrics.MailOutcomeInProgress
	outcomeFailed      = metrics.MailOutcomeFailed
	outcomeWillRetry   = metrics.MailOutcomeRetry

	logFieldStream     = "stream"
	logFieldTargetID   = "target_id"
	logFieldOutcome    = "outcome"
	logFieldErrorCode  = "error_code"
	logFieldDeliveries = "deliveries"
)

// Delivery is what a domain Source prepares for one job message.
type Delivery struct {
	// TargetID is an opaque, non-PII identifier (such as a member UUID) logged for operator correlation.
	TargetID string
	// SkipReason, when non-empty, skips delivery cleanly and logs the reason as the outcome.
	SkipReason string
	// AlreadyMarked reports whether the domain store already recorded completion, so an idempotent redelivery
	// after a crash avoids a redundant status write.
	AlreadyMarked bool
	Message       Message
}

// Source bridges a domain entity to the generic mail delivery pipeline.
type Source interface {
	Load(ctx context.Context, payload []byte) (Delivery, error)
	MarkSent(ctx context.Context, targetID string, sentAt time.Time) error
	MarkFailed(ctx context.Context, targetID string) error
}

// DeliveryRecorder records RED metrics for the delivery pipeline; metrics.Metrics implements it.
type DeliveryRecorder interface {
	ObserveMailDelivery(provider, outcome string, elapsed time.Duration)
}

// DeliverySettings configures the delivery pipeline's idempotency, retry, and final-failure behavior.
type DeliverySettings struct {
	Provider      string
	MaxDeliveries int
	SentTTL       time.Duration
	ClaimLease    time.Duration
	Retry         retry.Policy
}

// DeliveryParams groups the collaborators of NewDeliveryHandler.
type DeliveryParams struct {
	Source   Source
	Mailer   Mailer
	Sent     SentMarker
	Settings DeliverySettings
	Metrics  DeliveryRecorder
	Log      *slog.Logger
	Now      func() time.Time
}

// DeliveryHandler consumes mail outbox jobs and satisfies platformjobs.Handler through Handle.
type DeliveryHandler interface {
	Handle(ctx context.Context, msg platformjobs.Message) error
}

type deliveryHandler struct {
	source   Source
	mailer   Mailer
	sent     SentMarker
	settings DeliverySettings
	metrics  DeliveryRecorder
	log      *slog.Logger
	now      func() time.Time
}

// NewDeliveryHandler builds the reusable mail job handler owning idempotency, retries, metrics, and safe logs.
func NewDeliveryHandler(p DeliveryParams) DeliveryHandler {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Log == nil {
		p.Log = slog.New(slog.DiscardHandler)
	}
	return &deliveryHandler{
		source: p.Source, mailer: p.Mailer, sent: p.Sent, settings: p.Settings,
		metrics: p.Metrics, log: p.Log, now: p.Now,
	}
}

func (h *deliveryHandler) Handle(ctx context.Context, msg platformjobs.Message) error {
	wallStart := time.Now()
	d, err := h.source.Load(ctx, msg.Payload)
	if err != nil {
		// Nothing was sent or marked here: the consumer retries or dead-letters by retryability, so "failed" (the final
		// delivery failure) is not the right label.
		classified := classifyError(err)
		h.observe(metrics.MailOutcomeError, wallStart)
		h.log.WarnContext(ctx, "mail load failed", logFieldStream, msg.Stream, logFieldOutcome, metrics.MailOutcomeError,
			logFieldErrorCode, errors.CodeOf(classified), logging.FieldDurationMS, time.Since(wallStart).Milliseconds())
		return classified
	}
	if d.SkipReason != "" {
		h.observe(metrics.MailOutcomeSkipped, wallStart)
		h.logOutcome(ctx, msg.Stream, d.TargetID, d.SkipReason, wallStart)
		return nil
	}
	return h.sendOnce(ctx, d, msg, wallStart)
}

func (h *deliveryHandler) sendOnce(ctx context.Context, d Delivery, msg platformjobs.Message, wallStart time.Time) error {
	// Entries written outside the outbox carry no outbox id; the stream entry id is then the best key there is.
	dedupeKey := msg.OutboxID
	if dedupeKey == "" {
		dedupeKey = msg.StreamEntryID
	}
	state, err := h.sent.Claim(ctx, dedupeKey, h.settings.ClaimLease)
	if err != nil {
		claimErr := errors.ErrDependencyTimeout.WithCause(err)
		h.observe(outcomeWillRetry, wallStart)
		h.log.WarnContext(ctx, "mail claim failed", logFieldStream, msg.Stream, logFieldTargetID, d.TargetID,
			logFieldOutcome, outcomeWillRetry, logFieldErrorCode, errors.CodeOf(claimErr),
			logging.FieldDurationMS, time.Since(wallStart).Milliseconds())
		return claimErr
	}
	switch state {
	case AlreadySent:
		// A redelivery after a crash between the send and the status write: finish the bookkeeping only.
		return h.finishSent(ctx, d, msg.Stream, outcomeAlreadySent, wallStart)
	case InProgress:
		h.observe(outcomeInProgress, wallStart)
		h.logOutcome(ctx, msg.Stream, d.TargetID, outcomeInProgress, wallStart)
		return nil
	case Claimed:
	}
	if err := h.deliverWithRetry(ctx, d.Message); err != nil {
		_ = h.sent.Release(ctx, dedupeKey)
		return h.handleFailure(ctx, d, msg, err, wallStart)
	}
	if err := h.sent.Complete(ctx, dedupeKey, h.settings.SentTTL); err != nil {
		// The mail is out; a lost marker risks one duplicate on redelivery, which beats losing the email.
		h.log.WarnContext(ctx, "mail sent marker not stored", logFieldStream, msg.Stream,
			logFieldTargetID, d.TargetID, logFieldErrorCode, errors.CodeOf(err))
	}
	return h.finishSent(ctx, d, msg.Stream, outcomeSent, wallStart)
}

func (h *deliveryHandler) deliverWithRetry(ctx context.Context, m Message) error {
	// The Mailer built by New validates the message; an invalid one is a non-retryable error, so it is not retried.
	return retry.Do(ctx, h.settings.Retry, func(ctx context.Context) error {
		return h.mailer.Send(ctx, m)
	})
}

func (h *deliveryHandler) finishSent(ctx context.Context, d Delivery, stream, outcome string, wallStart time.Time) error {
	if outcome == outcomeAlreadySent && d.AlreadyMarked {
		h.observe(outcomeAlreadySent, wallStart)
		h.logOutcome(ctx, stream, d.TargetID, outcome, wallStart)
		return nil
	}
	if err := h.source.MarkSent(ctx, d.TargetID, h.now()); err != nil {
		h.observe(metrics.MailOutcomeError, wallStart)
		return errors.Normalize(err)
	}
	h.observe(outcome, wallStart)
	h.logOutcome(ctx, stream, d.TargetID, outcome, wallStart)
	return nil
}

// handleFailure records the final failure (a non-retryable error, or the last delivery) and returns the classified
// error to the consumer, which retries or dead-letters it.
func (h *deliveryHandler) handleFailure(ctx context.Context, d Delivery, msg platformjobs.Message, sendErr error, wallStart time.Time) error {
	classified := classifyError(sendErr)
	final := !retry.IsRetryable(classified) || msg.Deliveries >= int64(h.settings.MaxDeliveries)
	if !final {
		h.observe(outcomeWillRetry, wallStart)
		h.log.WarnContext(ctx, "mail delivery attempt failed", logFieldStream, msg.Stream, logFieldTargetID, d.TargetID,
			logFieldOutcome, outcomeWillRetry, logFieldErrorCode, errors.CodeOf(classified),
			logFieldDeliveries, msg.Deliveries, logging.FieldDurationMS, time.Since(wallStart).Milliseconds())
		return classified
	}
	if err := h.source.MarkFailed(ctx, d.TargetID); err != nil {
		h.observe(metrics.MailOutcomeError, wallStart)
		return fmt.Errorf("mark mail failed: %w", err)
	}
	h.observe(outcomeFailed, wallStart)
	h.log.WarnContext(ctx, "mail delivery failed", logFieldStream, msg.Stream, logFieldTargetID, d.TargetID,
		logFieldOutcome, outcomeFailed, logFieldErrorCode, errors.CodeOf(classified),
		logFieldDeliveries, msg.Deliveries, logging.FieldDurationMS, time.Since(wallStart).Milliseconds())
	return classified
}

func (h *deliveryHandler) logOutcome(ctx context.Context, stream, targetID, outcome string, wallStart time.Time) {
	h.log.InfoContext(ctx, "mail delivery handled", logFieldStream, stream, logFieldTargetID, targetID,
		logFieldOutcome, outcome, logging.FieldDurationMS, time.Since(wallStart).Milliseconds())
}

func (h *deliveryHandler) observe(outcome string, wallStart time.Time) {
	if h.metrics != nil {
		h.metrics.ObserveMailDelivery(NormalizeProvider(h.settings.Provider), outcome, time.Since(wallStart))
	}
}

// classifyError ensures every error leaving the pipeline carries a catalog code and retryability class.
func classifyError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *errors.AppError
	if stderrors.As(err, &appErr) {
		return appErr
	}
	if retry.IsRetryable(err) || stderrors.Is(err, context.DeadlineExceeded) {
		return errors.ErrDependencyTimeout.WithCause(err)
	}
	return errors.ErrInternalError.WithCause(err)
}
