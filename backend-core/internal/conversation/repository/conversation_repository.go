package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

// visitorSessionSeparator joins visitor and page session ids in an owner key; `:` never occurs in either.
const visitorSessionSeparator = ":"

const conversationColumns = `id, agent_id, user_id, channel, widget_id, visitor_id, mcp_key_id, title, summary, summary_through_seq, created_at, updated_at`

// ownerPredicate matches the one owner a conversation has, with the owner key as $3: a user id, a visitor id or an MCP key
// id (a visitor id is never a uuid: `vis_…`; user and key ids are random v4 uuids). Every owner-scoped statement uses
// it, so a visitor or a key reaches only its own rows.
//
// A widget request's key is `<visitor id>:<page session id>` and matches only rows created in that session, so earlier
// page sessions and rows from before sessions existed (NULL) are unreachable (RBAC D10). A worker has no session and
// keys by the plain visitor id.
const ownerPredicate = `(user_id::text = $3 OR visitor_id = $3 OR visitor_id || ':' || widget_session_id::text = $3 OR mcp_key_id::text = $3)`

// othersPredicate lets a reader past the owner check onto other people's rows, except the platform admin's (spec §6.2:
// the admin's conversations are hidden from members). NOT EXISTS keeps widget and MCP rows, whose user_id is NULL, which
// an inner join or a "kind <>" test would silently drop. The admin's kind is the bound parameter $4.
const othersPredicate = `NOT EXISTS (SELECT 1 FROM users u WHERE u.id = conversations.user_id AND u.kind = $4)`

// platformAdminKind is the users.kind of the admin whose conversations stay private.
var platformAdminKind = string(authmodel.KindPlatformAdmin)

// ConversationRepo stores an org's conversations; every method scopes by tenant and the owner in ctx: the signed-in
// user or, on a widget run, the visitor (visitorctx), on an MCP run, the key (mcpcaller).
type ConversationRepo interface {
	InsertConversation(ctx context.Context, db postgres.DBTX, c model.Conversation) (model.Conversation, error)
	InsertConversationIfAbsent(ctx context.Context, db postgres.DBTX, c model.Conversation) (bool, error)
	GetConversation(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.Conversation, error)
	// GetReadable is the read-only lookup: with includeOthers it reads by tenant and returns any conversation that is not
	// the platform admin's (the caller's own included), widget and MCP rows too. Without it, it is GetConversation.
	// Writers must keep using GetConversation / GetConversationForUpdate, which only ever match the owner.
	GetReadable(ctx context.Context, db postgres.DBTX, id uuid.UUID, includeOthers bool) (model.Conversation, error)
	GetConversationForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.Conversation, error)
	// ListPage returns up to limit+1 rows after (afterUpdated, afterID); the extra row tells the caller a next page exists.
	// OwnerMine lists the caller's app conversations; OwnerAll lists every channel's conversations but the admin's, plus the
	// caller's own, so the caller must hold conversations.read (the service checks).
	ListPage(ctx context.Context, db postgres.DBTX, afterUpdated *time.Time, afterID uuid.UUID, limit int, owner model.OwnerFilter) ([]model.Conversation, error)
	// Creators names the users behind the given conversations' user ids, for the read-only label.
	Creators(ctx context.Context, db postgres.DBTX, userIDs []uuid.UUID) (map[uuid.UUID]model.Creator, error)
	SetTitle(ctx context.Context, db postgres.DBTX, id uuid.UUID, title string) error
	SetTitleIfUntitled(ctx context.Context, db postgres.DBTX, id uuid.UUID, title string) error
	SaveSummary(ctx context.Context, db postgres.DBTX, id uuid.UUID, summary string, throughSeq int64) error
	Touch(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
	// DeleteConversation removes the caller's own conversation; with includeOthers it also removes anyone's but the admin's.
	DeleteConversation(ctx context.Context, db postgres.DBTX, id uuid.UUID, includeOthers bool) error
	PurgeInactiveAcrossTenants(ctx context.Context, db postgres.DBTX, cutoff time.Time, batch int) (int64, error)
	// PurgeInactiveMCPAcrossTenants is PurgeInactiveAcrossTenants for the conversations of MCP keys.
	PurgeInactiveMCPAcrossTenants(ctx context.Context, db postgres.DBTX, cutoff time.Time, batch int) (int64, error)
}

