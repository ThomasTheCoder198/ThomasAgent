// Package repository stores MCP keys; SQL only.
package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/orgsql"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// constraintAgentName is the unique constraint a duplicate (agent, name) violates.
const constraintAgentName = "uq_agent_mcp_keys_agent_name"

// Caps use float64 like the budget package; decimal rounding happens before writes, and sums stay in SQL numeric.
const keyColumns = `id, tenant_id, agent_id, name, key_prefix, rate_per_minute, daily_cap_usd::float8, expires_at,
	revoked_at, last_used_at, created_at, updated_at`

// KeyRepo stores MCP keys; every method but GetByHash scopes by the tenant in ctx (the org, set by RequireOrg) and
// takes the pool or a service transaction.
type KeyRepo interface {
	// LockAgent row-locks the Agent so concurrent creates count and insert one after the other; AGENT_NOT_FOUND when
	// the Agent is not in the tenant.
	LockAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) error
	// Insert stores key with the hash of its secret; MCP_KEY_NAME_CONFLICT when the Agent has a key of that name.
	Insert(ctx context.Context, db postgres.DBTX, key model.Key, hash []byte) (model.Key, error)
	// ListByAgent returns the Agent's keys newest first, strictly after (afterAt, afterID) when afterAt is set.
	ListByAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID, afterAt *time.Time, afterID string, limit int) ([]model.Key, error)
	Get(ctx context.Context, db postgres.DBTX, agentID, keyID uuid.UUID, forUpdate bool) (model.Key, error)
	// Update stores the name and limits; MCP_KEY_NAME_CONFLICT on a duplicate name.
	Update(ctx context.Context, db postgres.DBTX, key model.Key) (model.Key, error)
	// Revoke sets revoked_at once: a key already revoked keeps its first revocation time.
	Revoke(ctx context.Context, db postgres.DBTX, agentID, keyID uuid.UUID) (model.Key, error)
	// CountActive counts the Agent's keys that are not revoked (expired ones still hold a slot until revoked).
	CountActive(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) (int, error)
	// GetByHash finds a key by the hash of its secret and, unlike every other method, takes no tenant from ctx: a
	// bearer request carries only the secret, and the key's own tenant_id is what the caller then scopes the request to.
	GetByHash(ctx context.Context, db postgres.DBTX, hash []byte) (model.Key, error)
	// TouchLastUsed sets last_used_at to now unless it is already newer than olderThan (the resolution guard).
	TouchLastUsed(ctx context.Context, db postgres.DBTX, keyID uuid.UUID, olderThan time.Time) error
	// UsageToday sums per key the runs and LLM cost recorded since the given time; a key with no row is absent.
	UsageToday(ctx context.Context, db postgres.DBTX, keyIDs []uuid.UUID, since time.Time) (map[uuid.UUID]model.KeyUsage, error)
}

type keyRepo struct{}

func NewKeyRepo() KeyRepo { return keyRepo{} }

func scanKey(row pgx.Row) (model.Key, error) {
	var k model.Key
	err := row.Scan(&k.ID, &k.TenantID, &k.AgentID, &k.Name, &k.Prefix, &k.RatePerMinute, &k.DailyCapUSD, &k.ExpiresAt,
		&k.RevokedAt, &k.LastUsedAt, &k.CreatedAt, &k.UpdatedAt)
	var pgErr *pgconn.PgError
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return model.Key{}, errors.ErrMCPKeyNotFound
	case stderrors.As(err, &pgErr) && postgres.IsUniqueViolation(err) && pgErr.ConstraintName == constraintAgentName:
		return model.Key{}, errors.ErrMCPKeyNameConflict
	case err != nil:
		return model.Key{}, fmt.Errorf("scan mcp key: %w", err)
	}
	return k, nil
}

