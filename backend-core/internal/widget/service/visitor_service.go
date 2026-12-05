package service

import (
	"context"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

var visitorIDRe = regexp.MustCompile(visitorIDPattern)

const (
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
	convservice.MessagePageReader
	ListLatest(context.Context, postgres.DBTX, uuid.UUID, int) ([]convmodel.Message, error)
}
type VisitorService interface {
	TranscriptMessages(context.Context, uuid.UUID, string, uuid.UUID, pagination.Params) (pagination.Page[convmodel.Message], error)
	PublicConversations(context.Context, model.VisitorClaims, pagination.Params) (pagination.Page[model.VisitorConversation], error)
	PublicTranscript(context.Context, model.VisitorClaims, uuid.UUID) (model.VisitorTranscript, error)
	PublicMessages(context.Context, model.VisitorClaims, uuid.UUID, pagination.Params) (pagination.Page[convmodel.Message], error)
	// PublicSourcePreview is the viewer widget's evidence preview of source n of the visitor's own conversation (R10).
	PublicSourcePreview(ctx context.Context, claims model.VisitorClaims, conversationID uuid.UUID, n int) (model.SourcePreview, error)
	List(ctx context.Context, agent uuid.UUID, params pagination.Params) (pagination.Page[model.Visitor], error)
	Conversations(ctx context.Context, agent uuid.UUID, visitorID string, params pagination.Params) (pagination.Page[model.VisitorConversation], error)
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
	Previews      SourcePreviewer
	FinishTimeout time.Duration
	HistoryLimit  int
	// ScanLimit bounds how many of a conversation's latest messages the preview searches for the cited source.
	ScanLimit int
}
type VisitorServiceImpl struct{ VisitorServiceParams }

func NewVisitorService(p VisitorServiceParams) VisitorService { return &VisitorServiceImpl{p} }

// decodeVisitorCursor reads a visitors cursor; its id is a visitor id, which core generated, never client text.
func decodeVisitorCursor(cursor string) (time.Time, string, error) {
	at, id, err := pagination.DecodeTime(cursor)
	if err != nil {
		return time.Time{}, "", err
	}
	if !visitorIDRe.MatchString(id) {
		return time.Time{}, "", errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
	}
	return at, id, nil
}

func (s *VisitorServiceImpl) widget(ctx context.Context, agent uuid.UUID) (model.Widget, error) {
	if err := requireOrg(ctx); err != nil {
		return model.Widget{}, err
	}
	w, err := s.Widgets.GetByAgent(ctx, s.DB, agent)
	return w, errors.Normalize(err)
}
func (s *VisitorServiceImpl) List(ctx context.Context, agent uuid.UUID, params pagination.Params) (pagination.Page[model.Visitor], error) {
	w, err := s.widget(ctx, agent)
	if err != nil {
		return pagination.Page[model.Visitor]{}, err
	}
	var at *time.Time
	var id string
	if params.Cursor != "" {
		parsed, vid, err := decodeVisitorCursor(params.Cursor)
		if err != nil {
			return pagination.Page[model.Visitor]{}, err
		}
		at, id = &parsed, vid
	}
	items, err := s.Visitors.List(ctx, s.DB, w.ID, at, id, params.Fetch())
	if err != nil {
		return pagination.Page[model.Visitor]{}, errors.Normalize(err)
	}
	return pagination.Trim(items, params, func(v model.Visitor) string { return pagination.EncodeTime(v.LastSeenAt, v.ID) }), nil
}
func (s *VisitorServiceImpl) Conversations(ctx context.Context, agent uuid.UUID, id string, params pagination.Params) (pagination.Page[model.VisitorConversation], error) {
	return s.conversations(ctx, agent, id, nil, params)
}

// conversations lists a visitor's conversations; session nil is the operator's view of every page session.
func (s *VisitorServiceImpl) conversations(ctx context.Context, agent uuid.UUID, id string, session *uuid.UUID, params pagination.Params) (pagination.Page[model.VisitorConversation], error) {
	w, err := s.widget(ctx, agent)
	if err != nil {
		return pagination.Page[model.VisitorConversation]{}, err
	}
	if _, err := s.Visitors.Get(ctx, s.DB, w.ID, id, false); err != nil {
		return pagination.Page[model.VisitorConversation]{}, errors.Normalize(err)
	}
	var at *time.Time
	var after string
	if params.Cursor != "" {
		parsed, cid, err := pagination.DecodeTime(params.Cursor)
		if err != nil {
			return pagination.Page[model.VisitorConversation]{}, err
		}
		if _, err := uuid.Parse(cid); err != nil {
			return pagination.Page[model.VisitorConversation]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
		at, after = &parsed, cid
	}
	items, err := s.Visitors.Conversations(ctx, s.DB, w.ID, id, session, at, after, params.Fetch())
	if err != nil {
		return pagination.Page[model.VisitorConversation]{}, errors.Normalize(err)
	}
	return pagination.Trim(items, params, func(c model.VisitorConversation) string { return pagination.EncodeTime(c.UpdatedAt, c.ID.String()) }), nil
}
func (s *VisitorServiceImpl) Transcript(ctx context.Context, agent uuid.UUID, id string, cid uuid.UUID) (model.VisitorTranscript, error) {
	return s.transcript(ctx, agent, id, nil, cid)
}

func (s *VisitorServiceImpl) transcript(ctx context.Context, agent uuid.UUID, id string, session *uuid.UUID, cid uuid.UUID) (model.VisitorTranscript, error) {
	w, err := s.widget(ctx, agent)
	if err != nil {
		return model.VisitorTranscript{}, err
	}
	result, err := s.Visitors.Transcript(ctx, s.DB, w.ID, id, session, cid)
	if err != nil {
		return model.VisitorTranscript{}, errors.Normalize(err)
	}
	result.Messages, err = s.Messages.ListLatest(ctx, s.DB, cid, s.HistoryLimit)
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
		return s.Audit.Record(ctx, tx, audit.Event{Actor: actor, Action: auditActionVisitorErased, TargetType: auditTargetWidget, TargetID: widgetID.String(), Metadata: map[string]any{auditFieldActor: actor, auditFieldVisitorHash: visitorctx.Hash(id)}})
	})
	return errors.Normalize(err)
}

