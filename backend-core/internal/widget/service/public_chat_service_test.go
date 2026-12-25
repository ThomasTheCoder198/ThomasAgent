package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

// chatSpy is the chat service as the widget sees it: it records what Begin got and what its context carried.
type chatSpy struct {
	begun      []chatmodel.ChatRequest
	beginCtx   context.Context
	beginErr   error
	stopped    []uuid.UUID
	stopCtx    context.Context
	followCtx  context.Context
	conversion uuid.UUID
}

func (c *chatSpy) Begin(ctx context.Context, req chatmodel.ChatRequest) (chatmodel.StartedRun, error) {
	c.begun, c.beginCtx = append(c.begun, req), ctx
	return chatmodel.StartedRun{RunID: uuid.New(), ConversationID: c.conversion}, c.beginErr
}

func (c *chatSpy) Follow(ctx context.Context, _ chatmodel.StartedRun, _ func(chatmodel.Event) error) {
	c.followCtx = ctx
}

func (c *chatSpy) Stop(ctx context.Context, id uuid.UUID) (convmodel.RunStatus, error) {
	c.stopped, c.stopCtx = append(c.stopped, id), ctx
	return convmodel.RunStatusCancelled, nil
}

type widgetByAgent struct {
	repository.WidgetRepo
	widget model.Widget
}

func (w widgetByAgent) GetByAgent(context.Context, postgres.DBTX, uuid.UUID) (model.Widget, error) {
	return w.widget, nil
}

type visitorGetter struct {
	repository.VisitorRepo
	visitor model.Visitor
	err     error
}

func (v visitorGetter) Get(context.Context, postgres.DBTX, uuid.UUID, string, bool) (model.Visitor, error) {
	return v.visitor, v.err
}

// budgetSpy is the spend gate as the public chat sees it: it records the widget and visitor it was asked about.
type budgetSpy struct {
	err      error
	widgets  []model.Widget
	visitors []string
}

func (b *budgetSpy) Check(_ context.Context, w model.Widget, visitorID string) error {
	b.widgets, b.visitors = append(b.widgets, w), append(b.visitors, visitorID)
	return b.err
}

type chatFixture struct {
	svc     PublicChatService
	chat    *chatSpy
	limiter *scriptedLimiter
	metrics *countingMetrics
	budget  *budgetSpy
	widget  model.Widget
	claims  model.VisitorClaims
}

func newChatFixture(t *testing.T, mutate ...func(*chatFixture, *model.Visitor)) *chatFixture {
	t.Helper()
	f := &chatFixture{chat: &chatSpy{conversion: uuid.New()}, limiter: &scriptedLimiter{}, metrics: &countingMetrics{}, budget: &budgetSpy{}}
	f.widget = model.Widget{ID: uuid.New(), AgentID: uuid.New(), TenantID: "org-a", PublicKey: publicKeyA, Enabled: true, IdentityForm: model.IdentityOff}
	visitor := model.Visitor{ID: "vis_aaaaaaaaaaaaaaaaaaaaaa", TenantID: "org-a", WidgetID: f.widget.ID}
	for _, m := range mutate {
		m(f, &visitor)
	}
	f.claims = model.VisitorClaims{TenantID: "org-a", WidgetID: f.widget.ID, AgentID: f.widget.AgentID, VisitorID: visitor.ID, ParentOrigin: allowedHost}
	f.svc = NewPublicChatService(PublicChatParams{
		Widgets: widgetByAgent{widget: f.widget}, Visitors: visitorGetter{visitor: visitor}, Chat: f.chat,
		Limiter: f.limiter, Metrics: f.metrics, Budget: f.budget, Cfg: config.WidgetConfig{
			MessagesPerVisitorPerMinute: 6, MessagesPerVisitorPerDay: 200, MessagesPerIPPerMinute: 30,
		},
	})
	return f
}

func chatInput() PublicChatInput {
	return PublicChatInput{Message: chatmodel.UserMessage{ID: "m1", Text: "hello", Parts: []byte(`[{"type":"text","text":"hello"}]`)}, ClientIP: "203.0.113.9"}
}

