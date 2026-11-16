package service

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/manifest"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// AppRepository is what the service needs of the app tables (rule 2: declared by the consumer). Every method scopes
// by the tenant in ctx.
type AppRepository interface {
	FindLiveBySlug(ctx context.Context, db postgres.DBTX, slug string) (appmodel.App, error)
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.App, error)
	// GetBySource finds the live app a tool source belongs to.
	GetBySource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) (appmodel.App, error)
	// GetForUpdate locks the live app row, so uploads, activations and deletes of one app run one at a time.
	GetForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.App, error)
	// List reads at most limit live apps ordered by (slug, id), strictly after the position.
	List(ctx context.Context, db postgres.DBTX, after *pagination.Position, limit int) ([]appmodel.AppSummary, error)
	Insert(ctx context.Context, db postgres.DBTX, app appmodel.App) (appmodel.App, error)
	InsertSource(ctx context.Context, db postgres.DBTX, appID uuid.UUID) (uuid.UUID, error)
	InsertVersion(ctx context.Context, db postgres.DBTX, version appmodel.AppVersion) (appmodel.AppVersion, error)
	FindVersion(ctx context.Context, db postgres.DBTX, appID uuid.UUID, version string) (appmodel.AppVersion, error)
	GetVersion(ctx context.Context, db postgres.DBTX, appID, versionID uuid.UUID) (appmodel.AppVersion, error)
	// ListVersions returns the versions newest first, without their manifests.
	ListVersions(ctx context.Context, db postgres.DBTX, appID uuid.UUID) ([]appmodel.AppVersion, error)
	SetActive(ctx context.Context, db postgres.DBTX, appID, versionID uuid.UUID) error
	SoftDelete(ctx context.Context, db postgres.DBTX, appID uuid.UUID) error
}

// ToolRepository is what the service needs of the tools table.
type ToolRepository interface {
	ListBySource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]appmodel.Tool, error)
	Upsert(ctx context.Context, db postgres.DBTX, tool appmodel.Tool) (appmodel.Tool, error)
	// Get and Update see tools of live apps only (index "Soft delete").
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.Tool, error)
	Update(ctx context.Context, db postgres.DBTX, tool appmodel.Tool) error
	// ListBySourceWithDetails, GetExternalForUpdate and MarkReviewed serve the PATCH of an MCP or Composio tool (R6).
	ListBySourceWithDetails(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error)
	GetExternalForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.ExternalToolRow, error)
	MarkReviewed(ctx context.Context, db postgres.DBTX, id uuid.UUID) (bool, error)
}

// AgentSourceRepository is what the service needs of agent_tool_sources and the offer join.
type AgentSourceRepository interface {
	// LockAgent serializes replacements before source validation and the cap check.
	LockAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) error
	// List returns the source ids enabled for the Agent, in a stable order.
	List(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]uuid.UUID, error)
	// Replace makes sourceIDs the Agent's whole set.
	Replace(ctx context.Context, db postgres.DBTX, agentID uuid.UUID, sourceIDs []uuid.UUID) error
	// SourceStates answers for the ids that are sources of this tenant; any other id is simply absent.
	SourceStates(ctx context.Context, db postgres.DBTX, ids []uuid.UUID) ([]appmodel.SourceState, error)
	// OfferedForSources and OfferedForAgent list the tools of live apps' active versions whose policy is not off.
	OfferedForSources(ctx context.Context, db postgres.DBTX, sourceIDs []uuid.UUID) ([]appmodel.OfferedAppTool, error)
	OfferedForAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]appmodel.OfferedAppTool, error)
	// OfferedExternalForSources and OfferedExternalForAgent list the MCP tools offered under the same rules; they also
	// leave out a tool waiting for review or missing from the last sync (R6, R18).
	OfferedExternalForSources(ctx context.Context, db postgres.DBTX, sourceIDs []uuid.UUID) ([]appmodel.OfferedExternalTool, error)
	OfferedExternalForAgent(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) ([]appmodel.OfferedExternalTool, error)
}

