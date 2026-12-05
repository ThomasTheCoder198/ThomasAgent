// Package service holds the attachment rules: who may touch a conversation's files, the upload limits, the reads that
// combine core's row with ragx's status, and the purge of expired files.
package service

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/convaccess"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

const (
	auditActorOwner        = "owner"
	auditActionSavedToKB   = "attachment.saved_to_kb"
	auditTargetAttachment  = "chat_attachment"
	auditFieldConversation = "conversationId"
	auditFieldKB           = "kbId"
	auditFieldFile         = "fileId"

	logCleanupFailed = "chat attachment cleanup after a failed presign failed"
	logDeleteLater   = "chat attachment delete left to the purge job"
	fieldAttachment  = "attachment_id"
)

// AttachmentService is the API side of chat attachments. Every writing method first proves the conversation is the
// caller's (R1): another user's conversation, existing or not yet created, is CONVERSATION_NOT_FOUND and no ragx call
// is made. The reads (Get, List, Image, Content) also accept another user's conversation for a holder of
// conversations.read, except the platform admin's, which stays CONVERSATION_NOT_FOUND.
type AttachmentService interface {
	Content(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.Preview, error)
	Image(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.Image, error)
	Presign(ctx context.Context, conversationID uuid.UUID, in model.UploadInput) (model.Upload, error)
	Confirm(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.View, error)
	Get(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.View, error)
	List(ctx context.Context, conversationID uuid.UUID, params pagination.Params) (pagination.Page[model.View], error)
	Delete(ctx context.Context, conversationID, attachmentID uuid.UUID) error
	SaveToKB(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.SavedToKB, error)
}

// RagxAttachments is the part of ragx.Caller the attachment service uses (the consumer declares it, rule 2).
type RagxAttachments interface {
	PresignAttachment(ctx context.Context, conversationID uuid.UUID, in ragx.AttachmentUploadInput) (ragx.ChatAttachmentUpload, error)
	ConfirmAttachment(ctx context.Context, conversationID, attachmentID uuid.UUID) (ragx.ChatAttachment, error)
	AttachmentStatus(ctx context.Context, conversationID, attachmentID uuid.UUID) (ragx.ChatAttachment, error)
	AttachmentContent(ctx context.Context, conversationID, attachmentID uuid.UUID) (ragx.AttachmentContent, error)
	AttachmentImage(ctx context.Context, conversationID, attachmentID uuid.UUID, maxBytes int64) ([]byte, error)
	DeleteAttachment(ctx context.Context, conversationID, attachmentID uuid.UUID) error
	CopyAttachmentToKB(ctx context.Context, conversationID, kbID, attachmentID uuid.UUID) (ragx.KbFile, error)
}

// AgentReader reads the conversation's Agent for its KB; the agent service implements it.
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

// PrincipalReader loads the acting principal (declared by its consumer, rule 2). Nil, or a context without a principal,
// leaves every method owner-only.
type PrincipalReader interface {
	Principal(ctx context.Context) (membermodel.Principal, error)
}

type Deps struct {
	// Principals is optional.
	Principals PrincipalReader
	DB         postgres.DBTX
	Tx         TxRunner
	Repo       repository.AttachmentRepo
	Ragx       RagxAttachments
	Agents     AgentReader
	Audit      AuditWriter
	Config     config.AttachmentConfig
	Log        *slog.Logger
	Now        func() time.Time
	// NewID makes an attachment id; tests fix it.
	NewID func() uuid.UUID
}

type AttachmentServiceImpl struct{ deps Deps }

func NewAttachmentService(deps Deps) AttachmentService {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.NewID == nil {
		deps.NewID = uuid.New
	}
	return &AttachmentServiceImpl{deps: deps}
}

// isGone reports ragx's ATTACHMENT_NOT_FOUND: the file was removed there (its own sweep), so core treats it as expired.
func isGone(err error) bool {
	return err != nil && errors.CodeOf(err) == errors.CodeAttachmentNotFound
}

func callerID(ctx context.Context) (uuid.UUID, error) {
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok || user.ID == uuid.Nil {
		return uuid.Nil, errors.ErrUnauthenticated
	}
	return user.ID, nil
}

// access is what a call may do with a conversation: only the owner's, or also another reader's.
type access int

