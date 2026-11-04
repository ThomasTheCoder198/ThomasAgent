package service

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type fakeModelCache struct {
	rows                  []model.LLMModel
	version               string
	loadErr, writeErr     error
	ttl                   time.Duration
	writes, invalidations int
}

func (f *fakeModelCache) Load(context.Context, uuid.UUID) ([]model.LLMModel, string, error) {
	return f.rows, f.version, f.loadErr
}
func (f *fakeModelCache) Replace(_ context.Context, _ uuid.UUID, version string, rows []model.LLMModel, ttl time.Duration) error {
	f.writes++
	f.ttl = ttl
	if f.writeErr != nil {
		return f.writeErr
	}
	if version == f.version {
		f.rows, f.version = rows, uuid.NewString()
	}
	return nil
}
func (f *fakeModelCache) Invalidate(_ context.Context, _ uuid.UUID, ttl time.Duration) (string, error) {
	f.invalidations++
	f.ttl = ttl
	if f.writeErr != nil {
		return "", f.writeErr
	}
	f.rows, f.version = nil, uuid.NewString()
	return f.version, nil
}

type cacheRowsRepo struct {
	repository.LLMModelRepo
	rows  []model.LLMModel
	calls int
	err   error
}

func (r *cacheRowsRepo) ListModels(_ context.Context, _ postgres.DBTX, filter repository.ModelFilter, after *pagination.Position, limit int) ([]model.LLMModel, error) {
	r.calls++
	if r.err != nil {
		return nil, r.err
	}
	rows := []model.LLMModel{}
	for _, m := range r.rows {
		if filter.ProviderID != nil && m.ProviderID != *filter.ProviderID {
			continue
		}
		if after != nil && (m.DisplayName < after.Key || (m.DisplayName == after.Key && m.ID.String() <= after.ID)) {
			continue
		}
		rows = append(rows, m)
		if len(rows) == limit {
			break
		}
	}
	return rows, nil
}

type cacheObservations struct{ results []string }

func (m *cacheObservations) ObserveModelCache(_ string, result string, _ time.Duration) {
	m.results = append(m.results, result)
}

func TestModelCacheMissLoadsDBOnceThenHits(t *testing.T) {
	ctx, id := platformContext(t.Context()), uuid.New()
	rows := []model.LLMModel{{ID: uuid.New(), ProviderID: id, DisplayName: "A", Source: model.ModelSourceManual, CapabilitiesEdited: true}, {ID: uuid.New(), ProviderID: id, DisplayName: "B"}}
	repo, cache, observations := &cacheRowsRepo{rows: rows}, &fakeModelCache{}, &cacheObservations{}
	s := NewModelCacheService(nil, repo, cache, time.Hour, 1, nil, observations)
	got, ok, err := s.List(ctx, id)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, rows, got)
	require.Equal(t, time.Hour, cache.ttl)
	require.Equal(t, 3, repo.calls)
	_, ok, err = s.List(ctx, id)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 3, repo.calls)
	require.Equal(t, []string{metrics.ModelCacheMiss, metrics.ModelCacheHit}, observations.results)
	s.Refresh(ctx, id)
	require.Equal(t, 1, cache.invalidations)
	require.Equal(t, 2, cache.writes)
	s.Invalidate(ctx, id)
	require.Nil(t, cache.rows)
	// An org context must never see a platform snapshot keyed only by provider UUID.
	_, ok, err = s.List(tenant.WithID(t.Context(), "another-org"), id)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestModelCacheErrorsFallBackToDBAndWarnOnce(t *testing.T) {
	for _, writeFailure := range []bool{false, true} {
		t.Run(map[bool]string{false: "read", true: "write"}[writeFailure], func(t *testing.T) {
			ctx := requestid.NewContext(platformContext(t.Context()), "req_cache-test-1234")
			id := uuid.New()
			rows := []model.LLMModel{{ID: uuid.New(), ProviderID: id, DisplayName: "A"}}
			repo, cache := &cacheRowsRepo{rows: rows}, &fakeModelCache{}
			if writeFailure {
				cache.writeErr = errors.ErrInternalError
			} else {
				cache.loadErr = errors.ErrInternalError
			}
			var logs bytes.Buffer
			log, err := logging.NewLogger(&logs, "debug", "test", "test", nil)
			require.NoError(t, err)
			observations := &cacheObservations{}
			cached := NewModelCacheService(nil, repo, cache, time.Hour, 100, log, observations)
			s := NewLLMModelService(nil, repo, nil, cached)
			page, err := s.ListModels(ctx, &id, nil, "", pagination.Params{Limit: 1})
			require.NoError(t, err)
			require.Equal(t, rows, page.Items)
			require.Equal(t, 1, strings.Count(logs.String(), `"level":"WARN"`))
			require.Contains(t, logs.String(), `"request_id":"req_cache-test-1234"`)
			require.Contains(t, logs.String(), `"duration_ms":`)
			require.Equal(t, []string{metrics.ModelCacheError}, observations.results)
		})
	}
}

func TestCachedModelsPaginationAndLiteralSearch(t *testing.T) {
	id := uuid.New()
	first := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	second := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	rows := []model.LLMModel{{ID: first, ProviderID: id, DisplayName: "A|100%", ModelRef: "one", Capabilities: []model.Capability{model.CapabilityChat}}, {ID: second, ProviderID: id, DisplayName: "A|100%", ModelRef: "two", Capabilities: []model.Capability{model.CapabilityChat}}, {ID: uuid.New(), ProviderID: id, DisplayName: "B", ModelRef: "other"}}
	repo, cache := &cacheRowsRepo{}, &fakeModelCache{rows: rows}
	cached := NewModelCacheService(nil, repo, cache, time.Hour, 100, nil, nil)
	s := NewLLMModelService(nil, repo, nil, cached)
	ctx := platformContext(t.Context())
	page, err := s.ListModels(ctx, &id, ptr(model.CapabilityChat), " 100% ", pagination.Params{Limit: 1})
	require.NoError(t, err)
	require.Equal(t, first, page.Items[0].ID)
	page, err = s.ListModels(ctx, &id, ptr(model.CapabilityChat), "100%", pagination.Params{Limit: 1, Cursor: page.NextCursor})
	require.NoError(t, err)
	require.Equal(t, second, page.Items[0].ID)
	require.Empty(t, page.NextCursor)
	page, err = s.ListModels(ctx, &id, nil, "TWO", pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, second, page.Items[0].ID)
	_, err = s.ListModels(ctx, &id, nil, "", pagination.Params{Limit: 1, Cursor: pagination.Encode("A", "invalid-uuid")})
	require.Error(t, err)
	require.Zero(t, repo.calls)
	_, err = s.ListModels(ctx, nil, nil, "", pagination.Params{Limit: 1})
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls)
}