// ToolCallRepository reads the tool-call audit rows of the tenant, newest first.
type ToolCallRepository interface {
	List(ctx context.Context, db postgres.DBTX, appID *uuid.UUID, after *appmodel.ToolCallPosition, limit int) ([]appmodel.ToolCallRow, error)
}

// AgentReader checks that an Agent exists in the tenant (rule 2: declared by the consumer; agent service Get).
type AgentReader interface {
	Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error)
}

// TxRunner opens the transaction a step runs in; postgres.Transactor implements it.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// AuditWriter records an audit row in the caller's transaction; audit.Writer implements it.
type AuditWriter interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

// AppService is the org's App registry: immutable versions, activation and the operator's tool rows (R14–R17).
type AppService interface {
	List(ctx context.Context, params pagination.Params) (pagination.Page[appmodel.AppSummary], error)
	Get(ctx context.Context, appID uuid.UUID) (appmodel.AppDetail, error)
	Upload(ctx context.Context, in appmodel.UploadInput) (appmodel.UploadResult, error)
	Activate(ctx context.Context, appID, versionID uuid.UUID) (appmodel.AppDetail, error)
	Delete(ctx context.Context, appID uuid.UUID) error

	// UpdateTool changes a tool's policy and/or public flag; public needs the active manifest's consent (R7).
	UpdateTool(ctx context.Context, toolID uuid.UUID, in appmodel.ToolUpdate) (appmodel.ToolView, error)
	// SetAgentSources replaces the Apps enabled for an Agent (R17); AgentSources reads them back.
	SetAgentSources(ctx context.Context, agentID uuid.UUID, sourceIDs []uuid.UUID) error
	AgentSources(ctx context.Context, agentID uuid.UUID) (appmodel.AgentSources, error)
	PreviewAgentSources(ctx context.Context, agentID uuid.UUID, sourceIDs []uuid.UUID) (appmodel.AgentSources, error)
	// OfferedTools is what the chat toolset builder offers an Agent: enabled, live, active, policy not off.
	OfferedTools(ctx context.Context, agentID uuid.UUID) ([]appmodel.OfferedAppTool, error)
	// OfferedExternalTools is the same for the Agent's enabled MCP servers, with the model-visible names set (R3).
	OfferedExternalTools(ctx context.Context, agentID uuid.UUID) ([]appmodel.OfferedExternalTool, error)
	// ListToolCalls pages the audited tool calls of the org, newest first.
	ListToolCalls(ctx context.Context, q appmodel.ToolCallQuery) (pagination.Page[appmodel.ToolCallRow], error)
}

type AppServiceImpl struct {
	apps        AppRepository
	tools       ToolRepository
	sources     AgentSourceRepository
	calls       ToolCallRepository
	agents      AgentReader
	tx          TxRunner
	audit       AuditWriter
	limits      manifest.Limits
	kbToolCount func() int
	maxTools    int
	now         func() time.Time
}

// NewAppService wires the registry. kbToolCount is the number of KB tools every Agent offers, read on every use because
// ragx's manifest can change it; the service cannot import the chat package, so the container passes it.
func NewAppService(apps AppRepository, tools ToolRepository, sources AgentSourceRepository, calls ToolCallRepository, agents AgentReader,
	tx TxRunner, audit AuditWriter, cfg config.CustomAppConfig, kbToolCount func() int, maxTools int, now func() time.Time) AppService {
	return &AppServiceImpl{
		apps: apps, tools: tools, sources: sources, calls: calls, agents: agents, tx: tx, audit: audit, now: now,
		kbToolCount: kbToolCount, maxTools: maxTools,
		limits: manifest.Limits{MaxBytes: cfg.ManifestMaxBytes, MaxTimeout: cfg.MaxTimeout, RequireService: true, PrivateAllowlist: cfg.PrivateAllowlist},
	}
}

