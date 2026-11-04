package repository

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// fieldAppSlug is the manifest field a duplicate live slug is reported on.
	fieldAppSlug = "id"
	// sourceKindApp is tool_sources.kind of an App's source (ck_tool_sources_kind).
	sourceKindApp = "app"
)

// appSelect joins the App's tool source, so every read returns the id Agents enable.
const (
	appSelect = `SELECT a.id, a.slug, a.name, a.active_version_id, s.id, a.created_at, a.updated_at
		FROM apps a JOIN tool_sources s ON s.app_id = a.id AND s.tenant_id = a.tenant_id`
	versionColumns = `id, app_id, version, manifest_sha256, base_url, created_at`
)

// AppRepo stores an org's Apps and their versions; every method scopes by the tenant in ctx (the org, set by
// RequireOrg) and sees live apps only.
type AppRepo interface {
	FindLiveBySlug(ctx context.Context, db postgres.DBTX, slug string) (appmodel.App, error)
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.App, error)
	GetBySource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) (appmodel.App, error)
	GetForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.App, error)
	List(ctx context.Context, db postgres.DBTX, after *pagination.Position, limit int) ([]appmodel.AppSummary, error)
	Insert(ctx context.Context, db postgres.DBTX, app appmodel.App) (appmodel.App, error)
	InsertSource(ctx context.Context, db postgres.DBTX, appID uuid.UUID) (uuid.UUID, error)
	InsertVersion(ctx context.Context, db postgres.DBTX, version appmodel.AppVersion) (appmodel.AppVersion, error)
	FindVersion(ctx context.Context, db postgres.DBTX, appID uuid.UUID, version string) (appmodel.AppVersion, error)
	GetVersion(ctx context.Context, db postgres.DBTX, appID, versionID uuid.UUID) (appmodel.AppVersion, error)
	ListVersions(ctx context.Context, db postgres.DBTX, appID uuid.UUID) ([]appmodel.AppVersion, error)
	SetActive(ctx context.Context, db postgres.DBTX, appID, versionID uuid.UUID) error
	SoftDelete(ctx context.Context, db postgres.DBTX, appID uuid.UUID) error
}

type appRepo struct{}

func NewAppRepo() AppRepo { return appRepo{} }

func scanApp(row pgx.Row) (appmodel.App, error) {
	var app appmodel.App
	err := row.Scan(&app.ID, &app.Slug, &app.Name, &app.ActiveVersionID, &app.SourceID, &app.CreatedAt, &app.UpdatedAt)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return appmodel.App{}, errors.ErrAppNotFound
	case err != nil:
		return appmodel.App{}, fmt.Errorf("scan app: %w", err)
	}
	return app, nil
}

func (appRepo) FindLiveBySlug(ctx context.Context, db postgres.DBTX, slug string) (appmodel.App, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.App{}, err
	}
	return scanApp(db.QueryRow(ctx, appSelect+` WHERE a.tenant_id = $1 AND a.slug = $2 AND a.deleted_at IS NULL`, tenantID, slug))
}

// GetBySource finds the live app a tool source belongs to; a source of another kind or tenant is not found.
func (appRepo) GetBySource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) (appmodel.App, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.App{}, err
	}
	return scanApp(db.QueryRow(ctx, appSelect+` WHERE a.tenant_id = $1 AND s.id = $2 AND a.deleted_at IS NULL`, tenantID, sourceID))
}

func (appRepo) Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.App, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.App{}, err
	}
	return scanApp(db.QueryRow(ctx, appSelect+` WHERE a.tenant_id = $1 AND a.id = $2 AND a.deleted_at IS NULL`, tenantID, id))
}

// GetForUpdate locks the apps row only (FOR UPDATE OF a): the source row is never written by the service.
func (appRepo) GetForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.App, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.App{}, err
	}
	return scanApp(db.QueryRow(ctx, appSelect+` WHERE a.tenant_id = $1 AND a.id = $2 AND a.deleted_at IS NULL FOR UPDATE OF a`, tenantID, id))
}

