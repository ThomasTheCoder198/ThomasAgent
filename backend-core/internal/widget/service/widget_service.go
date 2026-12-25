package service

import (
	"context"
	stderrors "errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

const retentionDay = 24 * time.Hour

// AgentReader checks that an Agent exists in the tenant (rule 2: declared by the consumer; the agent lookup answers
// AGENT_NOT_FOUND for another org's id).
type AgentReader interface {
	Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error)
}

// TxRunner opens the transaction a write runs in; postgres.Transactor implements it.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// AuditWriter records an audit row in the caller's transaction; audit.Writer implements it.
type AuditWriter interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

// WidgetService is the operator's widget registry: one widget per Agent, created by the first PUT (R2, R4, OD-2).
type WidgetService interface {
	Get(ctx context.Context, agentID uuid.UUID) (model.WidgetView, error)
	// Put creates the widget with a new key, or replaces its settings and keeps the key.
	Put(ctx context.Context, agentID uuid.UUID, in model.WidgetInput) (model.WidgetView, error)
	RotateKey(ctx context.Context, agentID uuid.UUID) (model.WidgetView, error)
	// Delete returns how many widget conversations went with the widget.
	Delete(ctx context.Context, agentID uuid.UUID) (int, error)
}

// WidgetServiceParams groups the collaborators of NewWidgetService; Random is crypto/rand.Reader and Now is time.Now
// in production.
type WidgetServiceParams struct {
	DB      postgres.DBTX
	Tx      TxRunner
	Widgets repository.WidgetRepo
	Agents  AgentReader
	Audit   AuditWriter
	Cfg     config.WidgetConfig
	Random  io.Reader
	Now     func() time.Time
}

type WidgetServiceImpl struct {
	WidgetServiceParams
}

func NewWidgetService(params WidgetServiceParams) WidgetService {
	return &WidgetServiceImpl{WidgetServiceParams: params}
}

// requireOrg returns the org in ctx. The platform tenant has no widgets (a CHECK refuses them), and answering
// WIDGET_NOT_FOUND keeps it indistinguishable from an org without one.
func requireOrg(ctx context.Context) error {
	id, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if id == tenant.PlatformID {
		return errors.ErrWidgetNotFound
	}
	return nil
}

func (s *WidgetServiceImpl) Get(ctx context.Context, agentID uuid.UUID) (model.WidgetView, error) {
	if err := requireOrg(ctx); err != nil {
		return model.WidgetView{}, err
	}
	widget, err := s.Widgets.GetByAgent(ctx, s.DB, agentID)
	if err != nil {
		return model.WidgetView{}, errors.Normalize(err)
	}
	return s.view(ctx, widget)
}

func (s *WidgetServiceImpl) Put(ctx context.Context, agentID uuid.UUID, in model.WidgetInput) (model.WidgetView, error) {
	if err := requireOrg(ctx); err != nil {
		return model.WidgetView{}, err
	}
	if err := model.NormalizeInput(&in, model.InputLimits{MaxOrigins: s.Cfg.MaxOrigins, MaxGreetingRunes: s.Cfg.MaxGreetingRunes, DevHTTPHosts: s.Cfg.DevHTTPHosts}); err != nil {
		return model.WidgetView{}, err
	}
	// The Agent check calls another service, so it runs before the transaction takes the widget row lock.
	if _, err := s.Agents.Get(ctx, agentID); err != nil {
		return model.WidgetView{}, errors.Normalize(err)
	}
	var saved model.Widget
	err := s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, err := s.Widgets.GetByAgentForUpdate(ctx, tx, agentID)
		switch {
		case stderrors.Is(err, errors.ErrWidgetNotFound):
			saved, err = s.create(ctx, tx, agentID, in)
			return err
		case err != nil:
			return err
		}
		saved, err = s.Widgets.Update(ctx, tx, current.Apply(in, s.defaultRetentionDays()))
		if err != nil {
			return err
		}
		return s.Audit.Record(ctx, tx, audit.Event{Actor: audit.ActorOwner, Action: auditActionUpdated, TargetType: auditTargetWidget,
			TargetID: saved.ID.String(), Metadata: map[string]any{auditFieldAgentID: agentID.String(), auditFieldChanged: model.ChangedFields(current, saved)}})
	})
	if err != nil {
		return model.WidgetView{}, errors.Normalize(err)
	}
	return s.view(ctx, saved)
}

