package service

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const (
	fieldBody        = "body"
	fieldResetFields = "fields"
)

// LLMModelService manages models the owner adds by hand; catalog sync lives in ModelSyncService.
type LLMModelService interface {
	CreateModel(ctx context.Context, input model.LLMModelInput) (model.LLMModel, error)
	DeleteModel(ctx context.Context, id uuid.UUID) error
	UpdateCapabilities(ctx context.Context, id uuid.UUID, capabilities []model.Capability) (model.LLMModel, error)
	UpdateModel(ctx context.Context, id uuid.UUID, edit model.LLMModelEdit) (model.LLMModel, error)
	// ResetModelFields restores edited fields of a synced model to the provider's last published value.
	ResetModelFields(ctx context.Context, id uuid.UUID, fields []string) (model.LLMModel, error)
	ListModels(ctx context.Context, providerID *uuid.UUID, capability *model.Capability, q string, params pagination.Params) (pagination.Page[model.LLMModel], error)
}

type LLMModelServiceImpl struct {
	pool   *pgxpool.Pool
	models repository.LLMModelRepo
	roles  repository.RoleRepo
	cache  ModelCacheService
}

func NewLLMModelService(pool *pgxpool.Pool, models repository.LLMModelRepo, roles repository.RoleRepo, cache ...ModelCacheService) LLMModelService {
	return &LLMModelServiceImpl{pool: pool, models: models, roles: roles, cache: optionalModelCache(cache)}
}

func (s *LLMModelServiceImpl) CreateModel(ctx context.Context, input model.LLMModelInput) (model.LLMModel, error) {
	if err := validateLLMModel(&input); err != nil {
		return model.LLMModel{}, err
	}
	var created model.LLMModel
	err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		llmModel, _, err := s.models.UpsertModel(ctx, tx, input, model.ModelSourceManual)
		if err != nil {
			return err
		}
		created = llmModel
		return audit.Record(ctx, tx, audit.Event{Actor: audit.ActorOwner, Action: auditActionModelCreate, TargetType: auditTargetModel, TargetID: llmModel.ID.String()})
	})
	invalidateModelCache(ctx, s.cache, created.ProviderID, err)
	return created, err
}

// DeleteModel locks the row first so an Agent override or role assignment that validates the model (FOR SHARE) either
// committed before this check or waits and then finds the model gone.
func (s *LLMModelServiceImpl) DeleteModel(ctx context.Context, id uuid.UUID) error {
	var providerID uuid.UUID
	err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := s.models.GetModelForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		providerID = current.ProviderID
		pinned, err := s.models.PinnedByAgent(ctx, tx, id)
		if err != nil {
			return err
		}
		if pinned {
			return errors.ErrLLMModelInUse
		}
		if err := s.models.DeleteModel(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Actor: audit.ActorOwner, Action: auditActionModelDelete, TargetType: auditTargetModel, TargetID: id.String()})
	})
	invalidateModelCache(ctx, s.cache, providerID, err)
	return err
}

func (s *LLMModelServiceImpl) UpdateCapabilities(ctx context.Context, id uuid.UUID, capabilities []model.Capability) (model.LLMModel, error) {
	return s.UpdateModel(ctx, id, model.LLMModelEdit{Capabilities: capabilities})
}

func (s *LLMModelServiceImpl) UpdateModel(ctx context.Context, id uuid.UUID, edit model.LLMModelEdit) (model.LLMModel, error) {
	if edit.IsEmpty() {
		return model.LLMModel{}, errors.FieldError(fieldBody, errors.FieldCodeRequired)
	}
	if err := validateLLMModelEdit(&edit); err != nil {
		return model.LLMModel{}, err
	}
	var updated model.LLMModel
	err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := s.checkModelEdit(ctx, tx, id, edit.Capabilities)
		if err != nil {
			return err
		}
		edit.MarkEdited = changedFields(current, edit)
		updated, err = s.models.UpdateModel(ctx, tx, id, edit)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Actor: audit.ActorOwner, Action: auditActionModelUpdate, TargetType: auditTargetModel,
			TargetID: id.String(), Metadata: editMetadata(edit)})
	})
	invalidateModelCache(ctx, s.cache, updated.ProviderID, err)
	return updated, err
}