func TestPublicChat_BeginBuildsAWidgetRequestFromTheTokenOnly(t *testing.T) {
	f := newChatFixture(t)
	started, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.NoError(t, err)
	require.Equal(t, f.chat.conversion, started.ConversationID)
	require.Len(t, f.chat.begun, 1)
	req := f.chat.begun[0]
	require.Equal(t, chatmodel.ChannelWidget, req.Channel)
	require.Equal(t, f.widget.ID, *req.WidgetID)
	require.Equal(t, f.widget.AgentID, *req.AgentID, "the Agent is the widget's, never a body field")
	require.Equal(t, f.claims.VisitorID, req.VisitorID)
	require.Equal(t, uuid.Nil, req.UserID, "a visitor is not a user")
	require.Nil(t, req.ModelID, "the visitor cannot pick a model")
	require.Equal(t, chatmodel.TriggerSubmit, req.Trigger)
	require.Equal(t, uuid.Nil, req.ConversationID)
	require.Equal(t, "hello", req.Message.Text)
	org, err := tenant.ID(f.chat.beginCtx)
	require.NoError(t, err)
	require.Equal(t, "org-a", org, "the tenant is the token tenant")
	visitor, ok := visitorctx.From(f.chat.beginCtx)
	require.True(t, ok)
	require.Equal(t, visitorctx.Visitor{ID: f.claims.VisitorID, WidgetID: f.widget.ID}, visitor)
}

func TestPublicChat_ASuppliedConversationIdIsPassedOnForTheStoreToScope(t *testing.T) {
	f := newChatFixture(t)
	id := uuid.New()
	in := chatInput()
	in.ConversationID = &id
	_, _, err := f.svc.Begin(context.Background(), f.claims, in)
	require.NoError(t, err)
	require.Equal(t, id, f.chat.begun[0].ConversationID)
}

func TestPublicChat_RateLimitsAreSpentPerVisitorMinuteDayAndIP(t *testing.T) {
	f := newChatFixture(t)
	_, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.NoError(t, err)
	require.Equal(t, []ratelimit.Limit{
		{Name: LimitMessageVisitorMinute, Max: 6, Window: time.Minute},
		{Name: LimitMessageVisitorDay, Max: 200, Window: 24 * time.Hour},
		{Name: LimitMessageIPMinute, Max: 30, Window: time.Minute},
	}, f.limiter.calls)
	require.Equal(t, []string{f.claims.VisitorID, f.claims.VisitorID, "203.0.113.9"}, f.limiter.identity)
}

func TestPublicChat_OverALimitIsRateLimitedWithRetryAfterAndNoRun(t *testing.T) {
	f := newChatFixture(t)
	f.limiter.verdict = ratelimit.Decision{RetryAfter: 41500 * time.Millisecond}
	_, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.ErrorIs(t, err, errors.ErrRateLimited)
	require.Equal(t, int64(42), errors.ToAppError(err).Details[ratelimit.DetailRetryAfterSeconds])
	require.Empty(t, f.chat.begun, "no run starts over a limit")
	require.Equal(t, []string{LimitMessageVisitorMinute}, f.metrics.limited)
}

func TestPublicChat_AnUnavailableLimiterFailsClosed(t *testing.T) {
	f := newChatFixture(t)
	f.limiter.err = context.DeadlineExceeded
	_, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.ErrorIs(t, err, errors.ErrRateLimited)
	require.Empty(t, f.chat.begun)
}

func TestPublicChat_RequiredIdentityIsAskedForBeforeAnyLimitIsSpent(t *testing.T) {
	f := newChatFixture(t, func(f *chatFixture, _ *model.Visitor) { f.widget.IdentityForm = model.IdentityRequired })
	_, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.ErrorIs(t, err, errors.ErrVisitorIdentityRequired)
	require.Empty(t, f.chat.begun)
	require.Empty(t, f.limiter.calls)
}

