package repository

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const llmModelColumns = `id, provider_id, model_ref, display_name, capabilities, context_window, embedding_dims,
	input_price_per_mtok::float8, output_price_per_mtok::float8, source, capabilities_edited`

// LLMModelRepo stores the models of each provider, scoped by the tenant in ctx.
type LLMModelRepo interface {
	UpsertModel(ctx context.Context, db postgres.DBTX, input model.LLMModelInput, source string) (model.LLMModel, bool, error)
	DeleteStaleSyncModels(ctx context.Context, db postgres.DBTX, providerID uuid.UUID, keep []uuid.UUID) error
	GetModel(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.LLMModel, error)
	GetModelForShare(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.LLMModel, error)
	GetModelForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.LLMModel, error)
	// ListModels reads up to limit models by (display_name, id) strictly after the position; pattern is an ILIKE pattern on the name or model ref.
	ListModels(ctx context.Context, db postgres.DBTX, filter ModelFilter, after *pagination.Position, limit int) ([]model.LLMModel, error)
	DeleteModel(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
	UpdateCapabilities(ctx context.Context, db postgres.DBTX, id uuid.UUID, capabilities []model.Capability) (model.LLMModel, error)
	// UpdateModel applies an operator's edit; only capabilities mark capabilities_edited.
	UpdateModel(ctx context.Context, db postgres.DBTX, id uuid.UUID, edit model.LLMModelEdit) (model.LLMModel, error)
	// PinnedByAgent reports whether any Agent (of any tenant) names the model in model_overrides, which has no foreign key.
	PinnedByAgent(ctx context.Context, db postgres.DBTX, id uuid.UUID) (bool, error)
	// PriceFor reads USD per million input/output tokens of one model of the given tenant (the cost ledger passes
	// tenant.PlatformID); ok=false when the model is missing or either price is NULL.
	PriceFor(ctx context.Context, db postgres.DBTX, tenantID string, providerID uuid.UUID, modelRef string) (inPerMTok, outPerMTok float64, ok bool, err error)
}

// rowLock is a SQL row-locking clause; only the two constants below are ever interpolated.
type rowLock string

const (
	lockShare  rowLock = "FOR SHARE"
	lockUpdate rowLock = "FOR UPDATE"
)

type llmModelRepo struct {
	providers ProviderRepo
}

func NewLLMModelRepo(providers ProviderRepo) LLMModelRepo {
	return llmModelRepo{providers: providers}
}

func scanLLMModel(row pgx.Row) (model.LLMModel, error) {
	var llmModel model.LLMModel
	var capabilities []string
	err := row.Scan(&llmModel.ID, &llmModel.ProviderID, &llmModel.ModelRef, &llmModel.DisplayName, &capabilities, &llmModel.ContextWindow, &llmModel.EmbeddingDims,
		&llmModel.InputPricePerMTok, &llmModel.OutputPricePerMTok, &llmModel.Source, &llmModel.CapabilitiesEdited)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.LLMModel{}, errors.ErrLLMModelNotFound
	}
	if err != nil {
		return model.LLMModel{}, fmt.Errorf("scan model: %w", err)
	}
	llmModel.Capabilities = toCapabilities(capabilities)
	return llmModel, nil
}

func toCapabilities(values []string) []model.Capability {
	capabilities := make([]model.Capability, len(values))
	for index, value := range values {
		capabilities[index] = model.Capability(value)
	}
	return capabilities
}

func capabilityStrings(capabilities []model.Capability) []string {
	values := make([]string, len(capabilities))
	for index, capability := range capabilities {
		values[index] = string(capability)
	}
	return values
}