// List returns up to limit live apps by (slug, id) after the position; ToolCount is the tool count of the active
// version's manifest.
func (appRepo) List(ctx context.Context, db postgres.DBTX, after *pagination.Position, limit int) ([]appmodel.AppSummary, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var afterKey, afterID *string
	if after != nil {
		afterKey, afterID = &after.Key, &after.ID
	}
	rows, err := db.Query(ctx, `SELECT a.id, a.slug, a.name, a.active_version_id, s.id, a.created_at, a.updated_at,
			COALESCE(v.version, ''), COALESCE(jsonb_array_length(v.manifest -> 'tools'), 0)
		FROM apps a
		JOIN tool_sources s ON s.app_id = a.id AND s.tenant_id = a.tenant_id
		LEFT JOIN app_versions v ON v.id = a.active_version_id AND v.tenant_id = a.tenant_id
		WHERE a.tenant_id = $1 AND a.deleted_at IS NULL AND ($2::text IS NULL OR (a.slug, a.id) > ($2, $3::uuid))
		ORDER BY a.slug, a.id LIMIT $4`, tenantID, afterKey, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	defer rows.Close()
	summaries := []appmodel.AppSummary{}
	for rows.Next() {
		var s appmodel.AppSummary
		if err := rows.Scan(&s.ID, &s.Slug, &s.Name, &s.ActiveVersionID, &s.SourceID, &s.CreatedAt, &s.UpdatedAt, &s.ActiveVersion, &s.ToolCount); err != nil {
			return nil, fmt.Errorf("scan app summary: %w", err)
		}
		summaries = append(summaries, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	return summaries, nil
}

// Insert stores the app row (without its source). A live app already owning the slug in this org is TAKEN: the
// service looks the slug up first, so this only answers a concurrent upload of a new app.
func (appRepo) Insert(ctx context.Context, db postgres.DBTX, app appmodel.App) (appmodel.App, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.App{}, err
	}
	_, err = db.Exec(ctx, `INSERT INTO apps (id, tenant_id, slug, name, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		app.ID, tenantID, app.Slug, app.Name, app.CreatedAt, app.UpdatedAt)
	switch {
	case postgres.IsUniqueViolation(err):
		return appmodel.App{}, errors.FieldConflict(fieldAppSlug)
	case err != nil:
		return appmodel.App{}, fmt.Errorf("insert app: %w", err)
	}
	return app, nil
}

func (appRepo) InsertSource(ctx context.Context, db postgres.DBTX, appID uuid.UUID) (uuid.UUID, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	if err := db.QueryRow(ctx, `INSERT INTO tool_sources (tenant_id, kind, app_id) VALUES ($1, $2, $3) RETURNING id`,
		tenantID, sourceKindApp, appID).Scan(&id); err != nil {
		return uuid.Nil, fmt.Errorf("insert tool source: %w", err)
	}
	return id, nil
}

// InsertVersion stores one immutable version; a concurrent upload of the same (app, version) is APP_VERSION_EXISTS.
func (appRepo) InsertVersion(ctx context.Context, db postgres.DBTX, version appmodel.AppVersion) (appmodel.AppVersion, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.AppVersion{}, err
	}
	stored, err := json.Marshal(version.Manifest)
	if err != nil {
		return appmodel.AppVersion{}, fmt.Errorf("encode manifest: %w", err)
	}
	_, err = db.Exec(ctx, `INSERT INTO app_versions (id, tenant_id, app_id, version, manifest, manifest_sha256, base_url, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		version.ID, tenantID, version.AppID, version.Version, stored, version.SHA256, version.BaseURL, version.CreatedAt)
	switch {
	case postgres.IsUniqueViolation(err):
		return appmodel.AppVersion{}, errors.ErrAppVersionExists
	case err != nil:
		return appmodel.AppVersion{}, fmt.Errorf("insert app version: %w", err)
	}
	return version, nil
}

func scanVersion(row pgx.Row, withManifest bool) (appmodel.AppVersion, error) {
	var v appmodel.AppVersion
	var stored []byte
	var err error
	if withManifest {
		err = row.Scan(&v.ID, &v.AppID, &v.Version, &v.SHA256, &v.BaseURL, &v.CreatedAt, &stored)
	} else {
		err = row.Scan(&v.ID, &v.AppID, &v.Version, &v.SHA256, &v.BaseURL, &v.CreatedAt)
	}
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return appmodel.AppVersion{}, errors.ErrAppVersionNotFound
	case err != nil:
		return appmodel.AppVersion{}, fmt.Errorf("scan app version: %w", err)
	}
	if withManifest {
		if err := json.Unmarshal(stored, &v.Manifest); err != nil {
			return appmodel.AppVersion{}, fmt.Errorf("decode manifest: %w", err)
		}
	}
	return v, nil
}

func (appRepo) FindVersion(ctx context.Context, db postgres.DBTX, appID uuid.UUID, version string) (appmodel.AppVersion, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.AppVersion{}, err
	}
	return scanVersion(db.QueryRow(ctx, `SELECT `+versionColumns+`, manifest FROM app_versions
		WHERE tenant_id = $1 AND app_id = $2 AND version = $3`, tenantID, appID, version), true)
}

// GetVersion reads one version of this app only: another app's version id is not found even in the same org.
func (appRepo) GetVersion(ctx context.Context, db postgres.DBTX, appID, versionID uuid.UUID) (appmodel.AppVersion, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.AppVersion{}, err
	}
	return scanVersion(db.QueryRow(ctx, `SELECT `+versionColumns+`, manifest FROM app_versions
		WHERE tenant_id = $1 AND app_id = $2 AND id = $3`, tenantID, appID, versionID), true)
}