func (s *AppServiceImpl) List(ctx context.Context, params pagination.Params) (pagination.Page[appmodel.AppSummary], error) {
	var after *pagination.Position
	if params.Cursor != "" {
		pos, err := pagination.Decode(params.Cursor)
		if err != nil {
			return pagination.Page[appmodel.AppSummary]{}, err
		}
		if _, err := uuid.Parse(pos.ID); err != nil {
			return pagination.Page[appmodel.AppSummary]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
		after = &pos
	}
	var list []appmodel.AppSummary
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		list, err = s.apps.List(ctx, tx, after, params.Fetch())
		return err
	})
	return pagination.Trim(list, params, func(a appmodel.AppSummary) string { return pagination.Encode(a.Slug, a.ID.String()) }), err
}

func (s *AppServiceImpl) Get(ctx context.Context, appID uuid.UUID) (appmodel.AppDetail, error) {
	var detail appmodel.AppDetail
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		app, err := s.apps.Get(ctx, tx, appID)
		if err != nil {
			return err
		}
		detail, err = s.detail(ctx, tx, app)
		return err
	})
	return detail, err
}

// Upload stores a manifest as a new immutable version of the app its id names, creating the app on first use. The
// same version with the same content is a no-op that answers Created=false (R15).
func (s *AppServiceImpl) Upload(ctx context.Context, in appmodel.UploadInput) (appmodel.UploadResult, error) {
	parsed, sum, err := manifest.Parse(in.Manifest, s.limits)
	if err != nil {
		return appmodel.UploadResult{}, err
	}
	var result appmodel.UploadResult
	err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		result, err = s.upload(ctx, tx, parsed, sum, in.Activate)
		return err
	})
	if err != nil {
		return appmodel.UploadResult{}, err
	}
	return result, nil
}

func (s *AppServiceImpl) upload(ctx context.Context, tx pgx.Tx, parsed appmodel.Manifest, sum string, activate bool) (appmodel.UploadResult, error) {
	app, err := s.liveAppFor(ctx, tx, parsed)
	if err != nil {
		return appmodel.UploadResult{}, err
	}
	version, created, err := s.storeVersion(ctx, tx, app, parsed, sum)
	if err != nil {
		return appmodel.UploadResult{}, err
	}
	// The first version always runs; later ones only when asked, and asking for the active one changes nothing.
	if app.ActiveVersionID == nil || (activate && *app.ActiveVersionID != version.ID) {
		if err := s.activate(ctx, tx, app, version.ID); err != nil {
			return appmodel.UploadResult{}, err
		}
	}
	fresh, err := s.apps.Get(ctx, tx, app.ID)
	if err != nil {
		return appmodel.UploadResult{}, err
	}
	detail, err := s.detail(ctx, tx, fresh)
	if err != nil {
		return appmodel.UploadResult{}, err
	}
	return appmodel.UploadResult{App: detail, Version: version, Created: created}, nil
}

func (s *AppServiceImpl) Activate(ctx context.Context, appID, versionID uuid.UUID) (appmodel.AppDetail, error) {
	var detail appmodel.AppDetail
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		app, err := s.apps.GetForUpdate(ctx, tx, appID)
		if err != nil {
			return err
		}
		if err := s.activate(ctx, tx, app, versionID); err != nil {
			return err
		}
		fresh, err := s.apps.Get(ctx, tx, appID)
		if err != nil {
			return err
		}
		detail, err = s.detail(ctx, tx, fresh)
		return err
	})
	return detail, err
}

func (s *AppServiceImpl) Delete(ctx context.Context, appID uuid.UUID) error {
	return s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		app, err := s.apps.GetForUpdate(ctx, tx, appID)
		if err != nil {
			return err
		}
		if err := s.apps.SoftDelete(ctx, tx, appID); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionAppDeleted, auditTargetApp, appID.String(), map[string]any{metaAppID: appID.String(), metaSlug: app.Slug})
	})
}