// UpsertModel reports whether the row was inserted (true) or updated (false); xmax = 0 marks a fresh insert.
// Only a synced row is overwritten by a sync; a manual row with the same ref is reported as ErrLLMNameTaken.
func (repo llmModelRepo) UpsertModel(ctx context.Context, db postgres.DBTX, input model.LLMModelInput, source string) (model.LLMModel, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.LLMModel{}, false, err
	}
	if _, err := repo.providers.GetProvider(ctx, db, input.ProviderID); err != nil {
		return model.LLMModel{}, false, err
	}
	var inserted bool
	row := db.QueryRow(ctx, `INSERT INTO models (tenant_id, provider_id, model_ref, display_name, capabilities, context_window,
		embedding_dims, input_price_per_mtok, output_price_per_mtok, source)
		VALUES ($10,$1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (provider_id, model_ref) DO UPDATE SET display_name = EXCLUDED.display_name,
			capabilities = CASE WHEN models.capabilities_edited THEN models.capabilities ELSE EXCLUDED.capabilities END, context_window = EXCLUDED.context_window,
			embedding_dims = EXCLUDED.embedding_dims, input_price_per_mtok = EXCLUDED.input_price_per_mtok,
			output_price_per_mtok = EXCLUDED.output_price_per_mtok, updated_at = now()
		WHERE models.source = 'sync' AND EXCLUDED.source = 'sync' AND models.tenant_id = EXCLUDED.tenant_id
		RETURNING `+llmModelColumns+`, (xmax = 0)`,
		input.ProviderID, input.ModelRef, input.DisplayName, capabilityStrings(input.Capabilities), input.ContextWindow, input.EmbeddingDims,
		input.InputPricePerMTok, input.OutputPricePerMTok, source, tenantID)
	var llmModel model.LLMModel
	var capabilities []string
	err = row.Scan(&llmModel.ID, &llmModel.ProviderID, &llmModel.ModelRef, &llmModel.DisplayName, &capabilities, &llmModel.ContextWindow, &llmModel.EmbeddingDims,
		&llmModel.InputPricePerMTok, &llmModel.OutputPricePerMTok, &llmModel.Source, &llmModel.CapabilitiesEdited, &inserted)
	if postgres.IsForeignKeyViolation(err) {
		return model.LLMModel{}, false, errors.ErrLLMProviderNotFound
	}
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.LLMModel{}, false, errors.ErrLLMNameTaken
	}
	if err != nil {
		return model.LLMModel{}, false, fmt.Errorf("upsert model: %w", err)
	}
	llmModel.Capabilities = toCapabilities(capabilities)
	return llmModel, inserted, nil
}

// DeleteStaleSyncModels removes synced models missing from the latest catalog, except those a role still uses.
func (llmModelRepo) DeleteStaleSyncModels(ctx context.Context, db postgres.DBTX, providerID uuid.UUID, keep []uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `DELETE FROM models m WHERE m.tenant_id = $1 AND m.provider_id = $2 AND m.source = 'sync'
		AND NOT (m.id = ANY($3::uuid[])) AND NOT EXISTS (
			SELECT 1 FROM model_roles mr WHERE mr.model_id = m.id
		)`, tenantID, providerID, keep)
	if err != nil {
		return fmt.Errorf("delete stale synced models: %w", err)
	}
	return nil
}

func (llmModelRepo) GetModel(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.LLMModel, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.LLMModel{}, err
	}
	return scanLLMModel(db.QueryRow(ctx, `SELECT `+llmModelColumns+` FROM models WHERE id = $1 AND tenant_id = $2`, id, tenantID))
}

// GetModelForShare locks the row against deletion while a role is assigned to it.
func (repo llmModelRepo) GetModelForShare(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.LLMModel, error) {
	return repo.getModelLocked(ctx, db, id, lockShare)
}

// GetModelForUpdate takes the lock that conflicts with GetModelForShare, so a capability edit and a role assignment of the
// same model serialize; share locks alone are compatible with each other and would let both commit.
func (repo llmModelRepo) GetModelForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (model.LLMModel, error) {
	return repo.getModelLocked(ctx, db, id, lockUpdate)
}

func (repo llmModelRepo) getModelLocked(ctx context.Context, db postgres.DBTX, id uuid.UUID, lock rowLock) (model.LLMModel, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.LLMModel{}, err
	}
	if _, err = db.Exec(ctx, `SELECT id FROM models WHERE id=$1 AND tenant_id=$2 `+string(lock), id, tenantID); err != nil {
		return model.LLMModel{}, fmt.Errorf("lock model: %w", err)
	}
	return repo.GetModel(ctx, db, id)
}

// ModelFilter narrows a model list; a nil field does not filter.
type ModelFilter struct {
	ProviderID *uuid.UUID
	Capability *model.Capability
	Pattern    *string
}