// ListVersions returns the newest first and leaves the manifests out: a manifest can be 256 KB.
func (appRepo) ListVersions(ctx context.Context, db postgres.DBTX, appID uuid.UUID) ([]appmodel.AppVersion, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+versionColumns+` FROM app_versions
		WHERE tenant_id = $1 AND app_id = $2 ORDER BY created_at DESC, id DESC`, tenantID, appID)
	if err != nil {
		return nil, fmt.Errorf("list app versions: %w", err)
	}
	defer rows.Close()
	versions := []appmodel.AppVersion{}
	for rows.Next() {
		v, err := scanVersion(rows, false)
		if err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list app versions: %w", err)
	}
	return versions, nil
}

// SetActive points the app at one of its own versions: the deferred composite FK refuses another app's version at
// commit, and the service has already checked it through GetVersion.
func (appRepo) SetActive(ctx context.Context, db postgres.DBTX, appID, versionID uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE apps SET active_version_id = $3, updated_at = now()
		WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`, appID, tenantID, versionID)
	if err != nil {
		return fmt.Errorf("set active app version: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrAppNotFound
	}
	return nil
}

// SoftDelete hides the app and takes it off every Agent. Its versions and tool rows stay for the audit trail; the
// slug becomes free for a new app.
func (appRepo) SoftDelete(ctx context.Context, db postgres.DBTX, appID uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE apps SET deleted_at = now(), updated_at = now()
		WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`, appID, tenantID)
	if err != nil {
		return fmt.Errorf("delete app: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrAppNotFound
	}
	if _, err := db.Exec(ctx, `DELETE FROM agent_tool_sources WHERE tenant_id = $1
		AND source_id IN (SELECT id FROM tool_sources WHERE tenant_id = $1 AND app_id = $2)`, tenantID, appID); err != nil {
		return fmt.Errorf("detach app from agents: %w", err)
	}
	return nil
}
