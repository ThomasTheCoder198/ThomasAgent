package service

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	modelCacheLogMessage     = "model cache"
	modelCacheResultField    = "result"
	modelCacheOperationField = "operation"
)

// ModelCache stores selectable snapshots; a version fences writes against concurrent invalidation.
type ModelCache interface {
	Load(context.Context, uuid.UUID) ([]model.LLMModel, string, error)
	Replace(context.Context, uuid.UUID, string, []model.LLMModel, time.Duration) error
	Invalidate(context.Context, uuid.UUID, time.Duration) (string, error)
}

type ModelListReader interface {
	ListModels(context.Context, postgres.DBTX, repository.ModelFilter, *pagination.Position, int) ([]model.LLMModel, error)
}

type ModelCacheRecorder interface {
	ObserveModelCache(string, string, time.Duration)
}

type ModelCacheService interface {
	List(context.Context, uuid.UUID) ([]model.LLMModel, bool, error)
	Refresh(context.Context, uuid.UUID)
	Invalidate(context.Context, uuid.UUID)
}

type ModelCacheServiceImpl struct {
	pool      *pgxpool.Pool
	models    ModelListReader
	cache     ModelCache
	ttl       time.Duration
	batchSize int
	log       *slog.Logger
	recorder  ModelCacheRecorder
}

func NewModelCacheService(pool *pgxpool.Pool, models ModelListReader, cache ModelCache, ttl time.Duration, batchSize int, log *slog.Logger, recorder ModelCacheRecorder) ModelCacheService {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &ModelCacheServiceImpl{pool: pool, models: models, cache: cache, ttl: ttl, batchSize: batchSize, log: log, recorder: recorder}
}

// List declines cache use outside the platform tenant, retaining repository tenancy checks.
func (s *ModelCacheServiceImpl) List(ctx context.Context, id uuid.UUID) ([]model.LLMModel, bool, error) {
	if !platformModels(ctx) {
		return nil, false, nil
	}
	start := time.Now()
	models, version, err := s.cache.Load(ctx, id)
	if err != nil {
		s.observe(ctx, metrics.ModelCacheRead, metrics.ModelCacheError, start)
		return nil, false, nil
	}
	if models != nil {
		s.observe(ctx, metrics.ModelCacheRead, metrics.ModelCacheHit, start)
		return models, true, nil
	}
	models, err = s.loadModels(ctx, id)
	if err != nil {
		s.observe(ctx, metrics.ModelCacheRead, metrics.ModelCacheMiss, start)
		return nil, false, errors.Normalize(err)
	}
	if err := s.cache.Replace(ctx, id, version, models, s.ttl); err != nil {
		s.observe(ctx, metrics.ModelCacheRead, metrics.ModelCacheError, start)
		return nil, false, nil
	}
	s.observe(ctx, metrics.ModelCacheRead, metrics.ModelCacheMiss, start)
	return models, true, nil
}

func (s *ModelCacheServiceImpl) loadModels(ctx context.Context, id uuid.UUID) ([]model.LLMModel, error) {
	if s.batchSize <= 0 {
		return nil, errors.ErrInternalError
	}
	models := []model.LLMModel{}
	var after *pagination.Position
	for {
		page, err := s.models.ListModels(ctx, s.pool, repository.ModelFilter{ProviderID: &id}, after, s.batchSize)
		if err != nil {
			return nil, err
		}
		models = append(models, page...)
		if len(page) < s.batchSize {
			return models, nil
		}
		last := page[len(page)-1]
		after = &pagination.Position{Key: last.DisplayName, ID: last.ID.String()}
	}
}

func (s *ModelCacheServiceImpl) Refresh(ctx context.Context, id uuid.UUID) {
	if !platformModels(ctx) {
		return
	}
	start := time.Now()
	version, err := s.cache.Invalidate(ctx, id, s.ttl)
	if err != nil {
		s.observe(ctx, metrics.ModelCacheRefresh, metrics.ModelCacheError, start)
		return
	}
	models, err := s.loadModels(ctx, id)
	if err == nil {
		err = s.cache.Replace(ctx, id, version, models, s.ttl)
	}
	if err != nil {
		s.observe(ctx, metrics.ModelCacheRefresh, metrics.ModelCacheError, start)
		return
	}
	s.observe(ctx, metrics.ModelCacheRefresh, metrics.ModelCacheMiss, start)
}

func (s *ModelCacheServiceImpl) Invalidate(ctx context.Context, id uuid.UUID) {
	if !platformModels(ctx) {
		return
	}
	start := time.Now()
	if _, err := s.cache.Invalidate(ctx, id, s.ttl); err != nil {
		s.observe(ctx, metrics.ModelCacheInvalidate, metrics.ModelCacheError, start)
		return
	}
	s.observe(ctx, metrics.ModelCacheInvalidate, metrics.ModelCacheMiss, start)
}

func platformModels(ctx context.Context) bool {
	id, err := tenant.ID(ctx)
	return err == nil && id == tenant.PlatformID
}

func (s *ModelCacheServiceImpl) observe(ctx context.Context, operation, result string, start time.Time) {
	elapsed := time.Since(start)
	if s.recorder != nil {
		s.recorder.ObserveModelCache(operation, result, elapsed)
	}
	if result == metrics.ModelCacheError {
		s.log.WarnContext(ctx, modelCacheLogMessage, slog.String(modelCacheOperationField, operation), slog.String(modelCacheResultField, result), slog.Int64(logging.FieldDurationMS, elapsed.Milliseconds()))
		return
	}
	s.log.DebugContext(ctx, modelCacheLogMessage, slog.String(modelCacheOperationField, operation), slog.String(modelCacheResultField, result), slog.Int64(logging.FieldDurationMS, elapsed.Milliseconds()))
}

func cachedModelsPage(models []model.LLMModel, capability *model.Capability, q string, after *pagination.Position, params pagination.Params) pagination.Page[model.LLMModel] {
	q = strings.ToLower(strings.TrimSpace(q))
	filtered := make([]model.LLMModel, 0, params.Fetch())
	for _, m := range models {
		if !modelAfterPosition(m, after) || !modelMatchesFilter(m, capability, q) {
			continue
		}
		filtered = append(filtered, m)
		if len(filtered) == params.Fetch() {
			break
		}
	}
	return pagination.Trim(filtered, params, func(m model.LLMModel) string { return pagination.Encode(m.DisplayName, m.ID.String()) })
}

func optionalModelCache(cache []ModelCacheService) ModelCacheService {
	if len(cache) > 0 {
		return cache[0]
	}
	return nil
}

func modelAfterPosition(m model.LLMModel, after *pagination.Position) bool {
	return after == nil || m.DisplayName > after.Key || (m.DisplayName == after.Key && m.ID.String() > after.ID)
}

func modelMatchesFilter(m model.LLMModel, capability *model.Capability, q string) bool {
	if capability != nil && !slices.Contains(m.Capabilities, *capability) {
		return false
	}
	return q == "" || strings.Contains(strings.ToLower(m.DisplayName), q) || strings.Contains(strings.ToLower(m.ModelRef), q)
}

func invalidateModelCache(ctx context.Context, cache ModelCacheService, providerID uuid.UUID, mutationErr error) {
	if mutationErr == nil && cache != nil {
		cache.Invalidate(ctx, providerID)
	}
}

func refreshModelCache(ctx context.Context, cache ModelCacheService, providerID uuid.UUID, mutationErr error) {
	if mutationErr == nil && cache != nil {
		cache.Refresh(ctx, providerID)
	}
}
