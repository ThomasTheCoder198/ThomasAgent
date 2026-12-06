package mailer

import (
	"bytes"
	"context"
	stderrors "errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

type fakeMailer struct {
	mu       sync.Mutex
	messages []Message
	errs     []error
}

func (m *fakeMailer) Send(_ context.Context, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages = append(m.messages, msg)
	if len(m.errs) > 0 {
		err := m.errs[0]
		m.errs = m.errs[1:]
		return err
	}
	return nil
}

type fakeSource struct {
	mu         sync.Mutex
	delivery   Delivery
	loadErr    error
	sentCalls  []string
	sentAt     time.Time
	failCalls  []string
	markSentFn func()
}

func (s *fakeSource) Load(_ context.Context, _ []byte) (Delivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.delivery, s.loadErr
}

func (s *fakeSource) MarkSent(_ context.Context, targetID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sentCalls = append(s.sentCalls, targetID)
	s.sentAt = at
	if s.markSentFn != nil {
		s.markSentFn()
	}
	return nil
}

func (s *fakeSource) MarkFailed(_ context.Context, targetID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failCalls = append(s.failCalls, targetID)
	return nil
}

type memoryMarker struct {
	mu     sync.Mutex
	states map[string]ClaimState
}

func newMemoryMarker() *memoryMarker { return &memoryMarker{states: make(map[string]ClaimState)} }

func (m *memoryMarker) Claim(_ context.Context, id string, _ time.Duration) (ClaimState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if state, ok := m.states[id]; ok {
		return state, nil
	}
	m.states[id] = InProgress
	return Claimed, nil
}

func (m *memoryMarker) Complete(_ context.Context, id string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states[id] = AlreadySent
	return nil
}

func (m *memoryMarker) Release(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.states, id)
	return nil
}

type fakeRecorder struct {
	mu      sync.Mutex
	records []struct{ provider, outcome string }
}

func (r *fakeRecorder) ObserveMailDelivery(provider, outcome string, _ time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, struct{ provider, outcome string }{provider, outcome})
}

func newTestHandler(t *testing.T, src Source, m Mailer, sent SentMarker, rec DeliveryRecorder, buf *bytes.Buffer, now time.Time) DeliveryHandler {
	t.Helper()
	log, err := logging.NewLogger(buf, "debug", "core-test", "test", nil)
	require.NoError(t, err)
	noWait := retry.Policy{
		RetryConfig: config.RetryConfig{MaxAttempts: 2, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond},
		Sleep:       func(context.Context, time.Duration) error { return nil },
		Rand:        func() float64 { return 0 },
	}
	return NewDeliveryHandler(DeliveryParams{
		Source: src, Mailer: m, Sent: sent, Metrics: rec, Log: log, Now: func() time.Time { return now },
		Settings: DeliverySettings{Provider: ProviderSMTP, MaxDeliveries: 3, SentTTL: time.Hour, ClaimLease: time.Minute, Retry: noWait},
	})
}

func TestDeliveryHandler_IdempotentAndRepairsUnmarkedSent(t *testing.T) {
	src := &fakeSource{delivery: Delivery{
		TargetID: "target-1",
		Message:  Message{To: "secret.user@example.test", Subject: "Secret Subject", Text: "Secret Body"},
	}}
	fm := &fakeMailer{}
	marker := newMemoryMarker()
	rec := &fakeRecorder{}
	var logs bytes.Buffer
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	h := newTestHandler(t, src, fm, marker, rec, &logs, now)
	ctx := requestid.NewContext(t.Context(), "req_11111111-1111-1111-1111-111111111111")
	msg := platformjobs.Message{OutboxID: "ob-1", Stream: "members.invite-email", Deliveries: 1}

	require.NoError(t, h.Handle(ctx, msg))
	require.Len(t, fm.messages, 1)
	require.Equal(t, []string{"target-1"}, src.sentCalls)
	require.Equal(t, now, src.sentAt)

	// Second delivery when source is already marked: no send and no extra MarkSent.
	src.delivery.AlreadyMarked = true
	require.NoError(t, h.Handle(ctx, msg))
	require.Len(t, fm.messages, 1)
	require.Len(t, src.sentCalls, 1)

	// Redelivery after a crash before DB status write: AlreadyMarked is false, so MarkSent repairs it without re-sending.
	src.delivery.AlreadyMarked = false
	require.NoError(t, h.Handle(ctx, msg))
	require.Len(t, fm.messages, 1)
	require.Len(t, src.sentCalls, 2)

	// In-progress claim skips send and DB write.
	marker.states["ob-2"] = InProgress
	require.NoError(t, h.Handle(ctx, platformjobs.Message{OutboxID: "ob-2", Stream: "members.invite-email", Deliveries: 1}))
	require.Len(t, fm.messages, 1)

	require.Contains(t, logs.String(), "req_11111111-1111-1111-1111-111111111111")
	require.Contains(t, logs.String(), "duration_ms")
	require.Contains(t, logs.String(), "target-1")
	for _, secret := range []string{"secret.user@example.test", "Secret Subject", "Secret Body"} {
		require.NotContains(t, logs.String(), secret)
	}
	require.Equal(t, []struct{ provider, outcome string }{
		{ProviderSMTP, metrics.MailOutcomeSent},
		{ProviderSMTP, metrics.MailOutcomeAlreadySent},
		{ProviderSMTP, metrics.MailOutcomeAlreadySent},
		{ProviderSMTP, metrics.MailOutcomeInProgress},
	}, rec.records)
}