const (
	// ownerOnly is every write: only the creator of the conversation touches its files, the admin included.
	ownerOnly access = iota
	// readOthers is a read by a holder of conversations.read, who may open anyone's but the platform admin's.
	readOthers
)

// readAccess is the access of a read: wider only for a holder of conversations.read.
func (s *AttachmentServiceImpl) readAccess(ctx context.Context) access {
	if convaccess.Holds(ctx, s.deps.Principals, permission.ConversationsRead) {
		return readOthers
	}
	return ownerOnly
}

// authorize proves the conversation belongs to the caller, or, with readOthers, may be read by them. A conversation that
// exists must be an app conversation; one that does not exist yet is only the caller's if the attachments already under
// that id are theirs. Every refusal is CONVERSATION_NOT_FOUND, so a guessed id tells nothing.
func (s *AttachmentServiceImpl) authorize(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, mode access) (uuid.UUID, model.ConversationRef, bool, error) {
	user, err := callerID(ctx)
	if err != nil {
		return uuid.Nil, model.ConversationRef{}, false, err
	}
	ref, exists, err := s.deps.Repo.ConversationRef(ctx, db, conversationID)
	if err != nil {
		return uuid.Nil, model.ConversationRef{}, false, errors.Normalize(err)
	}
	if exists {
		if !mayOpen(ref, user, mode) {
			return uuid.Nil, model.ConversationRef{}, false, errors.ErrConversationNotFound
		}
		return user, ref, true, nil
	}
	first, found, err := s.deps.Repo.FirstOwner(ctx, db, conversationID)
	if err != nil {
		return uuid.Nil, model.ConversationRef{}, false, errors.Normalize(err)
	}
	if found && first != user {
		return uuid.Nil, model.ConversationRef{}, false, errors.ErrConversationNotFound
	}
	return user, model.ConversationRef{}, false, nil
}

// mayOpen: an app conversation that is the caller's or, for a read by a holder of conversations.read, anyone's but the
// platform admin's.
func mayOpen(ref model.ConversationRef, user uuid.UUID, mode access) bool {
	if ref.Channel != convmodel.ChannelApp {
		return false
	}
	return ref.UserID == user || (mode == readOthers && !ref.OwnerIsAdmin)
}

// validate checks the presign input without echoing it, then returns the media type of the extension.
func (s *AttachmentServiceImpl) validate(in model.UploadInput) (string, error) {
	name := strings.TrimSpace(in.Name)
	switch {
	case name == "":
		return "", errors.FieldError(model.FieldName, errors.FieldCodeRequired)
	case utf8.RuneCountInString(name) > model.NameMaxRunes || strings.ContainsAny(name, "/\\\x00"):
		return "", errors.FieldError(model.FieldName, errors.FieldCodeInvalid)
	case in.SizeBytes < 1:
		return "", errors.FieldError(model.FieldSizeBytes, errors.FieldCodeInvalid)
	case in.SizeBytes > s.deps.Config.MaxFileBytes:
		return "", errors.FieldError(model.FieldSizeBytes, errors.FieldCodeTooLarge)
	}
	mediaType, ok := model.MediaTypeFor(name)
	if !ok {
		return "", errors.ErrUnsupportedMediaType
	}
	return mediaType, nil
}

func (s *AttachmentServiceImpl) Presign(ctx context.Context, conversationID uuid.UUID, in model.UploadInput) (model.Upload, error) {
	mediaType, err := s.validate(in)
	if err != nil {
		return model.Upload{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	var row model.Attachment
	err = s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		if err := s.deps.Repo.LockConversation(ctx, tx, conversationID); err != nil {
			return err
		}
		user, _, _, err := s.authorize(ctx, tx, conversationID, ownerOnly)
		if err != nil {
			return err
		}
		count, err := s.deps.Repo.CountLive(ctx, tx, conversationID)
		if err != nil {
			return err
		}
		if count >= s.deps.Config.MaxPerConversation {
			return errors.ErrAttachmentLimitReached.WithDetails(map[string]any{model.DetailScope: model.ScopeConversation})
		}
		row = model.Attachment{ID: s.deps.NewID(), ConversationID: conversationID, UserID: user, Name: in.Name, MediaType: mediaType, SizeBytes: in.SizeBytes}
		return s.deps.Repo.Insert(ctx, tx, row)
	})
	if err != nil {
		return model.Upload{}, errors.Normalize(err)
	}
	ticket, err := s.deps.Ragx.PresignAttachment(ctx, conversationID, ragx.AttachmentUploadInput{AttachmentId: row.ID, Name: row.Name, SizeBytes: int(row.SizeBytes)})
	if err != nil {
		// A row ragx never saw would use up the conversation's limit until the purge; drop it now.
		s.cleanup(ctx, row)
		return model.Upload{}, err
	}
	row.CreatedAt = s.deps.Now()
	return model.Upload{View: s.view(row, ticket.Attachment), URL: ticket.Upload.Url, Fields: ticket.Upload.Fields, ExpiresAt: ticket.ExpiresAt}, nil
}

