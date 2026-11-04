package repository

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	serverColumns = `m.id, m.source_id, m.slug, m.name, m.url, m.transport, m.auth_kind, COALESCE(m.header_name, ''), m.secret_id,
		m.status, COALESCE(m.last_error_code, ''), m.last_checked_at, m.created_at, m.updated_at,
		(SELECT count(*) FROM tools t WHERE t.source_id = m.source_id AND t.tenant_id = m.tenant_id AND NOT t.missing),
		COALESCE((SELECT c.client_id FROM mcp_oauth_clients c WHERE c.server_id = m.id AND c.tenant_id = m.tenant_id), '')`
)

// ServerRepo stores the org's MCP servers; every method scopes by the tenant in ctx. A deleted server is invisible to
// every read.
type ServerRepo interface {
	List(ctx context.Context, db postgres.DBTX, after *pagination.Position, limit int) ([]mcpmodel.Server, error)
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (mcpmodel.Server, error)
	// GetForUpdate locks the live row, so patches, deletes and refreshes of one server run one at a time.
	GetForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (mcpmodel.Server, error)
	// Insert stores the server under its (already inserted) tool source; a taken live slug is MCP_SERVER_SLUG_TAKEN.
	Insert(ctx context.Context, db postgres.DBTX, server mcpmodel.Server) (mcpmodel.Server, error)
	// Update writes the operator-editable fields, the status and the secret reference.
	Update(ctx context.Context, db postgres.DBTX, server mcpmodel.Server) error
	// UpdateStatus records a probe (status, last error, check time) and nothing else.
	UpdateStatus(ctx context.Context, db postgres.DBTX, id uuid.UUID, update mcpmodel.StatusUpdate) error
	SoftDelete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
}

type serverRepo struct{}

func NewMCPServerRepo() ServerRepo { return serverRepo{} }

func scanServer(row pgx.Row) (mcpmodel.Server, error) {
	var s mcpmodel.Server
	var transport, authKind, status string
	err := row.Scan(&s.ID, &s.SourceID, &s.Slug, &s.Name, &s.URL, &transport, &authKind, &s.HeaderName, &s.SecretID,
		&status, &s.LastErrorCode, &s.LastCheckedAt, &s.CreatedAt, &s.UpdatedAt, &s.ToolCount, &s.OAuthClientID)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return mcpmodel.Server{}, errors.ErrMCPServerNotFound
	case err != nil:
		return mcpmodel.Server{}, fmt.Errorf("scan mcp server: %w", err)
	}
	s.Transport, s.AuthKind, s.Status, s.HasSecret = mcpx.Transport(transport), mcpmodel.AuthKind(authKind), mcpmodel.Status(status), s.SecretID != nil
	return s, nil
}

// List reads up to limit live servers by (slug, id) strictly after the position.
func (serverRepo) List(ctx context.Context, db postgres.DBTX, after *pagination.Position, limit int) ([]mcpmodel.Server, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var afterKey, afterID *string
	if after != nil {
		afterKey, afterID = &after.Key, &after.ID
	}
	rows, err := db.Query(ctx, `SELECT `+serverColumns+` FROM mcp_servers m
		WHERE m.tenant_id = $1 AND m.deleted_at IS NULL AND ($2::text IS NULL OR (m.slug, m.id) > ($2, $3::uuid))
		ORDER BY m.slug, m.id LIMIT $4`, tenantID, afterKey, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list mcp servers: %w", err)
	}
	defer rows.Close()
	servers := []mcpmodel.Server{}
	for rows.Next() {
		server, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		servers = append(servers, server)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list mcp servers: %w", err)
	}
	return servers, nil
}

func (serverRepo) Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (mcpmodel.Server, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return mcpmodel.Server{}, err
	}
	return scanServer(db.QueryRow(ctx, `SELECT `+serverColumns+` FROM mcp_servers m WHERE m.tenant_id = $1 AND m.id = $2 AND m.deleted_at IS NULL`, tenantID, id))
}

func (serverRepo) GetForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (mcpmodel.Server, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return mcpmodel.Server{}, err
	}
	// FOR UPDATE cannot lock the aggregate subquery's rows, so it names the server table.
	return scanServer(db.QueryRow(ctx, `SELECT `+serverColumns+` FROM mcp_servers m WHERE m.tenant_id = $1 AND m.id = $2 AND m.deleted_at IS NULL FOR UPDATE OF m`, tenantID, id))
}

func (serverRepo) Insert(ctx context.Context, db postgres.DBTX, server mcpmodel.Server) (mcpmodel.Server, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return mcpmodel.Server{}, err
	}
	var id uuid.UUID
	err = db.QueryRow(ctx, `INSERT INTO mcp_servers (tenant_id, source_id, slug, name, url, transport, auth_kind, header_name, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), $9) RETURNING id`,
		tenantID, server.SourceID, server.Slug, server.Name, server.URL, string(server.Transport), string(server.AuthKind), server.HeaderName,
		string(mcpmodel.StatusUnknown)).Scan(&id)
	switch {
	case postgres.IsUniqueViolation(err):
		return mcpmodel.Server{}, errors.ErrMCPServerSlugTaken
	case err != nil:
		return mcpmodel.Server{}, fmt.Errorf("insert mcp server: %w", err)
	}
	return scanServer(db.QueryRow(ctx, `SELECT `+serverColumns+` FROM mcp_servers m WHERE m.tenant_id = $1 AND m.id = $2`, tenantID, id))
}

func (serverRepo) Update(ctx context.Context, db postgres.DBTX, server mcpmodel.Server) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE mcp_servers SET name = $3, url = $4, transport = $5, auth_kind = $6, header_name = NULLIF($7, ''),
		secret_id = $8, status = $9, last_error_code = NULLIF($10, ''), updated_at = now()
		WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`,
		server.ID, tenantID, server.Name, server.URL, string(server.Transport), string(server.AuthKind), server.HeaderName,
		server.SecretID, string(server.Status), server.LastErrorCode)
	if err != nil {
		return fmt.Errorf("update mcp server: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrMCPServerNotFound
	}
	return nil
}

func (serverRepo) SoftDelete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE mcp_servers SET deleted_at = now(), updated_at = now() WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`, id, tenantID)
	if err != nil {
		return fmt.Errorf("delete mcp server: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrMCPServerNotFound
	}
	return nil
}

// UpdateStatus records the outcome of a probe. It touches nothing an operator edits, so a probe never overwrites a
// concurrent PATCH.
func (serverRepo) UpdateStatus(ctx context.Context, db postgres.DBTX, id uuid.UUID, update mcpmodel.StatusUpdate) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE mcp_servers SET status = $3, last_error_code = NULLIF($4, ''), last_checked_at = $5
		WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`, id, tenantID, string(update.Status), update.LastErrorCode, update.CheckedAt)
	if err != nil {
		return fmt.Errorf("update mcp server status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrMCPServerNotFound
	}
	return nil
}
