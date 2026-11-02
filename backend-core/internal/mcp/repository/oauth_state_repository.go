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

// OAuthStateRepo stores the pending authorizations. Insert and the deletes are scoped by the tenant in ctx; Consume is
// the one method that is not, because the callback arrives with no org and learns the tenant from the state itself (R19).
type OAuthStateRepo interface {
	Insert(ctx context.Context, db postgres.DBTX, state mcpmodel.OAuthState) error
	// Consume deletes and returns the state when it belongs to userID. The delete makes a state single use even under
	// two concurrent callbacks; another user's attempt finds nothing and leaves the state alone.
	Consume(ctx context.Context, db postgres.DBTX, state string, userID uuid.UUID) (mcpmodel.OAuthState, bool, error)
	// DeleteExpired removes the tenant's states that ended before now and returns their verifier secrets.
	DeleteExpired(ctx context.Context, db postgres.DBTX, now time.Time) ([]uuid.UUID, error)
	// DeleteForServer removes every pending state of a server and returns their verifier secrets.
	DeleteForServer(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) ([]uuid.UUID, error)
}

type oauthStateRepo struct{}

func NewOAuthStateRepo() OAuthStateRepo { return oauthStateRepo{} }

func (oauthStateRepo) Insert(ctx context.Context, db postgres.DBTX, state mcpmodel.OAuthState) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `INSERT INTO mcp_oauth_states (state, tenant_id, server_id, user_id, code_verifier_secret_id, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, state.State, tenantID, state.ServerID, state.UserID, state.VerifierSecretID, state.ExpiresAt); err != nil {
		return fmt.Errorf("insert mcp oauth state: %w", err)
	}
	return nil
}

func (oauthStateRepo) Consume(ctx context.Context, db postgres.DBTX, state string, userID uuid.UUID) (mcpmodel.OAuthState, bool, error) {
	var out mcpmodel.OAuthState
	err := db.QueryRow(ctx, `DELETE FROM mcp_oauth_states WHERE state = $1 AND user_id = $2
		RETURNING state, tenant_id, server_id, user_id, code_verifier_secret_id, expires_at`, state, userID).
		Scan(&out.State, &out.TenantID, &out.ServerID, &out.UserID, &out.VerifierSecretID, &out.ExpiresAt)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return mcpmodel.OAuthState{}, false, nil
	case err != nil:
		return mcpmodel.OAuthState{}, false, fmt.Errorf("consume mcp oauth state: %w", err)
	}
	return out, true, nil
}

func (oauthStateRepo) DeleteExpired(ctx context.Context, db postgres.DBTX, now time.Time) ([]uuid.UUID, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	return collectSecretIDs(ctx, db, `DELETE FROM mcp_oauth_states WHERE tenant_id = $1 AND expires_at < $2 RETURNING code_verifier_secret_id`, tenantID, now)
}

func (oauthStateRepo) DeleteForServer(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) ([]uuid.UUID, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	return collectSecretIDs(ctx, db, `DELETE FROM mcp_oauth_states WHERE tenant_id = $1 AND server_id = $2 RETURNING code_verifier_secret_id`, tenantID, serverID)
}

func collectSecretIDs(ctx context.Context, db postgres.DBTX, query string, args ...any) ([]uuid.UUID, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("delete mcp oauth states: %w", err)
	}
	defer rows.Close()
	ids := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("delete mcp oauth states: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delete mcp oauth states: %w", err)
	}
	return ids, nil
}