type conversationRepo struct{}

func NewConversationRepo() ConversationRepo { return conversationRepo{} }

func scanConversation(row pgx.Row) (model.Conversation, error) {
	var c model.Conversation
	var user *uuid.UUID
	var visitor *string
	err := row.Scan(&c.ID, &c.AgentID, &user, &c.Channel, &c.WidgetID, &visitor, &c.MCPKeyID, &c.Title, &c.Summary, &c.SummaryThroughSeq, &c.CreatedAt, &c.UpdatedAt)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Conversation{}, errors.ErrConversationNotFound
	}
	if err != nil {
		return model.Conversation{}, fmt.Errorf("scan conversation: %w", err)
	}
	if user != nil {
		c.UserID = *user
	}
	if visitor != nil {
		c.VisitorID = *visitor
	}
	return c, nil
}

// conversationOwner is who owns the conversations ctx may touch: the MCP key on an MCP run, the visitor on a widget
// run, else the signed-in user. ctx naming none is reported as not found.
type conversationOwner struct {
	key       string
	userID    *uuid.UUID
	visitorID *string
	widgetID  *uuid.UUID
	sessionID *uuid.UUID
	mcpKeyID  *uuid.UUID
	channel   string
}

func ownerOf(ctx context.Context) (conversationOwner, error) {
	if caller, ok := mcpcaller.From(ctx); ok {
		return conversationOwner{key: caller.KeyID.String(), mcpKeyID: &caller.KeyID, channel: model.ChannelMCP}, nil
	}
	if visitor, ok := visitorctx.From(ctx); ok {
		o := conversationOwner{key: visitor.ID, visitorID: &visitor.ID, widgetID: &visitor.WidgetID, channel: model.ChannelWidget}
		if visitor.SessionID != uuid.Nil {
			o.key = visitor.ID + visitorSessionSeparator + visitor.SessionID.String()
			o.sessionID = &visitor.SessionID
		}
		return o, nil
	}
	userID, err := authenticatedUserID(ctx)
	if err != nil {
		return conversationOwner{}, err
	}
	return conversationOwner{key: userID.String(), userID: &userID, channel: model.ChannelApp}, nil
}

// allows reports whether c names no owner or the one in ctx; the owner always comes from ctx, never from c.
func (o conversationOwner) allows(c model.Conversation) bool {
	switch {
	case o.userID != nil:
		return c.UserID == uuid.Nil || c.UserID == *o.userID
	case o.mcpKeyID != nil:
		return c.MCPKeyID == nil || *c.MCPKeyID == *o.mcpKeyID
	default:
		return c.VisitorID == "" || c.VisitorID == *o.visitorID
	}
}

const insertConversationSQL = `INSERT INTO conversations (id, tenant_id, agent_id, user_id, title, channel, widget_id, visitor_id, mcp_key_id, widget_session_id)
		SELECT $1, a.tenant_id, a.id, $4, $5, $6, $7, $8, $9, $10 FROM agents a WHERE a.id = $3 AND a.tenant_id = $2`

// InsertConversation binds the owner to ctx and proves the agent belongs to its tenant.
func (conversationRepo) InsertConversation(ctx context.Context, db postgres.DBTX, c model.Conversation) (model.Conversation, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Conversation{}, err
	}
	o, err := ownerOf(ctx)
	if err != nil {
		return model.Conversation{}, err
	}
	if !o.allows(c) {
		return model.Conversation{}, errors.ErrConversationNotFound
	}
	inserted, err := scanConversation(db.QueryRow(ctx, insertConversationSQL+` RETURNING `+conversationColumns,
		c.ID, tenantID, c.AgentID, o.userID, c.Title, o.channel, o.widgetID, o.visitorID, o.mcpKeyID, o.sessionID))
	if stderrors.Is(err, errors.ErrConversationNotFound) {
		return model.Conversation{}, errors.ErrAgentNotFound
	}
	return inserted, err
}

