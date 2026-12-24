// Package repository is the SQL of chat attachments. Every request-path method scopes by the tenant in ctx; only the
// purge job's ClaimDue and Delete work across tenants.
package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// platformAdminKind is the users.kind whose conversations other readers must not see (spec §6.2).
const platformAdminKind = string(authmodel.KindPlatformAdmin)

const attachmentColumns = `id, tenant_id, conversation_id, user_id, name, media_type, size_bytes, vision_text, created_at, delete_requested_at`

// AttachmentRepo stores the attachments of an org's conversations.
type AttachmentRepo interface {
	// LockConversation serializes the presigns of one conversation id for the transaction, so the per-conversation limit
	// and the first-owner rule cannot race.
	LockConversation(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) error
	// ConversationRef reads the conversation without an owner filter: the service must tell "someone else's" from
	// "not created yet". ok=false when the row does not exist.
	ConversationRef(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (model.ConversationRef, bool, error)
	// FirstOwner is the user of the oldest attachment of a conversation id, ok=false when it has none.
	FirstOwner(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (uuid.UUID, bool, error)
	// CountLive counts the attachments not marked for deletion.
	CountLive(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (int, error)
	Insert(ctx context.Context, db postgres.DBTX, a model.Attachment) error
	// Get reads one live attachment of the conversation (ATTACHMENT_NOT_FOUND otherwise).
	Get(ctx context.Context, db postgres.DBTX, conversationID, id uuid.UUID) (model.Attachment, error)
	// ListByIDs reads the live attachments named by ids, in no particular order.
	ListByIDs(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, ids []uuid.UUID) ([]model.Attachment, error)
	// ListPage returns up to limit rows (callers pass Fetch()) after (afterCreated, afterID), oldest first.
	ListPage(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, afterCreated *time.Time, afterID uuid.UUID, limit int) ([]model.Attachment, error)
	// SetVisionText caches an image's description once: a row that has one keeps it (the first writer wins).
	SetVisionText(ctx context.Context, db postgres.DBTX, conversationID, id uuid.UUID, text string) error
	// MarkDeleteRequested hides the attachment and hands it to the purge job.
	MarkDeleteRequested(ctx context.Context, db postgres.DBTX, conversationID, id uuid.UUID) error
	// ClaimDue locks up to batch rows that are due for removal across tenants: marked, expired, or orphaned past the
	// grace. Rows of an org that is being deleted are left to the org purge.
	ClaimDue(ctx context.Context, db postgres.DBTX, cutoff Cutoffs, batch int) ([]model.Attachment, error)
	// Delete removes one row by id across tenants (the purge job, after ragx confirmed).
	Delete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
}

// Cutoffs are the instants the purge compares created_at against.
type Cutoffs struct {
	// Expired is now minus the retention: older rows are due.
	Expired time.Time
	// Orphaned is now minus the orphan grace: an older row without a conversation is due.
	Orphaned time.Time
}

type attachmentRepo struct{}

func NewAttachmentRepo() AttachmentRepo { return attachmentRepo{} }

func scanAttachment(row pgx.Row) (model.Attachment, error) {
	var a model.Attachment
	err := row.Scan(&a.ID, &a.TenantID, &a.ConversationID, &a.UserID, &a.Name, &a.MediaType, &a.SizeBytes, &a.VisionText, &a.CreatedAt, &a.DeleteRequestedAt)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Attachment{}, errors.ErrAttachmentNotFound
	}
	if err != nil {
		return model.Attachment{}, fmt.Errorf("scan chat attachment: %w", err)
	}
	return a, nil
}

func (attachmentRepo) LockConversation(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, tenantID+":"+conversationID.String()); err != nil {
		return fmt.Errorf("lock conversation attachments: %w", err)
	}
	return nil
}

func (attachmentRepo) ConversationRef(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (model.ConversationRef, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.ConversationRef{}, false, err
	}
	var ref model.ConversationRef
	var user *uuid.UUID
	err = db.QueryRow(ctx, `SELECT c.user_id, c.agent_id, c.channel,
			EXISTS (SELECT 1 FROM users u WHERE u.id = c.user_id AND u.kind = $3)
		FROM conversations c WHERE c.id = $1 AND c.tenant_id = $2`, conversationID, tenantID, platformAdminKind).
		Scan(&user, &ref.AgentID, &ref.Channel, &ref.OwnerIsAdmin)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.ConversationRef{}, false, nil
	}
	if err != nil {
		return model.ConversationRef{}, false, fmt.Errorf("read conversation owner: %w", err)
	}
	if user != nil {
		ref.UserID = *user
	}
	return ref, true, nil
}