func (llmModelRepo) ListModels(ctx context.Context, db postgres.DBTX, filter ModelFilter, after *pagination.Position, limit int) ([]model.LLMModel, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var capabilityFilter *string
	if filter.Capability != nil {
		value := string(*filter.Capability)
		capabilityFilter = &value
	}
	var afterKey, afterID *string
	if after != nil {
		afterKey, afterID = &after.Key, &after.ID
	}
	rows, err := db.Query(ctx, `SELECT `+llmModelColumns+` FROM models
		WHERE tenant_id = $3 AND ($1::uuid IS NULL OR provider_id = $1) AND ($2::text IS NULL OR $2 = ANY(capabilities))
		AND ($4::text IS NULL OR (display_name COLLATE "C", id) > ($4 COLLATE "C", $5::uuid))
		AND ($6::text IS NULL OR display_name ILIKE $6 OR model_ref ILIKE $6)
		ORDER BY display_name COLLATE "C", id LIMIT $7`, filter.ProviderID, capabilityFilter, tenantID, afterKey, afterID, filter.Pattern, limit)
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	defer rows.Close()
	llmModels := []model.LLMModel{}
	for rows.Next() {
		llmModel, err := scanLLMModel(rows)
		if err != nil {
			return nil, err
		}
		llmModels = append(llmModels, llmModel)
	}
	return llmModels, rows.Err()
}

func (llmModelRepo) DeleteModel(ctx context.Context, db postgres.DBTX, id uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `DELETE FROM models WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	if postgres.IsForeignKeyViolation(err) {
		return errors.ErrLLMModelInUse
	}
	if err != nil {
		return fmt.Errorf("delete model: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrLLMModelNotFound
	}
	return nil
}

// UpdateCapabilities is the operator's edit; capabilities_edited makes every later sync keep it (O8).
func (llmModelRepo) UpdateCapabilities(ctx context.Context, db postgres.DBTX, id uuid.UUID, capabilities []model.Capability) (model.LLMModel, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.LLMModel{}, err
	}
	return scanLLMModel(db.QueryRow(ctx, `UPDATE models SET capabilities = $3, capabilities_edited = true, updated_at = now()
		WHERE id = $1 AND tenant_id = $2 RETURNING `+llmModelColumns, id, tenantID, capabilityStrings(capabilities)))
}

func (llmModelRepo) UpdateModel(ctx context.Context, db postgres.DBTX, id uuid.UUID, edit model.LLMModelEdit) (model.LLMModel, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.LLMModel{}, err
	}
	var capabilities []string
	if edit.Capabilities != nil {
		capabilities = capabilityStrings(edit.Capabilities)
	}
	return scanLLMModel(db.QueryRow(ctx, `UPDATE models SET display_name = COALESCE($3, display_name),
		capabilities = COALESCE($4::text[], capabilities), capabilities_edited = capabilities_edited OR $4::text[] IS NOT NULL,
		context_window = CASE WHEN $5::bool THEN $6::int ELSE context_window END,
		input_price_per_mtok = CASE WHEN $7::bool THEN $8::numeric ELSE input_price_per_mtok END,
		output_price_per_mtok = CASE WHEN $9::bool THEN $10::numeric ELSE output_price_per_mtok END, updated_at = now()
		WHERE id = $1 AND tenant_id = $2 RETURNING `+llmModelColumns, id, tenantID, edit.DisplayName, capabilities,
		edit.ContextWindow.Set, edit.ContextWindow.Value, edit.InputPricePerMTok.Set, edit.InputPricePerMTok.Value,
		edit.OutputPricePerMTok.Set, edit.OutputPricePerMTok.Value))
}

func (llmModelRepo) PinnedByAgent(ctx context.Context, db postgres.DBTX, id uuid.UUID) (bool, error) {
	var pinned bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agents a, jsonb_each_text(a.model_overrides) o WHERE o.value = $1)`, id.String()).Scan(&pinned)
	if err != nil {
		return false, fmt.Errorf("check agent model overrides: %w", err)
	}
	return pinned, nil
}

func (llmModelRepo) PriceFor(ctx context.Context, db postgres.DBTX, tenantID string, providerID uuid.UUID, modelRef string) (float64, float64, bool, error) {
	var inPrice, outPrice *float64
	err := db.QueryRow(ctx, `SELECT input_price_per_mtok::float8, output_price_per_mtok::float8 FROM models
		WHERE provider_id = $1 AND model_ref = $2 AND tenant_id = $3`, providerID, modelRef, tenantID).Scan(&inPrice, &outPrice)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, fmt.Errorf("read model price: %w", err)
	}
	if inPrice == nil || outPrice == nil {
		return 0, 0, false, nil
	}
	return *inPrice, *outPrice, true, nil
}
