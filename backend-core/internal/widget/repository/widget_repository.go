package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/orgsql"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

// Caps use the budget package's float64; decimal rounding happens before writes, and sums stay in SQL numeric.
const widgetColumns = `id, agent_id, tenant_id, public_key, enabled, allowed_origins, citation_visibility, identity_form,
	greeting, accent_color, locale, daily_usd::float8, visitor_daily_usd::float8, retention_days, created_at, updated_at`

// WidgetRepo stores widgets; every method scopes by the tenant in ctx (the org, set by RequireOrg) and takes the pool
// or a service transaction.
type WidgetRepo interface {
	GetByAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) (model.Widget, error)
	GetByAgentForUpdate(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) (model.Widget, error)
	// GetByKey finds a widget by its public key and, unlike every other method, takes no tenant from ctx: a visitor's
	// request carries only the key, and the widget's own tenant_id is what the caller then scopes the request to.
	GetByKey(ctx context.Context, db postgres.DBTX, publicKey string) (model.Widget, error)
	Insert(ctx context.Context, db postgres.DBTX, widget model.Widget) (model.Widget, error)
	Update(ctx context.Context, db postgres.DBTX, widget model.Widget) (model.Widget, error)
	UpdateKey(ctx context.Context, db postgres.DBTX, id uuid.UUID, publicKey string) (model.Widget, error)
	// Delete removes the widget; its visitors and conversations go with it through the ON DELETE CASCADE keys.
	Delete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
	CountConversations(ctx context.Context, db postgres.DBTX, id uuid.UUID) (int, error)
	// SpendSince sums the cost of the widget's ledger rows created at or after since; rows of unknown cost add nothing.
	SpendSince(ctx context.Context, db postgres.DBTX, id uuid.UUID, since time.Time) (float64, error)
}

type widgetRepo struct{}

func NewWidgetRepo() WidgetRepo { return widgetRepo{} }

func scanWidget(row pgx.Row) (model.Widget, error) {
	var w model.Widget
	var citation, identity string
	err := row.Scan(&w.ID, &w.AgentID, &w.TenantID, &w.PublicKey, &w.Enabled, &w.AllowedOrigins, &citation, &identity,
		&w.Greeting, &w.AccentColor, &w.Locale, &w.DailyUSD, &w.VisitorDailyUSD, &w.RetentionDays, &w.CreatedAt, &w.UpdatedAt)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return model.Widget{}, errors.ErrWidgetNotFound
	case postgres.IsUniqueViolation(err):
		return model.Widget{}, errors.ErrWidgetAlreadyExists
	case err != nil:
		return model.Widget{}, fmt.Errorf("scan widget: %w", err)
	}
	w.CitationVisibility, w.IdentityForm = model.CitationVisibility(citation), model.IdentityForm(identity)
	if w.AllowedOrigins == nil {
		w.AllowedOrigins = []string{}
	}
	return w, nil
}

func (widgetRepo) GetByAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) (model.Widget, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Widget{}, err
	}
	return scanWidget(db.QueryRow(ctx, `SELECT `+widgetColumns+` FROM widgets WHERE agent_id = $1 AND tenant_id = $2`, agentID, tenantID))
}

func (widgetRepo) GetByAgentForUpdate(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) (model.Widget, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Widget{}, err
	}
	return scanWidget(db.QueryRow(ctx, `SELECT `+widgetColumns+` FROM widgets WHERE agent_id = $1 AND tenant_id = $2 FOR UPDATE`, agentID, tenantID))
}

func (widgetRepo) GetByKey(ctx context.Context, db postgres.DBTX, publicKey string) (model.Widget, error) {
	return scanWidget(db.QueryRow(ctx, `SELECT `+widgetColumns+` FROM widgets WHERE public_key = $1
	AND EXISTS (SELECT 1 FROM organizations o WHERE o.id = widgets.tenant_id AND `+orgsql.Live+`)`, publicKey))
}

func (widgetRepo) Insert(ctx context.Context, db postgres.DBTX, w model.Widget) (model.Widget, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Widget{}, err
	}
	return scanWidget(db.QueryRow(ctx, `INSERT INTO widgets (id, tenant_id, agent_id, public_key, enabled, allowed_origins,
		citation_visibility, identity_form, greeting, accent_color, locale, daily_usd, visitor_daily_usd, retention_days)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING `+widgetColumns,
		w.ID, tenantID, w.AgentID, w.PublicKey, w.Enabled, w.AllowedOrigins, string(w.CitationVisibility), string(w.IdentityForm),
		w.Greeting, w.AccentColor, w.Locale, w.DailyUSD, w.VisitorDailyUSD, w.RetentionDays))
}

func (widgetRepo) Update(ctx context.Context, db postgres.DBTX, w model.Widget) (model.Widget, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Widget{}, err
	}
	return scanWidget(db.QueryRow(ctx, `UPDATE widgets SET enabled = $3, allowed_origins = $4, citation_visibility = $5,
		identity_form = $6, greeting = $7, accent_color = $8, locale = $9, daily_usd = $10, visitor_daily_usd = $11,
		retention_days = $12, updated_at = now() WHERE id = $1 AND tenant_id = $2 RETURNING `+widgetColumns,
		w.ID, tenantID, w.Enabled, w.AllowedOrigins, string(w.CitationVisibility), string(w.IdentityForm), w.Greeting,
		w.AccentColor, w.Locale, w.DailyUSD, w.VisitorDailyUSD, w.RetentionDays))
}

func (widgetRepo) UpdateKey(ctx context.Context, db postgres.DBTX, id uuid.UUID, publicKey string) (model.Widget, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Widget{}, err
	}
	return scanWidget(db.QueryRow(ctx, `UPDATE widgets SET public_key = $3, updated_at = now() WHERE id = $1 AND tenant_id = $2
		RETURNING `+widgetColumns, id, tenantID, publicKey))
}

func (widgetRepo) Delete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `DELETE FROM widgets WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	if err != nil {
		return fmt.Errorf("delete widget: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrWidgetNotFound
	}
	return nil
}

func (widgetRepo) CountConversations(ctx context.Context, db postgres.DBTX, id uuid.UUID) (int, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM conversations WHERE widget_id = $1 AND tenant_id = $2`, id, tenantID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count widget conversations: %w", err)
	}
	return count, nil
}

func (widgetRepo) SpendSince(ctx context.Context, db postgres.DBTX, id uuid.UUID, since time.Time) (float64, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var spend float64
	err = db.QueryRow(ctx, `SELECT COALESCE(sum(cost_usd), 0)::float8 FROM llm_usage WHERE tenant_id = $1 AND widget_id = $2 AND created_at >= $3`,
		tenantID, id, since).Scan(&spend)
	if err != nil {
		return 0, fmt.Errorf("sum widget spend: %w", err)
	}
	return spend, nil
}