// InsertConversationIfAbsent keeps a concurrent first send from aborting the transaction on the id conflict.
func (conversationRepo) InsertConversationIfAbsent(ctx context.Context, db postgres.DBTX, c model.Conversation) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	o, err := ownerOf(ctx)
	if err != nil {
		return false, err
	}
	if !o.allows(c) {
		return false, errors.ErrConversationNotFound
	}
	var insertedID uuid.UUID
	err = db.QueryRow(ctx, insertConversationSQL+` ON CONFLICT (id) DO NOTHING RETURNING id`,
		c.ID, tenantID, c.AgentID, o.userID, c.Title, o.channel, o.widgetID, o.visitorID, o.mcpKeyID, o.sessionID).Scan(&insertedID)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (conversationRepo) GetConversation(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.Conversation, error) {
	return getOwned(ctx, db, id, "")
}

// GetConversationForUpdate serializes writers of one conversation (message seq, runs, regenerate).
func (conversationRepo) GetConversationForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.Conversation, error) {
	return getOwned(ctx, db, id, ` FOR UPDATE`)
}

func (conversationRepo) GetReadable(ctx context.Context, db postgres.DBTX, id uuid.UUID, includeOthers bool) (model.Conversation, error) {
	if !includeOthers {
		return getOwned(ctx, db, id, "")
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Conversation{}, err
	}
	o, err := ownerOf(ctx)
	if err != nil {
		return model.Conversation{}, err
	}
	return scanConversation(db.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND tenant_id = $2 AND (`+ownerPredicate+` OR `+othersPredicate+`)`,
		id, tenantID, o.key, platformAdminKind))
}

func getOwned(ctx context.Context, db postgres.DBTX, id uuid.UUID, lock string) (model.Conversation, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Conversation{}, err
	}
	o, err := ownerOf(ctx)
	if err != nil {
		return model.Conversation{}, err
	}
	return scanConversation(db.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND tenant_id = $2 AND `+ownerPredicate+lock, id, tenantID, o.key))
}