// ResetModelFields copies the provider's last published values over the named fields. Only a synced model has them.
func (s *LLMModelServiceImpl) ResetModelFields(ctx context.Context, id uuid.UUID, fields []string) (model.LLMModel, error) {
	fields = slices.Compact(slices.Sorted(slices.Values(fields)))
	if len(fields) == 0 || slices.ContainsFunc(fields, func(field string) bool { return !model.IsEditableField(field) }) {
		return model.LLMModel{}, errors.FieldError(fieldResetFields, errors.FieldCodeInvalid)
	}
	var reset model.LLMModel
	err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := s.models.GetModelForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if !canReset(current, fields) {
			return errors.FieldError(fieldResetFields, errors.FieldCodeInvalid)
		}
		if slices.Contains(fields, model.FieldCapabilities) {
			if _, err := s.checkModelEdit(ctx, tx, id, current.ProviderValues.Capabilities); err != nil {
				return err
			}
		}
		reset, err = s.models.ResetModelFields(ctx, tx, id, fields)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Actor: audit.ActorOwner, Action: auditActionModelReset, TargetType: auditTargetModel,
			TargetID: id.String(), Metadata: map[string]any{fieldResetFields: fields}})
	})
	invalidateModelCache(ctx, s.cache, reset.ProviderID, err)
	return reset, err
}

func editMetadata(edit model.LLMModelEdit) map[string]any {
	metadata := map[string]any{}
	if edit.Capabilities != nil {
		metadata[model.FieldCapabilities] = edit.Capabilities
	}
	if edit.DisplayName != nil {
		metadata[model.FieldDisplayName] = *edit.DisplayName
	}
	if edit.ContextWindow.Set {
		metadata[model.FieldContextWindow] = edit.ContextWindow.Value
	}
	if edit.InputPricePerMTok.Set {
		metadata[model.FieldInputPricePerMTok] = edit.InputPricePerMTok.Value
	}
	if edit.OutputPricePerMTok.Set {
		metadata[model.FieldOutputPricePerMTok] = edit.OutputPricePerMTok.Value
	}
	return metadata
}

// validateLLMModelEdit normalizes the parts an edit names, with the same rules as creating a model.
func validateLLMModelEdit(edit *model.LLMModelEdit) error {
	if edit.Capabilities != nil {
		capabilities, err := normalizeCapabilities(edit.Capabilities)
		if err != nil {
			return err
		}
		edit.Capabilities = capabilities
	}
	if edit.DisplayName != nil {
		name := strings.TrimSpace(*edit.DisplayName)
		if name == "" {
			return errors.FieldError(model.FieldDisplayName, errors.FieldCodeRequired)
		}
		edit.DisplayName = &name
	}
	numbers := model.LLMModelInput{ContextWindow: edit.ContextWindow.Value, InputPricePerMTok: edit.InputPricePerMTok.Value, OutputPricePerMTok: edit.OutputPricePerMTok.Value}
	return validateLLMModelNumbers(&numbers)
}

// checkModelEdit locks the model row FOR UPDATE before it reads the roles. Role assignment only takes FOR SHARE, which
// conflicts with FOR UPDATE, so an assignment either committed before this read (the edit sees its role) or waits for
// this transaction and then sees the new capabilities. A share lock here would not conflict with the assignment's.
func (s *LLMModelServiceImpl) checkModelEdit(ctx context.Context, tx pgx.Tx, id uuid.UUID, capabilities []model.Capability) (model.LLMModel, error) {
	current, err := s.models.GetModelForUpdate(ctx, tx, id)
	if err != nil || capabilities == nil {
		return current, err
	}
	if slices.Contains(capabilities, model.CapabilityEmbedding) && (current.EmbeddingDims == nil || *current.EmbeddingDims <= 0) {
		return current, errors.FieldError(model.FieldEmbeddingDims, errors.FieldCodeRequired)
	}
	roles, err := s.roles.RolesUsingModel(ctx, tx, id)
	if err != nil {
		return current, err
	}
	next := model.LLMModel{Capabilities: capabilities}
	for _, role := range roles {
		if !next.FitsRole(role) {
			return current, capabilityMismatch(role)
		}
	}
	return current, nil
}

