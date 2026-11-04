package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

const (
	visitorHashBytes         = 8
	visitorCursorSeparator   = "|"
	queryCursorField         = "cursor"
	visitorIDPattern         = `^vis_[0-9A-Za-z]{22}$`
	auditActorOperator       = "operator"
	auditActorVisitor        = "visitor"
	auditActionVisitorErased = "widget.visitor.erased"
	auditFieldActor          = "actor"
	auditFieldVisitorHash    = "vidHash"
)

type VisitorRunStopper interface {
	Stop(context.Context, uuid.UUID, time.Time) error
}
type VisitorMessageReader interface {
	ListAll(context.Context, postgres.DBTX, uuid.UUID) ([]convmodel.Message, error)
}
type VisitorService interface {
	List(context.Context, uuid.UUID, string) (model.VisitorPage, error)
	Conversations(context.Context, uuid.UUID, string) ([]model.VisitorConversation, error)
	Transcript(context.Context, uuid.UUID, string, uuid.UUID) (model.VisitorTranscript, error)
	Erase(context.Context, uuid.UUID, string) error
	// EraseSelf is the visitor's own erase (R13); the widget id comes from the verified token and ctx carries its tenant.
	EraseSelf(ctx context.Context, widgetID uuid.UUID, visitorID string) error
}
type VisitorServiceParams struct {
	DB            postgres.DBTX
	Tx            TxRunner
	Widgets       repository.WidgetRepo
	Visitors      repository.VisitorRepo
	Audit         AuditWriter
	Stopper       VisitorRunStopper
	Messages      VisitorMessageReader
	PageSize      int
	FinishTimeout time.Duration
}
type VisitorServiceImpl struct{ VisitorServiceParams }

func NewVisitorService(p VisitorServiceParams) VisitorService { return &VisitorServiceImpl{p} }

func encodeVisitorCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + visitorCursorSeparator + id))
}
func decodeVisitorCursor(cursor string) (time.Time, string, error) {
	invalid := errors.FieldError(queryCursorField, errors.FieldCodeInvalid)
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", invalid
	}
	at, id, ok := strings.Cut(string(raw), visitorCursorSeparator)
	if !ok || !regexp.MustCompile(visitorIDPattern).MatchString(id) {
		return time.Time{}, "", invalid
	}
	parsed, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return time.Time{}, "", invalid
	}
	return parsed, id, nil
}

func (s *VisitorServiceImpl) widget(ctx context.Context, agent uuid.UUID) (model.Widget, error) {
	if err := requireOrg(ctx); err != nil {
		return model.Widget{}, err
	}
	w, err := s.Widgets.GetByAgent(ctx, s.DB, agent)
	return w, errors.Normalize(err)
}
func (s *VisitorServiceImpl) List(ctx context.Context, agent uuid.UUID, cursor string) (model.VisitorPage, error) {
	w, err := s.widget(ctx, agent)
	if err != nil {
		return model.VisitorPage{}, err
	}
	var at *time.Time
	var id string
	if cursor != "" {
		parsed, vid, err := decodeVisitorCursor(cursor)
		if err != nil {
			return model.VisitorPage{}, err
		}
		at, id = &parsed, vid
	}
	items, err := s.Visitors.List(ctx, s.DB, w.ID, at, id, s.PageSize)
	if err != nil {
		return model.VisitorPage{}, errors.Normalize(err)
	}
	page := model.VisitorPage{Items: items}
	if len(items) > s.PageSize {
		page.Items = items[:s.PageSize]
		last := page.Items[len(page.Items)-1]
		next := encodeVisitorCursor(last.LastSeenAt, last.ID)
		page.NextCursor = &next
	}
	return page, nil
}
func (s *VisitorServiceImpl) Conversations(ctx context.Context, agent uuid.UUID, id string) ([]model.VisitorConversation, error) {
	w, err := s.widget(ctx, agent)
	if err != nil {
		return nil, err
	}
	if _, err := s.Visitors.Get(ctx, s.DB, w.ID, id, false); err != nil {
		return nil, errors.Normalize(err)
	}
	items, err := s.Visitors.Conversations(ctx, s.DB, w.ID, id)
	return items, errors.Normalize(err)
}
func (s *VisitorServiceImpl) Transcript(ctx context.Context, agent uuid.UUID, id string, cid uuid.UUID) (model.VisitorTranscript, error) {
	w, err := s.widget(ctx, agent)
	if err != nil {
		return model.VisitorTranscript{}, err
	}
	result, err := s.Visitors.Transcript(ctx, s.DB, w.ID, id, cid)
	if err != nil {
		return model.VisitorTranscript{}, errors.Normalize(err)
	}
	result.Messages, err = s.Messages.ListAll(ctx, s.DB, cid)
	return result, errors.Normalize(err)
}
func (s *VisitorServiceImpl) Erase(ctx context.Context, agent uuid.UUID, id string) error {
	w, err := s.widget(ctx, agent)
	if err != nil {
		return err
	}
	return s.erase(ctx, w.ID, id, auditActorOperator)
}

func (s *VisitorServiceImpl) EraseSelf(ctx context.Context, widgetID uuid.UUID, id string) error {
	return s.erase(ctx, widgetID, id, auditActorVisitor)
}

func (s *VisitorServiceImpl) erase(ctx context.Context, widgetID uuid.UUID, id, actor string) error {
	err := s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		// The visitor lock serializes session refresh and erase; its FK also fences new conversations.
		if _, err := s.Visitors.Get(ctx, tx, widgetID, id, true); err != nil {
			return err
		}
		runs, err := s.Visitors.Running(ctx, tx, widgetID, id)
		if err != nil {
			return err
		}
		for _, run := range runs {
			if err := s.Stopper.Stop(ctx, run.ID, run.DeadlineAt.Add(s.FinishTimeout)); err != nil {
				return err
			}
		}
		if err := s.Visitors.Erase(ctx, tx, widgetID, id); err != nil {
			return err
		}
		hash := sha256.Sum256([]byte(id))
		return s.Audit.Record(ctx, tx, audit.Event{Actor: actor, Action: auditActionVisitorErased, TargetType: auditTargetWidget, TargetID: widgetID.String(), Metadata: map[string]any{auditFieldActor: actor, auditFieldVisitorHash: hex.EncodeToString(hash[:visitorHashBytes])}})
	})
	return errors.Normalize(err)
}