func (s *VisitorServiceImpl) TranscriptMessages(ctx context.Context, agent uuid.UUID, visitorID string, conversationID uuid.UUID, params pagination.Params) (pagination.Page[convmodel.Message], error) {
	widget, err := s.widget(ctx, agent)
	if err != nil {
		return pagination.Page[convmodel.Message]{}, err
	}
	return s.readMessages(ctx, widget.ID, visitorID, nil, conversationID, params)
}
func (s *VisitorServiceImpl) readMessages(ctx context.Context, widgetID uuid.UUID, visitorID string, session *uuid.UUID, conversationID uuid.UUID, params pagination.Params) (pagination.Page[convmodel.Message], error) {
	if _, err := s.Visitors.Transcript(ctx, s.DB, widgetID, visitorID, session, conversationID); err != nil {
		return pagination.Page[convmodel.Message]{}, errors.Normalize(err)
	}
	return convservice.ReadMessagePage(ctx, s.DB, s.Messages, conversationID, params)
}
func (s *VisitorServiceImpl) PublicConversations(ctx context.Context, claims model.VisitorClaims, params pagination.Params) (pagination.Page[model.VisitorConversation], error) {
	return s.conversations(ctx, claims.AgentID, claims.VisitorID, &claims.SessionID, params)
}
func (s *VisitorServiceImpl) PublicTranscript(ctx context.Context, claims model.VisitorClaims, id uuid.UUID) (model.VisitorTranscript, error) {
	widget, err := s.widget(ctx, claims.AgentID)
	if err != nil {
		return model.VisitorTranscript{}, err
	}
	if widget.ID != claims.WidgetID {
		return model.VisitorTranscript{}, errors.ErrConversationNotFound
	}
	transcript, err := s.transcript(ctx, claims.AgentID, claims.VisitorID, &claims.SessionID, id)
	transcript.CitationVisibility = widget.CitationVisibility
	return transcript, err
}
func (s *VisitorServiceImpl) PublicMessages(ctx context.Context, claims model.VisitorClaims, id uuid.UUID, params pagination.Params) (pagination.Page[convmodel.Message], error) {
	widget, err := s.widget(ctx, claims.AgentID)
	if err != nil {
		return pagination.Page[convmodel.Message]{}, err
	}
	if widget.ID != claims.WidgetID {
		return pagination.Page[convmodel.Message]{}, errors.ErrConversationNotFound
	}
	page, err := s.readMessages(ctx, claims.WidgetID, claims.VisitorID, &claims.SessionID, id, params)
	page.Items = model.FilterMessages(page.Items, widget.CitationVisibility)
	return page, err
}

// SourcePreviewer is the ragx call the viewer's preview needs (the consumer declares it, rule 2); the tenant comes from ctx.
type SourcePreviewer interface {
	FilePreview(ctx context.Context, kbID, fileID uuid.UUID) (ragx.FilePreview, error)
}

// PublicSourcePreview answers 404 for a snippet widget, for a conversation that is not the visitor's, and for a source
// the conversation never stored. The KB and file come from the stored locator, so the visitor cannot name either.
func (s *VisitorServiceImpl) PublicSourcePreview(ctx context.Context, claims model.VisitorClaims, id uuid.UUID, n int) (model.SourcePreview, error) {
	widget, err := s.widget(ctx, claims.AgentID)
	if err != nil {
		return model.SourcePreview{}, err
	}
	if widget.ID != claims.WidgetID {
		return model.SourcePreview{}, errors.ErrConversationNotFound
	}
	if _, err := s.Visitors.Transcript(ctx, s.DB, claims.WidgetID, claims.VisitorID, &claims.SessionID, id); err != nil {
		return model.SourcePreview{}, errors.Normalize(err)
	}
	if widget.CitationVisibility != model.CitationViewer {
		return model.SourcePreview{}, errors.ErrNotFound
	}
	messages, err := s.Messages.ListLatest(ctx, s.DB, id, s.ScanLimit)
	if err != nil {
		return model.SourcePreview{}, errors.Normalize(err)
	}
	ref, ok := model.FindSource(messages, n)
	if !ok {
		return model.SourcePreview{}, errors.ErrNotFound
	}
	preview, err := s.Previews.FilePreview(ctx, ref.KBID, ref.FileID)
	if err != nil {
		return model.SourcePreview{}, errors.Normalize(err)
	}
	return model.SourcePreview{Preview: preview, BlockIDs: ref.BlockIDs}, nil
}
