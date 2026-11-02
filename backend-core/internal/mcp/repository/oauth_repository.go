package repository

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const oauthClientColumns = `server_id, issuer, authorization_endpoint, token_endpoint, COALESCE(registration_endpoint, ''),
	COALESCE(client_id, ''), client_secret_id, scopes, resource, created_at, updated_at`

// OAuthClientRepo stores the OAuth metadata and client of each MCP server; every method scopes by the tenant in ctx.
type OAuthClientRepo interface {
	Get(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthClient, bool, error)
	UpsertMetadata(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, meta mcpmodel.OAuthMetadata) (mcpmodel.OAuthClient, error)
	SetClientID(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, clientID string) (bool, error)
	SetCredentials(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, clientID string, secretID *uuid.UUID) error
	// Delete removes the row and returns it, so the caller can delete the client secret it referenced.
	Delete(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthClient, bool, error)
}

type oauthClientRepo struct{}

func NewOAuthClientRepo() OAuthClientRepo { return oauthClientRepo{} }

func scanOAuthClient(row pgx.Row) (mcpmodel.OAuthClient, error) {
	var c mcpmodel.OAuthClient
	err := row.Scan(&c.ServerID, &c.Issuer, &c.AuthorizationEndpoint, &c.TokenEndpoint, &c.RegistrationEndpoint,
		&c.ClientID, &c.ClientSecretID, &c.Scopes, &c.Resource, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return mcpmodel.OAuthClient{}, err
	}
	return c, nil
}

func (oauthClientRepo) Get(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthClient, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return mcpmodel.OAuthClient{}, false, err
	}
	client, err := scanOAuthClient(db.QueryRow(ctx, `SELECT `+oauthClientColumns+` FROM mcp_oauth_clients WHERE tenant_id = $1 AND server_id = $2`, tenantID, serverID))
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return mcpmodel.OAuthClient{}, false, nil
	case err != nil:
		return mcpmodel.OAuthClient{}, false, fmt.Errorf("get mcp oauth client: %w", err)
	}
	return client, true, nil
}

// UpsertMetadata keeps the client id and secret reference only while the issuer stays the same: a client registered
// with one authorization server means nothing to another.
func (oauthClientRepo) UpsertMetadata(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, meta mcpmodel.OAuthMetadata) (mcpmodel.OAuthClient, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return mcpmodel.OAuthClient{}, err
	}
	scopes := meta.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	client, err := scanOAuthClient(db.QueryRow(ctx, `INSERT INTO mcp_oauth_clients AS c
		(server_id, tenant_id, issuer, authorization_endpoint, token_endpoint, registration_endpoint, scopes, resource)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8)
		ON CONFLICT (server_id) DO UPDATE SET
			client_id = CASE WHEN c.issuer = EXCLUDED.issuer THEN c.client_id ELSE NULL END,
			client_secret_id = CASE WHEN c.issuer = EXCLUDED.issuer THEN c.client_secret_id ELSE NULL END,
			issuer = EXCLUDED.issuer, authorization_endpoint = EXCLUDED.authorization_endpoint, token_endpoint = EXCLUDED.token_endpoint,
			registration_endpoint = EXCLUDED.registration_endpoint, scopes = EXCLUDED.scopes, resource = EXCLUDED.resource,
			updated_at = now()
		WHERE c.tenant_id = EXCLUDED.tenant_id
		RETURNING `+oauthClientColumns,
		serverID, tenantID, meta.Issuer, meta.AuthorizationEndpoint, meta.TokenEndpoint, meta.RegistrationEndpoint, scopes, meta.Resource))
	if err != nil {
		return mcpmodel.OAuthClient{}, fmt.Errorf("upsert mcp oauth client: %w", err)
	}
	return client, nil
}

func (oauthClientRepo) SetClientID(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, clientID string) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, `UPDATE mcp_oauth_clients SET client_id = $3, updated_at = now()
		WHERE server_id = $1 AND tenant_id = $2 AND client_id IS NULL`, serverID, tenantID, clientID)
	if err != nil {
		return false, fmt.Errorf("set mcp oauth client id: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (oauthClientRepo) SetCredentials(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, clientID string, secretID *uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE mcp_oauth_clients SET client_id = $3, client_secret_id = $4, updated_at = now()
		WHERE server_id = $1 AND tenant_id = $2`, serverID, tenantID, clientID, secretID); err != nil {
		return fmt.Errorf("set mcp oauth credentials: %w", err)
	}
	return nil
}

func (oauthClientRepo) Delete(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthClient, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return mcpmodel.OAuthClient{}, false, err
	}
	client, err := scanOAuthClient(db.QueryRow(ctx, `DELETE FROM mcp_oauth_clients WHERE tenant_id = $1 AND server_id = $2 RETURNING `+oauthClientColumns, tenantID, serverID))
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return mcpmodel.OAuthClient{}, false, nil
	case err != nil:
		return mcpmodel.OAuthClient{}, false, fmt.Errorf("delete mcp oauth client: %w", err)
	}
	return client, true, nil
}