// cleanup removes a row after a failed presign; the purge job would do it later anyway, so a failure here is a warning.
func (s *AttachmentServiceImpl) cleanup(ctx context.Context, row model.Attachment) {
	err := s.deps.Tx.WithTransaction(context.WithoutCancel(ctx), func(tx pgx.Tx) error {
		return s.deps.Repo.MarkDeleteRequested(ctx, tx, row.ConversationID, row.ID)
	})
	if err != nil {
		s.deps.Log.WarnContext(ctx, logCleanupFailed, fieldAttachment, row.ID.String(), logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
}

func (s *AttachmentServiceImpl) Confirm(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.View, error) {
	row, err := s.load(ctx, conversationID, attachmentID, ownerOnly)
	if err != nil {
		return model.View{}, err
	}
	if s.expired(row) {
		return model.View{}, errors.ErrAttachmentNotFound
	}
	info, err := s.deps.Ragx.ConfirmAttachment(ctx, conversationID, attachmentID)
	if err != nil {
		return model.View{}, err
	}
	return s.view(row, info), nil
}

// load proves the conversation is the caller's (or readable by them, per mode), then reads the attachment, which must
// belong to the conversation's owner.
func (s *AttachmentServiceImpl) load(ctx context.Context, conversationID, attachmentID uuid.UUID, mode access) (model.Attachment, error) {
	user, ref, exists, err := s.authorize(ctx, s.deps.DB, conversationID, mode)
	if err != nil {
		return model.Attachment{}, err
	}
	row, err := s.deps.Repo.Get(ctx, s.deps.DB, conversationID, attachmentID)
	if err != nil {
		return model.Attachment{}, errors.Normalize(err)
	}
	owner := user
	if exists {
		owner = ref.UserID
	}
	if row.UserID != owner {
		return model.Attachment{}, errors.ErrAttachmentNotFound
	}
	return row, nil
}

func (s *AttachmentServiceImpl) expired(row model.Attachment) bool {
	return !row.CreatedAt.Add(s.deps.Config.Retention).After(s.deps.Now())
}

func (s *AttachmentServiceImpl) Get(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.View, error) {
	row, err := s.load(ctx, conversationID, attachmentID, s.readAccess(ctx))
	if err != nil {
		return model.View{}, err
	}
	return s.read(ctx, row)
}

// read shows one row: past its retention it is expired without a ragx call, and a file ragx no longer has is expired too.
func (s *AttachmentServiceImpl) read(ctx context.Context, row model.Attachment) (model.View, error) {
	if s.expired(row) {
		return s.expiredView(row), nil
	}
	info, err := s.deps.Ragx.AttachmentStatus(ctx, row.ConversationID, row.ID)
	if isGone(err) {
		return s.expiredView(row), nil
	}
	if err != nil {
		return model.View{}, err
	}
	return s.view(row, info), nil
}

func (s *AttachmentServiceImpl) expiredView(row model.Attachment) model.View {
	return model.View{Attachment: row, Info: model.Info{Status: model.StatusExpired}, ExpiresAt: row.CreatedAt.Add(s.deps.Config.Retention)}
}

// view combines core's row with ragx's answer; ragx owns status, mode, page count and error code.
func (s *AttachmentServiceImpl) view(row model.Attachment, info ragx.ChatAttachment) model.View {
	out := model.Info{Status: model.Status(info.Status), PageCount: info.PageCount, ErrorCode: info.ErrorCode}
	if info.Mode != nil {
		mode := model.Mode(*info.Mode)
		out.Mode = &mode
	}
	return model.View{Attachment: row, Info: out, ExpiresAt: row.CreatedAt.Add(s.deps.Config.Retention)}
}

func (s *AttachmentServiceImpl) List(ctx context.Context, conversationID uuid.UUID, params pagination.Params) (pagination.Page[model.View], error) {
	_, ref, exists, err := s.authorize(ctx, s.deps.DB, conversationID, s.readAccess(ctx))
	if err != nil {
		return pagination.Page[model.View]{}, err
	}
	var after *time.Time
	var afterID uuid.UUID
	if params.Cursor != "" {
		at, id, err := pagination.DecodeTime(params.Cursor)
		if err != nil {
			return pagination.Page[model.View]{}, err
		}
		if afterID, err = uuid.Parse(id); err != nil {
			return pagination.Page[model.View]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
		after = &at
	}
	rows, err := s.deps.Repo.ListPage(ctx, s.deps.DB, conversationID, after, afterID, params.Fetch())
	if err != nil {
		return pagination.Page[model.View]{}, errors.Normalize(err)
	}
	page := pagination.Trim(rows, params, func(a model.Attachment) string { return pagination.EncodeTime(a.CreatedAt, a.ID.String()) })
	views := make([]model.View, len(page.Items))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(s.deps.Config.ListFetchConcurrency)
	for i, row := range page.Items {
		// A conversation that does not exist yet has no rows here (authorize proved the first owner is the caller).
		if exists && row.UserID != ref.UserID {
			return pagination.Page[model.View]{}, errors.ErrConversationNotFound
		}
		group.Go(func() error {
			view, err := s.read(groupCtx, row)
			views[i] = view
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return pagination.Page[model.View]{}, err
	}
	return pagination.Page[model.View]{Items: views, NextCursor: page.NextCursor}, nil
}

// Delete hides the attachment at once and removes its bytes in ragx; when ragx cannot be reached the purge job finishes.
func (s *AttachmentServiceImpl) Delete(ctx context.Context, conversationID, attachmentID uuid.UUID) error {
	row, err := s.load(ctx, conversationID, attachmentID, ownerOnly)
	if err != nil {
		return err
	}
	if err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		return s.deps.Repo.MarkDeleteRequested(ctx, tx, conversationID, attachmentID)
	}); err != nil {
		return errors.Normalize(err)
	}
	if err := s.deps.Ragx.DeleteAttachment(ctx, row.ConversationID, row.ID); err != nil {
		s.deps.Log.WarnContext(ctx, logDeleteLater, fieldAttachment, row.ID.String(), logging.FieldErrorCode, string(errors.CodeOf(err)))
		return nil
	}
	return errors.Normalize(s.deps.Repo.Delete(ctx, s.deps.DB, row.ID))
}

// SaveToKB copies the creator's own file into the Agent's KB. The route needs knowledge_bases.update; saving also needs
// chat.use and ownership of the conversation, so reading someone else's conversation never lets a reader copy its files.
func (s *AttachmentServiceImpl) SaveToKB(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.SavedToKB, error) {
	if convaccess.Lacks(ctx, s.deps.Principals, permission.ChatUse) {
		return model.SavedToKB{}, errors.ErrForbidden
	}
	row, err := s.load(ctx, conversationID, attachmentID, ownerOnly)
	if err != nil {
		return model.SavedToKB{}, err
	}
	if s.expired(row) {
		return model.SavedToKB{}, errors.ErrAttachmentNotFound
	}
	_, ref, exists, err := s.authorize(ctx, s.deps.DB, conversationID, ownerOnly)
	if err != nil {
		return model.SavedToKB{}, err
	}
	if !exists { // the Agent is the conversation's, so a conversation without a first message has none to save into
		return model.SavedToKB{}, errors.ErrConversationNotFound
	}
	agent, err := s.kbAgent(ctx, ref.AgentID)
	if err != nil {
		return model.SavedToKB{}, err
	}
	file, err := s.deps.Ragx.CopyAttachmentToKB(ctx, conversationID, agent.KBID, attachmentID)
	if err != nil {
		return model.SavedToKB{}, err
	}
	err = s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		return s.deps.Audit.Record(ctx, tx, audit.Event{Actor: auditActorOwner, Action: auditActionSavedToKB, TargetType: auditTargetAttachment,
			TargetID: attachmentID.String(), Metadata: map[string]any{auditFieldConversation: conversationID.String(), auditFieldKB: agent.KBID.String(), auditFieldFile: file.Id.String()}})
	})
	if err != nil {
		return model.SavedToKB{}, errors.Normalize(err)
	}
	return model.SavedToKB{FileID: file.Id, KBID: agent.KBID, KBName: agent.KBName, FileName: file.Name, Status: string(file.Status)}, nil
}

// kbAgent reads the conversation's Agent and proves it still has a KB to save into.
func (s *AttachmentServiceImpl) kbAgent(ctx context.Context, agentID uuid.UUID) (agentmodel.Agent, error) {
	agent, err := s.deps.Agents.Get(ctx, agentID)
	if err != nil {
		return agentmodel.Agent{}, err
	}
	if agent.KBMissing || agent.KBID == uuid.Nil {
		return agentmodel.Agent{}, errors.ErrKbNotFound
	}
	return agent, nil
}

// Image proves ownership before reading bytes; only the stored media type authorizes inline display.
func (s *AttachmentServiceImpl) Image(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.Image, error) {
	row, err := s.load(ctx, conversationID, attachmentID, s.readAccess(ctx))
	if err != nil {
		return model.Image{}, err
	}
	if s.expired(row) || row.DeleteRequestedAt != nil {
		return model.Image{}, errors.ErrAttachmentNotFound
	}
	if !model.IsImageMediaType(row.MediaType) {
		return model.Image{}, errors.ErrAttachmentFailed
	}
	if err := s.requireReady(ctx, row); err != nil {
		return model.Image{}, err
	}
	raw, err := s.deps.Ragx.AttachmentImage(ctx, conversationID, attachmentID, s.deps.Config.ImageMaxBytes)
	if err != nil {
		return model.Image{}, err
	}
	return model.Image{Bytes: raw, MediaType: row.MediaType}, nil
}

func (s *AttachmentServiceImpl) Content(ctx context.Context, conversationID, attachmentID uuid.UUID) (model.Preview, error) {
	row, err := s.load(ctx, conversationID, attachmentID, s.readAccess(ctx))
	if err != nil {
		return model.Preview{}, err
	}
	if s.expired(row) || row.DeleteRequestedAt != nil {
		return model.Preview{}, errors.ErrAttachmentNotFound
	}
	if err := s.requireReady(ctx, row); err != nil {
		return model.Preview{}, err
	}
	content, err := s.deps.Ragx.AttachmentContent(ctx, conversationID, attachmentID)
	if err != nil {
		return model.Preview{}, err
	}
	result := model.Preview{Mode: model.Mode(content.Mode), Markdown: content.Markdown, PageCount: content.PageCount}
	if result.Mode == model.ModeImage {
		result.Markdown = nil
	}
	result.Markdown, result.Truncated = truncateMarkdown(result.Markdown, s.deps.Config.PreviewMaxBytes)
	return result, nil
}

func (s *AttachmentServiceImpl) requireReady(ctx context.Context, row model.Attachment) error {
	info, err := s.deps.Ragx.AttachmentStatus(ctx, row.ConversationID, row.ID)
	if err != nil {
		return err
	}
	switch model.Status(info.Status) {
	case model.StatusReady:
		return nil
	case model.StatusExpired:
		return errors.ErrAttachmentNotFound
	case model.StatusFailed:
		return errors.ErrAttachmentFailed
	default:
		return errors.ErrAttachmentNotReady
	}
}

func truncateMarkdown(markdown *string, maxBytes int) (*string, bool) {
	if markdown == nil || len(*markdown) <= maxBytes {
		return markdown, false
	}
	cut := maxBytes
	if newline := strings.LastIndexByte((*markdown)[:cut], '\n'); newline >= 0 {
		cut = newline
	} else {
		for cut > 0 && !utf8.RuneStart((*markdown)[cut]) {
			cut--
		}
	}
	text := (*markdown)[:cut]
	return &text, true
}
