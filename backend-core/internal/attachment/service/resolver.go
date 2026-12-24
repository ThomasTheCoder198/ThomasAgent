package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// AttachmentResolver is what a chat message and a chat run need of attachments. Begin calls CheckForSend before it
// stores anything (R1); the worker calls ResolveForRun when it builds the prompt (R7).
type AttachmentResolver interface {
	// CheckForSend refuses a file part whose attachment is not the caller's, not in this conversation or not ready:
	// ATTACHMENT_NOT_FOUND, ATTACHMENT_NOT_READY (still processing, retryable) or ATTACHMENT_FAILED. It returns one
	// part per input, in order, carrying core's stored name and media type instead of the client's.
	CheckForSend(ctx context.Context, conversationID uuid.UUID, parts []chatmodel.FilePart) ([]chatmodel.FilePart, error)
	// ResolveForRun returns one entry per part, in order. A file that is gone, expired or was deleted comes back with
	// Expired set; it is never an error, so one lost file does not end the conversation.
	ResolveForRun(ctx context.Context, conversationID uuid.UUID, parts []chatmodel.FilePart) ([]model.ResolvedAttachment, error)
	// LoadImage reads one image's bytes, at most CORE_ATTACHMENT_IMAGE_MAX_BYTES: a bigger one is ATTACHMENT_FAILED, so
	// an oversized image fails here and never as a provider error mid-run. It is separate from ResolveForRun because a
	// run reads bytes only for an image it sends natively or has to describe.
	LoadImage(ctx context.Context, conversationID, attachmentID uuid.UUID) ([]byte, error)
}

type resolverImpl struct {
	db   postgres.DBTX
	repo repository.AttachmentRepo
	ragx RagxAttachments
	cfg  config.AttachmentConfig
	now  func() time.Time
}

func NewAttachmentResolver(db postgres.DBTX, repo repository.AttachmentRepo, ragxCaller RagxAttachments, cfg config.AttachmentConfig, now func() time.Time) AttachmentResolver {
	if now == nil {
		now = time.Now
	}
	return &resolverImpl{db: db, repo: repo, ragx: ragxCaller, cfg: cfg, now: now}
}

func (r *resolverImpl) rowsByID(ctx context.Context, conversationID uuid.UUID, parts []chatmodel.FilePart) (map[uuid.UUID]model.Attachment, error) {
	ids := make([]uuid.UUID, len(parts))
	for i, part := range parts {
		ids[i] = part.AttachmentID
	}
	list, err := r.repo.ListByIDs(ctx, r.db, conversationID, ids)
	if err != nil {
		return nil, errors.Normalize(err)
	}
	byID := make(map[uuid.UUID]model.Attachment, len(list))
	for _, row := range list {
		byID[row.ID] = row
	}
	return byID, nil
}

func (r *resolverImpl) expired(row model.Attachment) bool {
	return !row.CreatedAt.Add(r.cfg.Retention).After(r.now())
}

func (r *resolverImpl) CheckForSend(ctx context.Context, conversationID uuid.UUID, parts []chatmodel.FilePart) ([]chatmodel.FilePart, error) {
	if len(parts) == 0 {
		return nil, nil
	}
	user, err := authmiddleware.UserIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	byID, err := r.rowsByID(ctx, conversationID, parts)
	if err != nil {
		return nil, err
	}
	canonical := make([]chatmodel.FilePart, 0, len(parts))
	for _, part := range parts {
		row, ok := byID[part.AttachmentID]
		// Not the caller's, not in this conversation, deleted or expired all read as missing: no file is confirmed to exist.
		if !ok || row.UserID != user || r.expired(row) {
			return nil, errors.ErrAttachmentNotFound
		}
		if err := r.checkReady(ctx, conversationID, part.AttachmentID); err != nil {
			return nil, err
		}
		// The stored name and media type replace the client's: the vision gate and the persisted part rest on these.
		canonical = append(canonical, chatmodel.FilePart{AttachmentID: row.ID, Name: row.Name, MediaType: row.MediaType})
	}
	return canonical, nil
}

// checkReady asks ragx whether the file can be read now.
func (r *resolverImpl) checkReady(ctx context.Context, conversationID, attachmentID uuid.UUID) error {
	info, err := r.ragx.AttachmentStatus(ctx, conversationID, attachmentID)
	if isGone(err) {
		return errors.ErrAttachmentNotFound
	}
	if err != nil {
		return err
	}
	switch model.Status(info.Status) {
	case model.StatusReady:
		return nil
	case model.StatusFailed:
		return errors.ErrAttachmentFailed
	default:
		return errors.ErrAttachmentNotReady
	}
}

func (r *resolverImpl) ResolveForRun(ctx context.Context, conversationID uuid.UUID, parts []chatmodel.FilePart) ([]model.ResolvedAttachment, error) {
	if len(parts) == 0 {
		return nil, nil
	}
	byID, err := r.rowsByID(ctx, conversationID, parts)
	if err != nil {
		return nil, err
	}
	out := make([]model.ResolvedAttachment, 0, len(parts))
	for _, part := range parts {
		row, ok := byID[part.AttachmentID]
		if !ok || r.expired(row) {
			out = append(out, model.ResolvedAttachment{ID: part.AttachmentID, Name: part.Name, MediaType: part.MediaType, Expired: true})
			continue
		}
		resolved, err := r.resolveOne(ctx, row)
		if err != nil {
			return nil, err
		}
		out = append(out, resolved)
	}
	return out, nil
}

func (r *resolverImpl) resolveOne(ctx context.Context, row model.Attachment) (model.ResolvedAttachment, error) {
	resolved := resolvedFromRow(row)
	info, err := r.ragx.AttachmentStatus(ctx, row.ConversationID, row.ID)
	if isGone(err) {
		resolved.Expired = true
		return resolved, nil
	}
	if err != nil {
		return model.ResolvedAttachment{}, err
	}
	if info.Mode != nil {
		resolved.Mode = model.Mode(*info.Mode)
	}
	if info.PageCount != nil {
		resolved.PageCount = *info.PageCount
	}
	if resolved.Mode != model.ModeInline {
		return resolved, nil
	}
	content, err := r.ragx.AttachmentContent(ctx, row.ConversationID, row.ID)
	if isGone(err) {
		resolved.Expired = true
		return resolved, nil
	}
	if err != nil {
		return model.ResolvedAttachment{}, err
	}
	if content.Markdown != nil {
		resolved.Markdown = *content.Markdown
	}
	if content.PageCount != nil {
		resolved.PageCount = *content.PageCount
	}
	return resolved, nil
}

func (r *resolverImpl) LoadImage(ctx context.Context, conversationID, attachmentID uuid.UUID) ([]byte, error) {
	image, err := r.ragx.AttachmentImage(ctx, conversationID, attachmentID, r.cfg.ImageMaxBytes)
	if isGone(err) {
		return nil, errors.ErrAttachmentNotFound
	}
	return image, err
}

// resolvedFromRow starts a resolved attachment from core's row: the identity and the cached image description.
func resolvedFromRow(row model.Attachment) model.ResolvedAttachment {
	resolved := model.ResolvedAttachment{ID: row.ID, Name: row.Name, MediaType: row.MediaType}
	if row.VisionText != nil {
		resolved.VisionText = *row.VisionText
	}
	return resolved
}