func TestPublicChat_RequiredIdentityOnceGivenPasses(t *testing.T) {
	name, email := "An", "an@example.com"
	f := newChatFixture(t, func(f *chatFixture, v *model.Visitor) {
		f.widget.IdentityForm = model.IdentityRequired
		v.Name, v.Email = &name, &email
	})
	_, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.NoError(t, err)
}

func TestPublicChat_OptionalIdentityNeverBlocks(t *testing.T) {
	f := newChatFixture(t, func(f *chatFixture, _ *model.Visitor) { f.widget.IdentityForm = model.IdentityOptional })
	_, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.NoError(t, err)
}

func TestPublicChat_AnErasedVisitorsTokenIsInvalid(t *testing.T) {
	f := &chatFixture{chat: &chatSpy{}, limiter: &scriptedLimiter{}, metrics: &countingMetrics{}}
	w := model.Widget{ID: uuid.New(), AgentID: uuid.New(), TenantID: "org-a", Enabled: true}
	f.svc = NewPublicChatService(PublicChatParams{Widgets: widgetByAgent{widget: w}, Visitors: visitorGetter{err: errors.ErrVisitorNotFound}, Chat: f.chat, Limiter: f.limiter, Metrics: f.metrics, Budget: &budgetSpy{}})
	_, _, err := f.svc.Begin(context.Background(), model.VisitorClaims{TenantID: "org-a", WidgetID: w.ID, AgentID: w.AgentID, VisitorID: "vis_gone"}, chatInput())
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)
	require.Empty(t, f.chat.begun)
}

func TestPublicChat_ATokenOfAnotherWidgetOrADisabledWidgetIsInvalid(t *testing.T) {
	f := newChatFixture(t)
	other := f.claims
	other.WidgetID = uuid.New()
	_, _, err := f.svc.Begin(context.Background(), other, chatInput())
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)

	disabled := newChatFixture(t, func(f *chatFixture, _ *model.Visitor) { f.widget.Enabled = false })
	_, _, err = disabled.svc.Begin(context.Background(), disabled.claims, chatInput())
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)
	require.Empty(t, disabled.chat.begun)
}

func TestPublicChat_StopAndFollowRunAsTheVisitor(t *testing.T) {
	f := newChatFixture(t)
	ctx := tenant.WithID(visitorctx.With(context.Background(), visitorctx.Visitor{ID: f.claims.VisitorID, WidgetID: f.widget.ID}), "org-a")
	run := uuid.New()
	_, err := f.svc.Stop(ctx, run)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{run}, f.chat.stopped)
	visitor, ok := visitorctx.From(f.chat.stopCtx)
	require.True(t, ok)
	require.Equal(t, f.claims.VisitorID, visitor.ID)
	f.svc.Follow(ctx, chatmodel.StartedRun{RunID: run}, func(chatmodel.Event) error { return nil })
	_, ok = visitorctx.From(f.chat.followCtx)
	require.True(t, ok)
}

func TestPublicChat_ASpendCapRefusesBeforeTheRunBegins(t *testing.T) {
	f := newChatFixture(t)
	f.budget.err = errors.ErrWidgetBudgetExceeded.WithDetails(map[string]any{"scope": model.BudgetScopeWidget})
	_, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.ErrorIs(t, err, errors.ErrWidgetBudgetExceeded)
	require.Empty(t, f.chat.begun)
	require.Equal(t, []string{f.claims.VisitorID}, f.budget.visitors)
	require.Equal(t, f.widget.ID, f.budget.widgets[0].ID)
}

func TestPublicChat_ARateLimitedMessageNeverReachesTheSpendCheck(t *testing.T) {
	f := newChatFixture(t)
	f.limiter.verdict = ratelimit.Decision{RetryAfter: time.Second}
	_, _, err := f.svc.Begin(context.Background(), f.claims, chatInput())
	require.ErrorIs(t, err, errors.ErrRateLimited)
	require.Empty(t, f.budget.visitors)
}