func TestDeliveryHandler_RetriesAndMarksFinalFailure(t *testing.T) {
	transient := errors.ErrDependencyTimeout.WithCause(errors.ErrMailServerFailed)
	src := &fakeSource{delivery: Delivery{
		TargetID: "target-2",
		Message:  Message{To: "hidden@example.test", Subject: "Hidden", Text: "Private body"},
	}}
	// Delivery 1 fails twice (MaxAttempts=2), then delivery 2 recovers on the second attempt.
	fm := &fakeMailer{errs: []error{transient, transient, &net.DNSError{IsTimeout: true}}}
	marker := newMemoryMarker()
	rec := &fakeRecorder{}
	var logs bytes.Buffer
	h := newTestHandler(t, src, fm, marker, rec, &logs, time.Now())
	msg := platformjobs.Message{OutboxID: "ob-retry", Stream: "members.invite-email", Deliveries: 1}

	err := h.Handle(t.Context(), msg)
	require.Error(t, err)
	require.True(t, retry.IsRetryable(err))
	require.Empty(t, src.failCalls, "non-final delivery must not mark failed")
	_, stillClaimed := marker.states["ob-retry"]
	require.False(t, stillClaimed, "failed delivery must release claim")

	msg.Deliveries = 2
	require.NoError(t, h.Handle(t.Context(), msg))
	require.Equal(t, []string{"target-2"}, src.sentCalls)
	require.Empty(t, src.failCalls)

	// Final delivery (Deliveries == MaxDeliveries) marks failed even for retryable errors.
	src2 := &fakeSource{delivery: Delivery{
		TargetID: "target-3",
		Message:  Message{To: "final@example.test", Subject: "Hidden2", Text: "Private2"},
	}}
	fm2 := &fakeMailer{errs: []error{transient, transient}}
	h2 := newTestHandler(t, src2, fm2, marker, rec, &logs, time.Now())
	err = h2.Handle(t.Context(), platformjobs.Message{OutboxID: "ob-final", Stream: "members.invite-email", Deliveries: 3})
	require.Error(t, err)
	require.Equal(t, []string{"target-3"}, src2.failCalls)

	// Non-retryable raw error is classified as INTERNAL_ERROR and marks failed on the first delivery.
	src3 := &fakeSource{delivery: Delivery{
		TargetID: "target-4",
		Message:  Message{To: "bad@example.test", Subject: "Hidden3", Text: "Private3"},
	}}
	fm3 := &fakeMailer{errs: []error{stderrors.New("permanent rejection: bad@example.test")}}
	h3 := newTestHandler(t, src3, fm3, marker, rec, &logs, time.Now())
	err = h3.Handle(t.Context(), platformjobs.Message{OutboxID: "ob-perm", Stream: "members.invite-email", Deliveries: 1})
	require.ErrorIs(t, err, errors.ErrInternalError)
	require.False(t, retry.IsRetryable(err))
	require.Equal(t, []string{"target-4"}, src3.failCalls)

	for _, secret := range []string{"hidden@example.test", "final@example.test", "bad@example.test", "Hidden", "Private"} {
		require.NotContains(t, logs.String(), secret)
	}
}

func TestDeliveryHandler_SkipAndLoadFailure(t *testing.T) {
	fm := &fakeMailer{}
	marker := newMemoryMarker()
	rec := &fakeRecorder{}
	var logs bytes.Buffer

	skipSrc := &fakeSource{delivery: Delivery{TargetID: "target-skip", SkipReason: "already_active"}}
	h := newTestHandler(t, skipSrc, fm, marker, rec, &logs, time.Now())
	require.NoError(t, h.Handle(t.Context(), platformjobs.Message{OutboxID: "ob-skip", Stream: "members.invite-email", Deliveries: 1}))
	require.Empty(t, fm.messages)
	require.Empty(t, marker.states)

	errSrc := &fakeSource{loadErr: errors.ErrInternalError.WithCause(errors.ErrInviteEmailPayloadInvalid)}
	hErr := newTestHandler(t, errSrc, fm, marker, rec, &logs, time.Now())
	err := hErr.Handle(t.Context(), platformjobs.Message{OutboxID: "ob-err", Stream: "members.invite-email", Deliveries: 1})
	require.ErrorIs(t, err, errors.ErrInternalError)
	require.Empty(t, errSrc.failCalls)
}
