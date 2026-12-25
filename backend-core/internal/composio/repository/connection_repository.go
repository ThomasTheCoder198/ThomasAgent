package repository

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const connectionColumns = `source_id, toolkits, COALESCE(user_id, ''), COALESCE(session_id, ''), COALESCE(mcp_url, ''),
	session_toolkits, status, COALESCE(last_error_code, ''), created_at, updated_at`

// ConnectionRepo stores the org's one Composio connection; every method scopes by the tenant in ctx.
type ConnectionRepo interface {
	// Get returns the connection, or COMPOSIO_NOT_CONFIGURED when the org never stored a key.
	Get(ctx context.Context, db postgres.DBTX) (composiomodel.Connection, error)
	// GetForUpdate locks the row, so settings changes and session creation of one org run one at a time.
	GetForUpdate(ctx context.Context, db postgres.DBTX) (composiomodel.Connection, error)
	Insert(ctx context.Context, db postgres.DBTX, connection composiomodel.Connection) error
	// UpdateSettings writes the toolkits and the session columns together with the status; the key and the source are
	// never changed here.
	UpdateSettings(ctx context.Context, db postgres.DBTX, connection composiomodel.Connection) error
	// UpdateStatus records the outcome of a session attempt and nothing else.
	UpdateStatus(ctx context.Context, db postgres.DBTX, status composiomodel.Status, lastErrorCode string) error
	// DeleteSource removes the org's composio tool source; the connection, the tools and the Agent enablements cascade.
	DeleteSource(ctx context.Context, db postgres.DBTX, connection composiomodel.Connection) error
}

type connectionRepo struct{}

func NewConnectionRepo() ConnectionRepo { return connectionRepo{} }

func scanConnection(row pgx.Row) (composiomodel.Connection, error) {
	var c composiomodel.Connection
	var status string
	err := row.Scan(&c.SourceID, &c.Toolkits, &c.UserID, &c.SessionID, &c.MCPURL, &c.SessionToolkits, &status,
		&c.LastErrorCode, &c.CreatedAt, &c.UpdatedAt)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return composiomodel.Connection{}, errors.ErrComposioNotConfigured
	case err != nil:
		return composiomodel.Connection{}, fmt.Errorf("scan composio connection: %w", err)
	}
	c.Status = composiomodel.Status(status)
	return c, nil
}

func (connectionRepo) Get(ctx context.Context, db postgres.DBTX) (composiomodel.Connection, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return composiomodel.Connection{}, err
	}
	return scanConnection(db.QueryRow(ctx, `SELECT `+connectionColumns+` FROM composio_connections WHERE tenant_id = $1`, tenantID))
}

func (connectionRepo) GetForUpdate(ctx context.Context, db postgres.DBTX) (composiomodel.Connection, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return composiomodel.Connection{}, err
	}
	return scanConnection(db.QueryRow(ctx, `SELECT `+connectionColumns+` FROM composio_connections WHERE tenant_id = $1 FOR UPDATE`, tenantID))
}

func (connectionRepo) Insert(ctx context.Context, db postgres.DBTX, c composiomodel.Connection) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO composio_connections (tenant_id, source_id, toolkits, user_id, status)
		VALUES ($1, $2, $3, $4, $5)`, tenantID, c.SourceID, nonNil(c.Toolkits), c.UserID, string(c.Status))
	if err != nil {
		return fmt.Errorf("insert composio connection: %w", err)
	}
	return nil
}

func (connectionRepo) UpdateSettings(ctx context.Context, db postgres.DBTX, c composiomodel.Connection) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE composio_connections SET toolkits = $2, session_id = NULLIF($3, ''), mcp_url = NULLIF($4, ''),
		session_toolkits = $5, status = $6, last_error_code = NULLIF($7, ''), updated_at = now() WHERE tenant_id = $1`,
		tenantID, nonNil(c.Toolkits), c.SessionID, c.MCPURL, nonNil(c.SessionToolkits), string(c.Status), c.LastErrorCode)
	if err != nil {
		return fmt.Errorf("update composio connection: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrComposioNotConfigured
	}
	return nil
}

func (connectionRepo) UpdateStatus(ctx context.Context, db postgres.DBTX, status composiomodel.Status, lastErrorCode string) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE composio_connections SET status = $2, last_error_code = NULLIF($3, ''), updated_at = now() WHERE tenant_id = $1`,
		tenantID, string(status), lastErrorCode)
	if err != nil {
		return fmt.Errorf("update composio status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrComposioNotConfigured
	}
	return nil
}

func (connectionRepo) DeleteSource(ctx context.Context, db postgres.DBTX, c composiomodel.Connection) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `DELETE FROM tool_sources WHERE id = $1 AND tenant_id = $2 AND kind = $3`, c.SourceID, tenantID, appmodel.SourceKindComposio)
	if err != nil {
		return fmt.Errorf("delete composio tool source: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrComposioNotConfigured
	}
	return nil
}

// nonNil keeps an empty list as '{}' rather than NULL (both array columns are NOT NULL).
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