func (attachmentRepo) FirstOwner(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (uuid.UUID, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return uuid.Nil, false, err
	}
	var user uuid.UUID
	err = db.QueryRow(ctx, `SELECT user_id FROM chat_attachments WHERE tenant_id = $1 AND conversation_id = $2 ORDER BY created_at, id LIMIT 1`,
		tenantID, conversationID).Scan(&user)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("read first attachment owner: %w", err)
	}
	return user, true, nil
}

func (attachmentRepo) CountLive(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) (int, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var count int
	err = db.QueryRow(ctx, `SELECT count(*) FROM chat_attachments WHERE tenant_id = $1 AND conversation_id = $2 AND delete_requested_at IS NULL`,
		tenantID, conversationID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count chat attachments: %w", err)
	}
	return count, nil
}

func (attachmentRepo) Insert(ctx context.Context, db postgres.DBTX, a model.Attachment) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `INSERT INTO chat_attachments (id, tenant_id, conversation_id, user_id, name, media_type, size_bytes)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, a.ID, tenantID, a.ConversationID, a.UserID, a.Name, a.MediaType, a.SizeBytes); err != nil {
		return fmt.Errorf("insert chat attachment: %w", err)
	}
	return nil
}

func (attachmentRepo) Get(ctx context.Context, db postgres.DBTX, conversationID, id uuid.UUID) (model.Attachment, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Attachment{}, err
	}
	return scanAttachment(db.QueryRow(ctx, `SELECT `+attachmentColumns+` FROM chat_attachments
		WHERE id = $1 AND tenant_id = $2 AND conversation_id = $3 AND delete_requested_at IS NULL`, id, tenantID, conversationID))
}

func (attachmentRepo) ListByIDs(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, ids []uuid.UUID) ([]model.Attachment, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+attachmentColumns+` FROM chat_attachments
		WHERE tenant_id = $1 AND conversation_id = $2 AND id = ANY($3) AND delete_requested_at IS NULL`, tenantID, conversationID, ids)
	if err != nil {
		return nil, fmt.Errorf("list chat attachments by id: %w", err)
	}
	return collect(rows)
}

func (attachmentRepo) ListPage(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID, afterCreated *time.Time, afterID uuid.UUID, limit int) ([]model.Attachment, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+attachmentColumns+` FROM chat_attachments
		WHERE tenant_id = $1 AND conversation_id = $2 AND delete_requested_at IS NULL AND ($3::timestamptz IS NULL OR (created_at, id) > ($3, $4))
		ORDER BY created_at, id LIMIT $5`, tenantID, conversationID, afterCreated, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list chat attachments: %w", err)
	}
	return collect(rows)
}

func collect(rows pgx.Rows) ([]model.Attachment, error) {
	defer rows.Close()
	out := []model.Attachment{}
	for rows.Next() {
		a, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read chat attachments: %w", err)
	}
	return out, nil
}

func (attachmentRepo) MarkDeleteRequested(ctx context.Context, db postgres.DBTX, conversationID, id uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE chat_attachments SET delete_requested_at = now()
		WHERE id = $1 AND tenant_id = $2 AND conversation_id = $3 AND delete_requested_at IS NULL`, id, tenantID, conversationID)
	if err != nil {
		return fmt.Errorf("mark chat attachment deleted: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrAttachmentNotFound
	}
	return nil
}

// ClaimDue is reserved for the system job; request paths stay tenant scoped.
func (attachmentRepo) ClaimDue(ctx context.Context, db postgres.DBTX, cutoff Cutoffs, batch int) ([]model.Attachment, error) {
	rows, err := db.Query(ctx, `SELECT `+attachmentColumns+` FROM chat_attachments a
		WHERE (a.delete_requested_at IS NOT NULL OR a.created_at < $1
			OR (a.created_at < $2 AND NOT EXISTS (SELECT 1 FROM conversations c WHERE c.id = a.conversation_id AND c.tenant_id = a.tenant_id)))
			AND NOT EXISTS (SELECT 1 FROM organizations o WHERE o.id = a.tenant_id AND o.deleted_at IS NOT NULL)
		ORDER BY a.created_at, a.id LIMIT $3 FOR UPDATE OF a SKIP LOCKED`, cutoff.Expired, cutoff.Orphaned, batch)
	if err != nil {
		return nil, fmt.Errorf("claim due chat attachments: %w", err)
	}
	return collect(rows)
}

func (attachmentRepo) Delete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error {
	if _, err := db.Exec(ctx, `DELETE FROM chat_attachments WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete chat attachment: %w", err)
	}
	return nil
}

func (attachmentRepo) SetVisionText(ctx context.Context, db postgres.DBTX, conversationID, id uuid.UUID, text string) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE chat_attachments SET vision_text = $4
		WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3 AND vision_text IS NULL`, tenantID, conversationID, id, text); err != nil {
		return fmt.Errorf("cache attachment vision text: %w", err)
	}
	return nil
}
