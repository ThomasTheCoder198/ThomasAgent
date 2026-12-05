package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type VisitorRepo interface {
	Insert(context.Context, postgres.DBTX, model.Visitor, []byte) (model.Visitor, error)
	Get(context.Context, postgres.DBTX, uuid.UUID, string, bool) (model.Visitor, error)
	// GetWithCredential also returns the stored credential hash; a missing visitor is ErrVisitorNotFound.
	GetWithCredential(context.Context, postgres.DBTX, uuid.UUID, string, bool) (model.Visitor, []byte, error)
	// Touch moves last_seen_at to now.
	Touch(context.Context, postgres.DBTX, uuid.UUID, string) error
	// SetIdentity stores the visitor's name and email.
	SetIdentity(ctx context.Context, db postgres.DBTX, widgetID uuid.UUID, id, name, email string) error
	List(context.Context, postgres.DBTX, uuid.UUID, *time.Time, string, int) ([]model.Visitor, error)
	// List and Conversations read exactly limit rows (callers pass pagination.Params.Fetch()), newest first, strictly after the keyset position.
	// session scopes the read to one page session (public routes, RBAC D10); nil is the operator, who sees every session.
	Conversations(ctx context.Context, db postgres.DBTX, wid uuid.UUID, visitorID string, session *uuid.UUID, at *time.Time, id string, limit int) ([]model.VisitorConversation, error)
	Transcript(ctx context.Context, db postgres.DBTX, wid uuid.UUID, visitorID string, session *uuid.UUID, conversationID uuid.UUID) (model.VisitorTranscript, error)
	Running(context.Context, postgres.DBTX, uuid.UUID, string) ([]convmodel.Run, error)
	Erase(context.Context, postgres.DBTX, uuid.UUID, string) error
	// VisitorSpendSince sums the cost of one visitor's ledger rows on a widget created at or after since (R14).
	VisitorSpendSince(ctx context.Context, db postgres.DBTX, widgetID uuid.UUID, visitorID string, since time.Time) (float64, error)
}
type visitorRepo struct{}

func NewVisitorRepo() VisitorRepo { return visitorRepo{} }

const visitorColumns = `v.id,v.tenant_id,v.widget_id,v.name,v.email,v.created_at,v.last_seen_at`

func scanVisitor(row pgx.Row) (model.Visitor, error) {
	var v model.Visitor
	err := row.Scan(&v.ID, &v.TenantID, &v.WidgetID, &v.Name, &v.Email, &v.CreatedAt, &v.LastSeenAt)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return v, errors.ErrVisitorNotFound
	}
	return v, err
}

func (visitorRepo) Insert(ctx context.Context, db postgres.DBTX, v model.Visitor, hash []byte) (model.Visitor, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return model.Visitor{}, err
	}
	return scanVisitor(db.QueryRow(ctx, `INSERT INTO widget_visitors AS v (id,tenant_id,widget_id,credential_hash,name,email) VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+visitorColumns, v.ID, org, v.WidgetID, hash, v.Name, v.Email))
}

func (visitorRepo) Get(ctx context.Context, db postgres.DBTX, wid uuid.UUID, id string, lock bool) (model.Visitor, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return model.Visitor{}, err
	}
	query := `SELECT ` + visitorColumns + ` FROM widget_visitors v WHERE v.widget_id=$1 AND v.id=$2 AND v.tenant_id=$3`
	if lock {
		query += ` FOR UPDATE`
	}
	return scanVisitor(db.QueryRow(ctx, query, wid, id, org))
}

func (visitorRepo) GetWithCredential(ctx context.Context, db postgres.DBTX, wid uuid.UUID, id string, lock bool) (model.Visitor, []byte, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return model.Visitor{}, nil, err
	}
	query := `SELECT ` + visitorColumns + `,v.credential_hash FROM widget_visitors v WHERE v.widget_id=$1 AND v.id=$2 AND v.tenant_id=$3`
	if lock {
		query += ` FOR UPDATE`
	}
	var v model.Visitor
	var hash []byte
	err = db.QueryRow(ctx, query, wid, id, org).Scan(&v.ID, &v.TenantID, &v.WidgetID, &v.Name, &v.Email, &v.CreatedAt, &v.LastSeenAt, &hash)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Visitor{}, nil, errors.ErrVisitorNotFound
	}
	return v, hash, err
}

func (visitorRepo) Touch(ctx context.Context, db postgres.DBTX, wid uuid.UUID, id string) error {
	org, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE widget_visitors SET last_seen_at=now() WHERE tenant_id=$1 AND widget_id=$2 AND id=$3`, org, wid, id)
	if err == nil && tag.RowsAffected() == 0 {
		return errors.ErrVisitorNotFound
	}
	return err
}