// liveAppFor finds the org's live app for the manifest's slug and locks it, or creates it with its tool source. A
// deleted app's slug starts a new app (Review Focus 4).
func (s *AppServiceImpl) liveAppFor(ctx context.Context, tx pgx.Tx, parsed appmodel.Manifest) (appmodel.App, error) {
	found, err := s.apps.FindLiveBySlug(ctx, tx, parsed.ID)
	switch {
	case err == nil:
		return s.apps.GetForUpdate(ctx, tx, found.ID)
	case !stderrors.Is(err, errors.ErrAppNotFound):
		return appmodel.App{}, err
	}
	now := s.now()
	app, err := s.apps.Insert(ctx, tx, appmodel.App{ID: uuid.New(), Slug: parsed.ID, Name: parsed.Name, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		return appmodel.App{}, err
	}
	app.SourceID, err = s.apps.InsertSource(ctx, tx, app.ID)
	return app, err
}

// storeVersion inserts the version, or returns the stored one when the same content was uploaded before.
func (s *AppServiceImpl) storeVersion(ctx context.Context, tx pgx.Tx, app appmodel.App, parsed appmodel.Manifest, sum string) (appmodel.AppVersion, bool, error) {
	existing, err := s.apps.FindVersion(ctx, tx, app.ID, parsed.Version)
	switch {
	case err == nil && existing.SHA256 == sum:
		return existing, false, nil
	case err == nil:
		return appmodel.AppVersion{}, false, errors.ErrAppVersionExists
	case !stderrors.Is(err, errors.ErrAppVersionNotFound):
		return appmodel.AppVersion{}, false, err
	}
	version, err := s.apps.InsertVersion(ctx, tx, appmodel.AppVersion{
		ID: uuid.New(), AppID: app.ID, Version: parsed.Version, SHA256: sum, BaseURL: parsed.BaseURL, Manifest: parsed, CreatedAt: s.now(),
	})
	if err != nil {
		return appmodel.AppVersion{}, false, err
	}
	meta := map[string]any{metaAppID: app.ID.String(), metaVersion: version.Version, metaSHA256: version.SHA256}
	return version, true, s.record(ctx, tx, auditActionVersionUploaded, auditTargetApp, app.ID.String(), meta)
}

// activate is the one activation path (upload with activation, and rollback). It reads the version back from the
// database so a fingerprint is always compared as stored against as stored, then applies R16 to every tool.
func (s *AppServiceImpl) activate(ctx context.Context, tx pgx.Tx, app appmodel.App, versionID uuid.UUID) error {
	version, err := s.apps.GetVersion(ctx, tx, app.ID, versionID)
	if err != nil {
		return err
	}
	if err := s.apps.SetActive(ctx, tx, app.ID, version.ID); err != nil {
		return err
	}
	rows, err := s.tools.ListBySource(ctx, tx, app.SourceID)
	if err != nil {
		return err
	}
	byName := make(map[string]appmodel.Tool, len(rows))
	for _, row := range rows {
		byName[row.Name] = row
	}
	for _, def := range version.Manifest.Tools {
		if err := s.syncTool(ctx, tx, app, def, byName[def.Name]); err != nil {
			return err
		}
	}
	meta := map[string]any{metaAppID: app.ID.String(), metaVersion: version.Version, metaSHA256: version.SHA256}
	return s.record(ctx, tx, auditActionVersionActivated, auditTargetApp, app.ID.String(), meta)
}

// syncTool creates the row of a new tool with its default policy, and for a known tool only ever narrows what it
// may do (see narrowTool). It never makes a policy more permissive.
func (s *AppServiceImpl) syncTool(ctx context.Context, tx pgx.Tx, app appmodel.App, def appmodel.ToolDef, row appmodel.Tool) error {
	fingerprint, err := appmodel.Fingerprint(def)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	if row.ID == uuid.Nil {
		_, err := s.tools.Upsert(ctx, tx, appmodel.Tool{
			ID: uuid.New(), SourceID: app.SourceID, Name: def.Name, Policy: appmodel.DefaultPolicy(def), Fingerprint: fingerprint,
		})
		return err
	}
	next, err := s.narrowTool(ctx, tx, def, row, fingerprint)
	if err != nil || next == row {
		return err
	}
	_, err = s.tools.Upsert(ctx, tx, next)
	return err
}

// narrowTool applies R16 to a known tool: a changed definition that is no longer readOnly cannot stay auto, and a
// manifest that stops being public switches the operator's public flag off. Each change is audited.
func (s *AppServiceImpl) narrowTool(ctx context.Context, tx pgx.Tx, def appmodel.ToolDef, row appmodel.Tool, fingerprint string) (appmodel.Tool, error) {
	next := row
	next.Fingerprint = fingerprint
	if row.Fingerprint != fingerprint && !def.ReadOnly && row.Policy == appmodel.PolicyAuto {
		next.Policy = appmodel.PolicyAsk
		meta := map[string]any{metaToolID: row.ID.String(), metaFrom: string(row.Policy), metaTo: string(next.Policy), metaReason: reasonFingerprintChanged}
		if err := s.record(ctx, tx, auditActionPolicyChanged, auditTargetTool, row.ID.String(), meta); err != nil {
			return row, err
		}
	}
	if !def.Public && row.Public {
		next.Public = false
		meta := map[string]any{metaToolID: row.ID.String(), metaReason: reasonManifest}
		if err := s.record(ctx, tx, auditActionPublicChanged, auditTargetTool, row.ID.String(), meta); err != nil {
			return row, err
		}
	}
	return next, nil
}

// detail joins the tool rows with their definitions in the active version: manifest order first, then the rows the
// active version no longer has (kept, never offered).
func (s *AppServiceImpl) detail(ctx context.Context, db postgres.DBTX, app appmodel.App) (appmodel.AppDetail, error) {
	versions, err := s.apps.ListVersions(ctx, db, app.ID)
	if err != nil {
		return appmodel.AppDetail{}, err
	}
	rows, err := s.tools.ListBySource(ctx, db, app.SourceID)
	if err != nil {
		return appmodel.AppDetail{}, err
	}
	byName := make(map[string]appmodel.Tool, len(rows))
	for _, row := range rows {
		byName[row.Name] = row
	}
	detail := appmodel.AppDetail{App: app, Versions: versions, Tools: make([]appmodel.ToolView, 0, len(rows))}
	if app.ActiveVersionID != nil {
		active, err := s.apps.GetVersion(ctx, db, app.ID, *app.ActiveVersionID)
		if err != nil {
			return appmodel.AppDetail{}, err
		}
		for _, def := range active.Manifest.Tools {
			row, ok := byName[def.Name]
			if !ok {
				continue
			}
			delete(byName, def.Name)
			detail.Tools = append(detail.Tools, appmodel.ToolView{
				Tool: row, Def: &def, ModelName: appmodel.ModelToolName(app.Slug, def.Name), ManifestPublic: def.Public,
			})
		}
	}
	for _, row := range rows { // by name, as the repository lists them
		if _, left := byName[row.Name]; left {
			detail.Tools = append(detail.Tools, appmodel.ToolView{Tool: row, ModelName: appmodel.ModelToolName(app.Slug, row.Name)})
		}
	}
	return detail, nil
}

// record writes one audit row in the step's transaction; a failed write fails the step.
func (s *AppServiceImpl) record(ctx context.Context, tx pgx.Tx, action, targetType, targetID string, metadata map[string]any) error {
	return s.audit.Record(ctx, tx, audit.Event{Actor: actorOf(ctx), Action: action, TargetType: targetType, TargetID: targetID, Metadata: metadata})
}

// actorOf names the signed-in user (RequireSession puts it in ctx); work without one is the system's.
func actorOf(ctx context.Context) string {
	if user, ok := authmiddleware.UserFromContext(ctx); ok {
		return auditActorUserPrefix + user.ID.String()
	}
	return auditActorSystem
}
