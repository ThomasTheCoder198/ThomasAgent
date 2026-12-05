package service

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/google/uuid"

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

const (
	// Limit names of the chat route (R8); they are also the `limit` label of core_widget_rate_limited_total.
	LimitMessageVisitorMinute = "message_visitor_minute"
	LimitMessageVisitorDay    = "message_visitor_day"
	LimitMessageIPMinute      = "message_ip"
	limitWindowDay            = 24 * time.Hour
)

// ChatRunner is the part of chat/service.ChatService the public chat uses (the consumer declares it, rule 2); the
// widget never reaches into the run's internals (R1).
type ChatRunner interface {
	Begin(ctx context.Context, req chatmodel.ChatRequest) (chatmodel.StartedRun, error)
	Follow(ctx context.Context, run chatmodel.StartedRun, emit func(chatmodel.Event) error)
	Stop(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error)
}

// PublicChatInput is what a visitor's message carries: nothing about the widget, Agent, visitor or tenant, which all
// come from the verified token.
type PublicChatInput struct {
	// ConversationID is nil for a new conversation; a given id must be the visitor's own.
	ConversationID *uuid.UUID
	Message        chatmodel.UserMessage
	ClientIP       string
	Lang           errors.Lang
}

// PublicChatService is the visitor's chat: the checks of R8 around the one chat service every channel shares.
type PublicChatService interface {
	// Begin makes every pre-run check (identity, rate limits, then the spend caps (R14), then the chat service's own: model, one running
	// run per visitor) and starts the run. Every failure comes before any stream exists. The second result is the
	// widget's citation visibility as it is now, which the live stream filter needs.
	Begin(ctx context.Context, claims model.VisitorClaims, in PublicChatInput) (chatmodel.StartedRun, model.CitationVisibility, error)
	Follow(ctx context.Context, run chatmodel.StartedRun, emit func(chatmodel.Event) error)
	// Stop stops a run of the visitor in ctx; a run of anyone else is NOT_FOUND.
	Stop(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error)
}

type PublicChatParams struct {
	DB       postgres.DBTX
	Widgets  repository.WidgetRepo
	Visitors repository.VisitorRepo
	Chat     ChatRunner
	Limiter  ratelimit.Limiter
	Budget   WidgetBudget
	Metrics  PublicMetrics
	Cfg      config.WidgetConfig
}

type PublicChatServiceImpl struct{ PublicChatParams }

func NewPublicChatService(p PublicChatParams) PublicChatService { return &PublicChatServiceImpl{p} }

func (s *PublicChatServiceImpl) Begin(ctx context.Context, c model.VisitorClaims, in PublicChatInput) (chatmodel.StartedRun, model.CitationVisibility, error) {
	ctx = visitorctx.With(tenant.WithID(ctx, c.TenantID), visitorctx.Visitor{ID: c.VisitorID, WidgetID: c.WidgetID, SessionID: c.SessionID})
	widget, err := s.checkIdentity(ctx, c)
	if err != nil {
		return chatmodel.StartedRun{}, "", err
	}
	if err := s.spendLimits(ctx, c, in.ClientIP); err != nil {
		return chatmodel.StartedRun{}, "", err
	}
	// After the rate limits, so a visitor hammering a capped widget does not turn each message into ledger sums.
	if err := s.Budget.Check(ctx, widget, c.VisitorID); err != nil {
		return chatmodel.StartedRun{}, "", err
	}
	req := chatmodel.ChatRequest{
		Channel: chatmodel.ChannelWidget, WidgetID: &c.WidgetID, AgentID: &c.AgentID, VisitorID: c.VisitorID, SessionID: c.SessionID,
		Trigger: chatmodel.TriggerSubmit, Message: in.Message, Lang: in.Lang,
	}
	if in.ConversationID != nil {
		req.ConversationID = *in.ConversationID
	}
	started, err := s.Chat.Begin(ctx, req)
	return started, widget.CitationVisibility, err
}

// checkIdentity re-reads the widget and the visitor, so a rotated key, a disabled widget or an erased visitor ends the
// token's life at once (R5, R6), and applies the identity form of the widget as it is now.
func (s *PublicChatServiceImpl) checkIdentity(ctx context.Context, c model.VisitorClaims) (model.Widget, error) {
	w, err := s.Widgets.GetByAgent(ctx, s.DB, c.AgentID)
	if stderrors.Is(err, errors.ErrWidgetNotFound) || (err == nil && (!w.Enabled || w.ID != c.WidgetID)) {
		return model.Widget{}, errors.ErrVisitorTokenInvalid
	}
	if err != nil {
		return model.Widget{}, errors.Normalize(err)
	}
	visitor, err := s.Visitors.Get(ctx, s.DB, c.WidgetID, c.VisitorID, false)
	if stderrors.Is(err, errors.ErrVisitorNotFound) {
		return model.Widget{}, errors.ErrVisitorTokenInvalid
	}
	if err != nil {
		return model.Widget{}, errors.Normalize(err)
	}
	if w.IdentityForm == model.IdentityRequired && !visitor.HasIdentity() {
		return model.Widget{}, errors.ErrVisitorIdentityRequired
	}
	return w, nil
}

// spendLimits is R8 for one message: per visitor per minute and per day, then per IP per minute. The first refusal ends
// it, so a blocked visitor does not also drain the IP's budget.
func (s *PublicChatServiceImpl) spendLimits(ctx context.Context, c model.VisitorClaims, ip string) error {
	for _, spend := range []struct {
		limit    ratelimit.Limit
		identity string
	}{
		{ratelimit.Limit{Name: LimitMessageVisitorMinute, Max: s.Cfg.MessagesPerVisitorPerMinute, Window: limitWindowMinute}, c.VisitorID},
		{ratelimit.Limit{Name: LimitMessageVisitorDay, Max: s.Cfg.MessagesPerVisitorPerDay, Window: limitWindowDay}, c.VisitorID},
		{ratelimit.Limit{Name: LimitMessageIPMinute, Max: s.Cfg.MessagesPerIPPerMinute, Window: limitWindowMinute}, ip},
	} {
		if err := spendLimit(ctx, s.Limiter, s.Metrics, spend.limit, spend.identity); err != nil {
			return err
		}
	}
	return nil
}

func (s *PublicChatServiceImpl) Follow(ctx context.Context, run chatmodel.StartedRun, emit func(chatmodel.Event) error) {
	s.Chat.Follow(ctx, run, emit)
}

func (s *PublicChatServiceImpl) Stop(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error) {
	status, err := s.Chat.Stop(ctx, runID)
	return status, errors.Normalize(err)
}