func (keyRepo) LockAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var id uuid.UUID
	err = db.QueryRow(ctx, `SELECT id FROM agents WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, agentID, tenantID).Scan(&id)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return errors.ErrAgentNotFound
	case err != nil:
		return fmt.Errorf("lock agent for mcp key: %w", err)
	}
	return nil
}

func (keyRepo) Insert(ctx context.Context, db postgres.DBTX, k model.Key, hash []byte) (model.Key, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Key{}, err
	}
	return scanKey(db.QueryRow(ctx, `INSERT INTO agent_mcp_keys (id, tenant_id, agent_id, name, key_prefix, key_hash,
		rate_per_minute, daily_cap_usd, expires_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING `+keyColumns,
		k.ID, tenantID, k.AgentID, k.Name, k.Prefix, hash, k.RatePerMinute, k.DailyCapUSD, k.ExpiresAt))
}

func (keyRepo) ListByAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID, afterAt *time.Time, afterID string, limit int) ([]model.Key, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var rows pgx.Rows
	if afterAt == nil {
		rows, err = db.Query(ctx, `SELECT `+keyColumns+` FROM agent_mcp_keys WHERE tenant_id = $1 AND agent_id = $2
			ORDER BY created_at DESC, id DESC LIMIT $3`, tenantID, agentID, limit)
	} else {
		rows, err = db.Query(ctx, `SELECT `+keyColumns+` FROM agent_mcp_keys WHERE tenant_id = $1 AND agent_id = $2
			AND (created_at, id) < ($3, $4::uuid) ORDER BY created_at DESC, id DESC LIMIT $5`, tenantID, agentID, *afterAt, afterID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list mcp keys: %w", err)
	}
	defer rows.Close()
	keys := []model.Key{}
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list mcp keys: %w", err)
	}
	return keys, nil
}

func (keyRepo) Get(ctx context.Context, db postgres.DBTX, agentID, keyID uuid.UUID, forUpdate bool) (model.Key, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Key{}, err
	}
	query := `SELECT ` + keyColumns + ` FROM agent_mcp_keys WHERE id = $1 AND agent_id = $2 AND tenant_id = $3`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	return scanKey(db.QueryRow(ctx, query, keyID, agentID, tenantID))
}

func (keyRepo) Update(ctx context.Context, db postgres.DBTX, k model.Key) (model.Key, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Key{}, err
	}
	return scanKey(db.QueryRow(ctx, `UPDATE agent_mcp_keys SET name = $4, rate_per_minute = $5, daily_cap_usd = $6,
		expires_at = $7, updated_at = now() WHERE id = $1 AND agent_id = $2 AND tenant_id = $3 RETURNING `+keyColumns,
		k.ID, k.AgentID, tenantID, k.Name, k.RatePerMinute, k.DailyCapUSD, k.ExpiresAt))
}

func (keyRepo) Revoke(ctx context.Context, db postgres.DBTX, agentID, keyID uuid.UUID) (model.Key, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Key{}, err
	}
	return scanKey(db.QueryRow(ctx, `UPDATE agent_mcp_keys SET revoked_at = COALESCE(revoked_at, now()), updated_at = now()
		WHERE id = $1 AND agent_id = $2 AND tenant_id = $3 RETURNING `+keyColumns, keyID, agentID, tenantID))
}

func (keyRepo) CountActive(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) (int, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var count int
	err = db.QueryRow(ctx, `SELECT count(*) FROM agent_mcp_keys WHERE tenant_id = $1 AND agent_id = $2 AND revoked_at IS NULL`,
		tenantID, agentID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count mcp keys: %w", err)
	}
	return count, nil
}

func (keyRepo) GetByHash(ctx context.Context, db postgres.DBTX, hash []byte) (model.Key, error) {
	return scanKey(db.QueryRow(ctx, `SELECT `+keyColumns+` FROM agent_mcp_keys WHERE key_hash = $1
		AND EXISTS (SELECT 1 FROM organizations o WHERE o.id = agent_mcp_keys.tenant_id AND `+orgsql.Live+`)`, hash))
}

func (keyRepo) TouchLastUsed(ctx context.Context, db postgres.DBTX, keyID uuid.UUID, olderThan time.Time) error {
	_, err := db.Exec(ctx, `UPDATE agent_mcp_keys SET last_used_at = now() WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < $2)`,
		keyID, olderThan)
	if err != nil {
		return fmt.Errorf("touch mcp key last_used_at: %w", err)
	}
	return nil
}

func (keyRepo) UsageToday(ctx context.Context, db postgres.DBTX, keyIDs []uuid.UUID, since time.Time) (map[uuid.UUID]model.KeyUsage, error) {
	usage := map[uuid.UUID]model.KeyUsage{}
	if len(keyIDs) == 0 {
		return usage, nil
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT mcp_key_id, count(DISTINCT run_id), COALESCE(sum(cost_usd), 0)::float8 FROM llm_usage
		WHERE tenant_id = $1 AND mcp_key_id = ANY($2) AND created_at >= $3 GROUP BY mcp_key_id`, tenantID, keyIDs, since)
	if err != nil {
		return nil, fmt.Errorf("sum mcp key usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var u model.KeyUsage
		if err := rows.Scan(&id, &u.Calls, &u.SpendUSD); err != nil {
			return nil, fmt.Errorf("scan mcp key usage: %w", err)
		}
		usage[id] = u
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sum mcp key usage: %w", err)
	}
	return usage, nil
}