func (s *WidgetServiceImpl) create(ctx context.Context, tx pgx.Tx, agentID uuid.UUID, in model.WidgetInput) (model.Widget, error) {
	key, err := model.NewPublicKey(s.Random)
	if err != nil {
		return model.Widget{}, errors.ErrInternalError.WithCause(err)
	}
	created, err := s.Widgets.Insert(ctx, tx, model.Widget{ID: uuid.New(), AgentID: agentID, PublicKey: key}.Apply(in, s.defaultRetentionDays()))
	if err != nil {
		return model.Widget{}, err
	}
	return created, s.Audit.Record(ctx, tx, audit.Event{Actor: audit.ActorOwner, Action: auditActionCreated, TargetType: auditTargetWidget,
		TargetID: created.ID.String(), Metadata: map[string]any{auditFieldAgentID: agentID.String()}})
}

func (s *WidgetServiceImpl) RotateKey(ctx context.Context, agentID uuid.UUID) (model.WidgetView, error) {
	if err := requireOrg(ctx); err != nil {
		return model.WidgetView{}, err
	}
	var rotated model.Widget
	err := s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, err := s.Widgets.GetByAgentForUpdate(ctx, tx, agentID)
		if err != nil {
			return err
		}
		key, err := model.NewPublicKey(s.Random)
		if err != nil {
			return errors.ErrInternalError.WithCause(err)
		}
		if rotated, err = s.Widgets.UpdateKey(ctx, tx, current.ID, key); err != nil {
			return err
		}
		// The keys stay out of the audit row: the old one is dead and the new one is read through the API.
		return s.Audit.Record(ctx, tx, audit.Event{Actor: audit.ActorOwner, Action: auditActionKeyRotated, TargetType: auditTargetWidget,
			TargetID: rotated.ID.String(), Metadata: map[string]any{auditFieldAgentID: agentID.String()}})
	})
	if err != nil {
		return model.WidgetView{}, errors.Normalize(err)
	}
	return s.view(ctx, rotated)
}

func (s *WidgetServiceImpl) Delete(ctx context.Context, agentID uuid.UUID) (int, error) {
	if err := requireOrg(ctx); err != nil {
		return 0, err
	}
	var removed int
	err := s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, err := s.Widgets.GetByAgentForUpdate(ctx, tx, agentID)
		if err != nil {
			return err
		}
		if removed, err = s.Widgets.CountConversations(ctx, tx, current.ID); err != nil {
			return err
		}
		if err := s.Widgets.Delete(ctx, tx, current.ID); err != nil {
			return err
		}
		return s.Audit.Record(ctx, tx, audit.Event{Actor: audit.ActorOwner, Action: auditActionDeleted, TargetType: auditTargetWidget,
			TargetID: current.ID.String(), Metadata: map[string]any{auditFieldAgentID: agentID.String(), auditFieldRemovedConversations: removed}})
	})
	return removed, errors.Normalize(err)
}

// utcDay is the start of the UTC day t falls in.
func utcDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// view adds the derived fields. "Today" is the UTC day, like every budget in core (D3).
func (s *WidgetServiceImpl) view(ctx context.Context, widget model.Widget) (model.WidgetView, error) {
	spend, err := s.Widgets.SpendSince(ctx, s.DB, widget.ID, utcDay(s.Now()))
	if err != nil {
		return model.WidgetView{}, errors.Normalize(err)
	}
	return model.WidgetView{Widget: widget, EmbedSnippet: model.EmbedSnippet(s.Cfg.PublicOrigin, widget.PublicKey), TodaySpendUSD: spend}, nil
}

func (s *WidgetServiceImpl) defaultRetentionDays() int {
	return int(s.Cfg.RetentionDefault / retentionDay)
}
