// Package repository is the SQL of the Google domain: the org's connection, its pending authorizations and its KB sources.
package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const connectionColumns = `tenant_id, id, email, access_secret_id, refresh_secret_id, expires_at, scopes, status, connected_at`

// ConnectionRepo stores the org's one Google connection; every method is scoped by the tenant in ctx.
type ConnectionRepo interface {
	Get(ctx context.Context, db postgres.DBTX) (googlemodel.Connection, bool, error)
	// GetForUpdate locks the row so a refresh and a reconnect cannot interleave their token swaps.
	GetForUpdate(ctx context.Context, db postgres.DBTX) (googlemodel.Connection, bool, error)
	// Upsert replaces the org's connection (a reconnect) and returns the previous row, when there was one, so the caller
	// can drop its vault secrets.
	Upsert(ctx context.Context, db postgres.DBTX, connection googlemodel.Connection) (googlemodel.Connection, bool, error)
	UpdateTokens(ctx context.Context, db postgres.DBTX, accessSecretID uuid.UUID, refreshSecretID *uuid.UUID, expiresAt time.Time) error
	SetStatus(ctx context.Context, db postgres.DBTX, status googlemodel.ConnectionStatus) error
	Delete(ctx context.Context, db postgres.DBTX) (googlemodel.Connection, bool, error)
}

type connectionRepo struct{}

func NewConnectionRepo() ConnectionRepo { return connectionRepo{} }

func scanConnection(row pgx.Row) (googlemodel.Connection, bool, error) {
	var c googlemodel.Connection
	err := row.Scan(&c.TenantID, &c.ID, &c.Email, &c.AccessSecretID, &c.RefreshSecretID, &c.ExpiresAt, &c.Scopes, &c.Status, &c.ConnectedAt)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return googlemodel.Connection{}, false, nil
	case err != nil:
		return googlemodel.Connection{}, false, fmt.Errorf("scan google connection: %w", err)
	}
	return c, true, nil
}

func (connectionRepo) Get(ctx context.Context, db postgres.DBTX) (googlemodel.Connection, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return googlemodel.Connection{}, false, err
	}
	return scanConnection(db.QueryRow(ctx, `SELECT `+connectionColumns+` FROM google_connections WHERE tenant_id = $1`, tenantID))
}

func (connectionRepo) GetForUpdate(ctx context.Context, db postgres.DBTX) (googlemodel.Connection, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return googlemodel.Connection{}, false, err
	}
	return scanConnection(db.QueryRow(ctx, `SELECT `+connectionColumns+` FROM google_connections WHERE tenant_id = $1 FOR UPDATE`, tenantID))
}

func (r connectionRepo) Upsert(ctx context.Context, db postgres.DBTX, c googlemodel.Connection) (googlemodel.Connection, bool, error) {
	previous, had, err := r.GetForUpdate(ctx, db)
	if err != nil {
		return googlemodel.Connection{}, false, err
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return googlemodel.Connection{}, false, err
	}
	if _, err := db.Exec(ctx, `INSERT INTO google_connections (tenant_id, id, email, access_secret_id, refresh_secret_id, expires_at, scopes, status, connected_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (tenant_id) DO UPDATE SET id = EXCLUDED.id, email = EXCLUDED.email, access_secret_id = EXCLUDED.access_secret_id,
			refresh_secret_id = EXCLUDED.refresh_secret_id, expires_at = EXCLUDED.expires_at, scopes = EXCLUDED.scopes,
			status = EXCLUDED.status, connected_at = EXCLUDED.connected_at`,
		tenantID, c.ID, c.Email, c.AccessSecretID, c.RefreshSecretID, c.ExpiresAt, c.Scopes, c.Status, c.ConnectedAt); err != nil {
		return googlemodel.Connection{}, false, fmt.Errorf("upsert google connection: %w", err)
	}
	return previous, had, nil
}

func (connectionRepo) UpdateTokens(ctx context.Context, db postgres.DBTX, accessSecretID uuid.UUID, refreshSecretID *uuid.UUID, expiresAt time.Time) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE google_connections SET access_secret_id = $2, refresh_secret_id = $3, expires_at = $4 WHERE tenant_id = $1`,
		tenantID, accessSecretID, refreshSecretID, expiresAt); err != nil {
		return fmt.Errorf("update google tokens: %w", err)
	}
	return nil
}

func (connectionRepo) SetStatus(ctx context.Context, db postgres.DBTX, status googlemodel.ConnectionStatus) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE google_connections SET status = $2 WHERE tenant_id = $1`, tenantID, status); err != nil {
		return fmt.Errorf("set google connection status: %w", err)
	}
	return nil
}

func (connectionRepo) Delete(ctx context.Context, db postgres.DBTX) (googlemodel.Connection, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return googlemodel.Connection{}, false, err
	}
	return scanConnection(db.QueryRow(ctx, `DELETE FROM google_connections WHERE tenant_id = $1 RETURNING `+connectionColumns, tenantID))
}