// normalizeCapabilities sorts, deduplicates and validates an operator's capability list.
func normalizeCapabilities(capabilities []model.Capability) ([]model.Capability, error) {
	capabilities = slices.Compact(slices.Sorted(slices.Values(capabilities)))
	if len(capabilities) == 0 {
		return nil, errors.FieldError(model.FieldCapabilities, errors.FieldCodeRequired)
	}
	for _, capability := range capabilities {
		if !model.IsValidCapability(capability) {
			return nil, errors.FieldError(model.FieldCapabilities, errors.FieldCodeInvalid)
		}
	}
	return capabilities, nil
}

func (s *LLMModelServiceImpl) ListModels(ctx context.Context, providerID *uuid.UUID, capability *model.Capability, q string, params pagination.Params) (pagination.Page[model.LLMModel], error) {
	after, err := params.After()
	if err != nil {
		return pagination.Page[model.LLMModel]{}, err
	}
	if after != nil {
		cursorID, err := uuid.Parse(after.ID)
		if err != nil {
			return pagination.Page[model.LLMModel]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
		after.ID = cursorID.String()
	}
	if providerID != nil && s.cache != nil {
		models, ok, err := s.cache.List(ctx, *providerID)
		if err != nil {
			return pagination.Page[model.LLMModel]{}, err
		}
		if ok {
			return cachedModelsPage(models, capability, q, after, params), nil
		}
	}
	filter := repository.ModelFilter{ProviderID: providerID, Capability: capability, Pattern: pagination.SearchPattern(q)}
	llmModels, err := s.models.ListModels(ctx, s.pool, filter, after, params.Fetch())
	if err != nil {
		return pagination.Page[model.LLMModel]{}, errors.Normalize(err)
	}
	return pagination.Trim(llmModels, params, func(m model.LLMModel) string { return pagination.Encode(m.DisplayName, m.ID.String()) }), nil
}

// validateLLMModel trims and checks a model before it is stored, by hand or by sync.
func validateLLMModel(input *model.LLMModelInput) error {
	if err := validateLLMModelNumbers(input); err != nil {
		return err
	}
	input.ModelRef = strings.TrimSpace(input.ModelRef)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if input.ModelRef == "" {
		return errors.FieldError(model.FieldModelRef, errors.FieldCodeRequired)
	}
	if input.DisplayName == "" {
		input.DisplayName = input.ModelRef
	}
	for _, capability := range input.Capabilities {
		if !model.IsValidCapability(capability) {
			return errors.FieldError(model.FieldCapabilities, errors.FieldCodeInvalid)
		}
		if capability == model.CapabilityEmbedding && (input.EmbeddingDims == nil || *input.EmbeddingDims <= 0) {
			return errors.FieldError(model.FieldEmbeddingDims, errors.FieldCodeRequired)
		}
	}
	return nil
}

func validateLLMModelNumbers(input *model.LLMModelInput) error {
	for field, value := range map[string]*int{model.FieldContextWindow: input.ContextWindow, model.FieldEmbeddingDims: input.EmbeddingDims} {
		if value != nil && *value <= 0 {
			return errors.FieldError(field, errors.FieldCodeInvalid)
		}
	}
	for field, value := range map[string]*float64{model.FieldInputPricePerMTok: input.InputPricePerMTok, model.FieldOutputPricePerMTok: input.OutputPricePerMTok} {
		if value != nil && (*value < 0 || math.IsNaN(*value) || math.IsInf(*value, 0)) {
			return errors.FieldError(field, errors.FieldCodeInvalid)
		}
	}
	return nil
}

// canReset: only a synced model with a stored provider value for every requested field can be reset.
func canReset(current model.LLMModel, fields []string) bool {
	if current.Source != model.ModelSourceSync || current.ProviderValues == nil {
		return false
	}
	return !slices.Contains(fields, model.FieldCapabilities) || len(current.ProviderValues.Capabilities) > 0
}