func (visitorRepo) SetIdentity(ctx context.Context, db postgres.DBTX, wid uuid.UUID, id, name, email string) error {
	org, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE widget_visitors SET name=$4, email=$5 WHERE tenant_id=$1 AND widget_id=$2 AND id=$3`, org, wid, id, name, email)
	if err == nil && tag.RowsAffected() == 0 {
		return errors.ErrVisitorNotFound
	}
	return err
}

func (visitorRepo) List(ctx context.Context, db postgres.DBTX, wid uuid.UUID, at *time.Time, id string, limit int) ([]model.Visitor, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+visitorColumns+`,
 (SELECT count(*) FROM conversations c WHERE c.tenant_id=v.tenant_id AND c.widget_id=v.widget_id AND c.visitor_id=v.id),
 (SELECT COALESCE(sum(u.cost_usd),0)::float8 FROM llm_usage u WHERE u.tenant_id=v.tenant_id AND u.widget_id=v.widget_id AND u.visitor_id=v.id)
 FROM widget_visitors v WHERE v.widget_id=$1 AND v.tenant_id=$2 AND ($3::timestamptz IS NULL OR (v.last_seen_at,v.id)<($3,$4))
 ORDER BY v.last_seen_at DESC,v.id DESC LIMIT $5`, wid, org, at, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.Visitor, 0)
	for rows.Next() {
		var v model.Visitor
		if err := rows.Scan(&v.ID, &v.TenantID, &v.WidgetID, &v.Name, &v.Email, &v.CreatedAt, &v.LastSeenAt, &v.ConversationCount, &v.SpendUSD); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}

func (visitorRepo) Conversations(ctx context.Context, db postgres.DBTX, wid uuid.UUID, id string, session *uuid.UUID, at *time.Time, afterID string, limit int) ([]model.VisitorConversation, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT id,title,created_at,updated_at FROM conversations WHERE tenant_id=$1 AND widget_id=$2 AND visitor_id=$3 AND ($7::uuid IS NULL OR widget_session_id=$7) AND ($4::timestamptz IS NULL OR (updated_at,id)<($4,$5::uuid))
 ORDER BY updated_at DESC,id DESC LIMIT $6`, org, wid, id, at, nullableUUID(afterID), limit, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.VisitorConversation, 0)
	for rows.Next() {
		var c model.VisitorConversation
		if err := rows.Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

func (visitorRepo) Transcript(ctx context.Context, db postgres.DBTX, wid uuid.UUID, id string, session *uuid.UUID, cid uuid.UUID) (model.VisitorTranscript, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return model.VisitorTranscript{}, err
	}
	var result model.VisitorTranscript
	err = db.QueryRow(ctx, `SELECT id,title,created_at,updated_at FROM conversations WHERE tenant_id=$1 AND widget_id=$2 AND visitor_id=$3 AND id=$4 AND ($5::uuid IS NULL OR widget_session_id=$5)`, org, wid, id, cid, session).Scan(&result.Conversation.ID, &result.Conversation.Title, &result.Conversation.CreatedAt, &result.Conversation.UpdatedAt)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return result, errors.ErrConversationNotFound
	}
	if err != nil {
		return result, err
	}
	return result, nil
}

func (visitorRepo) Running(ctx context.Context, db postgres.DBTX, wid uuid.UUID, id string) ([]convmodel.Run, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT r.id,r.deadline_at FROM runs r JOIN conversations c ON c.id=r.conversation_id AND c.tenant_id=r.tenant_id WHERE c.tenant_id=$1 AND c.widget_id=$2 AND c.visitor_id=$3 AND r.status='running'`, org, wid, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []convmodel.Run
	for rows.Next() {
		var r convmodel.Run
		if err := rows.Scan(&r.ID, &r.DeadlineAt); err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

func (visitorRepo) Erase(ctx context.Context, db postgres.DBTX, wid uuid.UUID, id string) error {
	org, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err = db.Exec(ctx, `UPDATE llm_usage SET visitor_id=NULL WHERE tenant_id=$1 AND visitor_id=$2`, org, id); err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `DELETE FROM widget_visitors WHERE tenant_id=$1 AND widget_id=$2 AND id=$3`, org, wid, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrVisitorNotFound
	}
	return nil
}

// nullableUUID binds an empty id (the first page) as NULL.
func nullableUUID(id string) any {
	if id == "" {
		return nil
	}
	return id
}

func (visitorRepo) VisitorSpendSince(ctx context.Context, db postgres.DBTX, widgetID uuid.UUID, visitorID string, since time.Time) (float64, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var spend float64
	err = db.QueryRow(ctx, `SELECT COALESCE(sum(cost_usd), 0)::float8 FROM llm_usage
		WHERE tenant_id = $1 AND widget_id = $2 AND visitor_id = $3 AND created_at >= $4`, tenantID, widgetID, visitorID, since).Scan(&spend)
	if err != nil {
		return 0, fmt.Errorf("sum visitor spend: %w", err)
	}
	return spend, nil
}
