package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const oauthTokenColumns = `server_id, access_secret_id, refresh_secret_id, expires_at, scope, created_at, updated_at`

// OAuthTokenRepo stores the token references of connected servers; the tokens themselves stay in the vault. Every
// method scopes by the tenant in ctx.
type OAuthTokenRepo interface {
	Get(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthToken, bool, error)
	// Upsert points the server at new secrets. The caller deletes the previous secrets afterwards: the foreign keys need
	// the row moved first.
	Upsert(ctx context.Context, db postgres.DBTX, serverID, accessSecretID uuid.UUID, refreshSecretID *uuid.UUID, expiresAt *time.Time, scope string) error
	// Delete removes the row and returns it, so the caller can delete its secrets.
	Delete(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthToken, bool, error)
}

type oauthTokenRepo struct{}

func NewOAuthTokenRepo() OAuthTokenRepo { return oauthTokenRepo{} }

func scanOAuthToken(row pgx.Row) (mcpmodel.OAuthToken, error) {
	var t mcpmodel.OAuthToken
	err := row.Scan(&t.ServerID, &t.AccessSecretID, &t.RefreshSecretID, &t.ExpiresAt, &t.Scope, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

func (oauthTokenRepo) Get(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthToken, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return mcpmodel.OAuthToken{}, false, err
	}
	token, err := scanOAuthToken(db.QueryRow(ctx, `SELECT `+oauthTokenColumns+` FROM mcp_oauth_tokens WHERE tenant_id = $1 AND server_id = $2`, tenantID, serverID))
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return mcpmodel.OAuthToken{}, false, nil
	case err != nil:
		return mcpmodel.OAuthToken{}, false, fmt.Errorf("get mcp oauth token: %w", err)
	}
	return token, true, nil
}

func (oauthTokenRepo) Upsert(ctx context.Context, db postgres.DBTX, serverID, accessSecretID uuid.UUID, refreshSecretID *uuid.UUID, expiresAt *time.Time, scope string) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `INSERT INTO mcp_oauth_tokens AS t (server_id, tenant_id, access_secret_id, refresh_secret_id, expires_at, scope)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (server_id) DO UPDATE SET access_secret_id = EXCLUDED.access_secret_id, refresh_secret_id = EXCLUDED.refresh_secret_id,
			expires_at = EXCLUDED.expires_at, scope = EXCLUDED.scope, updated_at = now()
		WHERE t.tenant_id = EXCLUDED.tenant_id`, serverID, tenantID, accessSecretID, refreshSecretID, expiresAt, scope); err != nil {
		return fmt.Errorf("upsert mcp oauth token: %w", err)
	}
	return nil
}

func (oauthTokenRepo) Delete(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthToken, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return mcpmodel.OAuthToken{}, false, err
	}
	token, err := scanOAuthToken(db.QueryRow(ctx, `DELETE FROM mcp_oauth_tokens WHERE tenant_id = $1 AND server_id = $2 RETURNING `+oauthTokenColumns, tenantID, serverID))
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return mcpmodel.OAuthToken{}, false, nil
	case err != nil:
		return mcpmodel.OAuthToken{}, false, fmt.Errorf("delete mcp oauth token: %w", err)
	}
	return token, true, nil
}