// ListPage reads exactly limit rows; the caller asks for pagination.Params.Fetch() to learn whether a next page exists.
func (conversationRepo) ListPage(ctx context.Context, db postgres.DBTX, afterUpdated *time.Time, afterID uuid.UUID, limit int, owner model.OwnerFilter) ([]model.Conversation, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	userID, err := authenticatedUserID(ctx)
	if err != nil {
		return nil, err
	}
	scope := `channel = 'app' AND user_id = $2`
	if owner == model.OwnerAll {
		// $6 is the admin's kind. The caller's own rows stay in even when the caller is the admin.
		scope = `(user_id = $2 OR NOT EXISTS (SELECT 1 FROM users u WHERE u.id = conversations.user_id AND u.kind = $6))`
	}
	args := []any{tenantID, userID, afterUpdated, afterID, limit}
	if owner == model.OwnerAll {
		args = append(args, platformAdminKind)
	}
	rows, err := db.Query(ctx, `SELECT `+conversationColumns+` FROM conversations
		WHERE tenant_id = $1 AND `+scope+` AND ($3::timestamptz IS NULL OR (updated_at, id) < ($3, $4))
		ORDER BY updated_at DESC, id DESC LIMIT $5`, args...)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()
	list := []model.Conversation{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// Creators reads display names by user id. The ids come from conversations the caller already may read, so the lookup
// needs no tenant filter of its own; a user without a name is labelled with an empty string.
func (conversationRepo) Creators(ctx context.Context, db postgres.DBTX, userIDs []uuid.UUID) (map[uuid.UUID]model.Creator, error) {
	creators := make(map[uuid.UUID]model.Creator, len(userIDs))
	if len(userIDs) == 0 {
		return creators, nil
	}
	rows, err := db.Query(ctx, `SELECT id, display_name FROM users WHERE id = ANY($1)`, userIDs)
	if err != nil {
		return nil, fmt.Errorf("read conversation creators: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c model.Creator
		if err := rows.Scan(&c.UserID, &c.DisplayName); err != nil {
			return nil, fmt.Errorf("scan conversation creator: %w", err)
		}
		creators[c.UserID] = c
	}
	return creators, rows.Err()
}

func (conversationRepo) SetTitle(ctx context.Context, db postgres.DBTX, id uuid.UUID, title string) error {
	return execOne(ctx, db, `UPDATE conversations SET title = $4, updated_at = now() WHERE id = $1 AND tenant_id = $2 AND `+ownerPredicate, id, title)
}

// SetTitleIfUntitled reports ErrConversationNotFound both for a missing conversation and for one already titled.
func (conversationRepo) SetTitleIfUntitled(ctx context.Context, db postgres.DBTX, id uuid.UUID, title string) error {
	return execOne(ctx, db, `UPDATE conversations SET title = $4, updated_at = now() WHERE id = $1 AND tenant_id = $2 AND `+ownerPredicate+` AND title = ''`, id, title)
}

func (conversationRepo) SaveSummary(ctx context.Context, db postgres.DBTX, id uuid.UUID, summary string, throughSeq int64) error {
	return execOne(ctx, db, `UPDATE conversations SET summary = $4, summary_through_seq = $5 WHERE id = $1 AND tenant_id = $2 AND `+ownerPredicate, id, summary, throughSeq)
}

// Touch moves the conversation to the top of recents.
func (conversationRepo) Touch(ctx context.Context, db postgres.DBTX, id uuid.UUID) error {
	return execOne(ctx, db, `UPDATE conversations SET updated_at = now() WHERE id = $1 AND tenant_id = $2 AND `+ownerPredicate, id)
}

func (conversationRepo) DeleteConversation(ctx context.Context, db postgres.DBTX, id uuid.UUID, includeOthers bool) error {
	if !includeOthers {
		return execOne(ctx, db, `DELETE FROM conversations WHERE id = $1 AND tenant_id = $2 AND `+ownerPredicate, id)
	}
	return execOne(ctx, db, `DELETE FROM conversations WHERE id = $1 AND tenant_id = $2 AND (`+ownerPredicate+` OR `+othersPredicate+`)`, id, platformAdminKind)
}

// PurgeInactiveAcrossTenants is reserved for the system job; request paths remain tenant and user scoped.
func (conversationRepo) PurgeInactiveAcrossTenants(ctx context.Context, db postgres.DBTX, cutoff time.Time, batch int) (int64, error) {
	return purgeInactiveChannel(ctx, db, model.ChannelApp, cutoff, batch)
}

// PurgeInactiveMCPAcrossTenants deletes MCP conversations the same way; llm_usage rows are kept (their conversation id
// is not a foreign key), so spend history outlives the transcript.
func (conversationRepo) PurgeInactiveMCPAcrossTenants(ctx context.Context, db postgres.DBTX, cutoff time.Time, batch int) (int64, error) {
	return purgeInactiveChannel(ctx, db, model.ChannelMCP, cutoff, batch)
}

// purgeInactiveChannel deletes up to batch conversations of one channel idle since cutoff, skipping any with a running run.
func purgeInactiveChannel(ctx context.Context, db postgres.DBTX, channel string, cutoff time.Time, batch int) (int64, error) {
	tag, err := db.Exec(ctx, `DELETE FROM conversations WHERE id IN (
		SELECT c.id FROM conversations c WHERE c.channel = $3 AND c.updated_at < $1
 AND NOT EXISTS (SELECT 1 FROM organizations o WHERE o.id=c.tenant_id AND o.deleted_at IS NOT NULL) AND NOT EXISTS (
			SELECT 1 FROM runs r WHERE r.conversation_id = c.id AND r.status = 'running')
		ORDER BY c.updated_at LIMIT $2 FOR UPDATE SKIP LOCKED)`, cutoff, batch, channel)
	if err != nil {
		return 0, fmt.Errorf("purge inactive %s conversations: %w", channel, err)
	}
	return tag.RowsAffected(), nil
}

// execOne runs a statement whose first three parameters are id, tenant and user, and maps "no row" to not found.
func execOne(ctx context.Context, db postgres.DBTX, sql string, id uuid.UUID, args ...any) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	o, err := ownerOf(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, sql, append([]any{id, tenantID, o.key}, args...)...)
	if err != nil {
		return fmt.Errorf("conversation write: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrConversationNotFound
	}
	return nil
}

func authenticatedUserID(ctx context.Context) (uuid.UUID, error) {
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok || user.ID == uuid.Nil {
		return uuid.Nil, errors.ErrConversationNotFound
	}
	return user.ID, nil
}
