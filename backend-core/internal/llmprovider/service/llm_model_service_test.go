package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

func TestDeleteModelInUseIsConflict(t *testing.T) {
	s := newTestService(t, &fakeCatalog{})
	ctx := platformContext(context.Background())
	p := seedProvider(t, s)
	m, _ := s.CreateModel(ctx, model.LLMModelInput{ProviderID: p.ID, ModelRef: "x/fast", DisplayName: "Fast", Capabilities: []model.Capability{model.CapabilityChat}})
	require.NoError(t, s.AssignRole(ctx, model.RoleChatFast, m.ID))
	require.Equal(t, errors.CodeLLMModelInUse, code(t, s.DeleteModel(ctx, m.ID)))
	require.Equal(t, errors.CodeLLMModelInUse, code(t, s.DeleteProvider(ctx, p.ID)))
}

func TestCreateModelValidatesCapabilities(t *testing.T) {
	s := newTestService(t, &fakeCatalog{})
	p := seedProvider(t, s)
	_, err := s.CreateModel(platformContext(context.Background()), model.LLMModelInput{ProviderID: p.ID, ModelRef: "x", DisplayName: "x", Capabilities: []model.Capability{"telepathy"}})
	require.Equal(t, errors.CodeValidationFailed, code(t, err))
	_, err = s.CreateModel(platformContext(context.Background()), model.LLMModelInput{ProviderID: p.ID, ModelRef: "e", DisplayName: "e", Capabilities: []model.Capability{model.CapabilityEmbedding}})
	require.Equal(t, errors.CodeValidationFailed, code(t, err), "embedding models need embeddingDims")
}

func TestCreateModelRejectsCollisionAndPreservesOriginal(t *testing.T) {
	s := newTestService(t, &fakeCatalog{})
	provider := seedProvider(t, s)
	original, err := s.CreateModel(platformContext(t.Context()), model.LLMModelInput{ProviderID: provider.ID, ModelRef: "manual", Capabilities: []model.Capability{model.CapabilityEmbedding}, EmbeddingDims: ptr(384)})
	require.NoError(t, err)
	_, err = s.CreateModel(platformContext(t.Context()), model.LLMModelInput{ProviderID: provider.ID, ModelRef: "manual", Capabilities: []model.Capability{model.CapabilityChat}})
	require.Error(t, err)
	require.Equal(t, errors.CodeLLMNameTaken, errors.ToAppError(err).Code)
	models, err := s.ListModels(platformContext(t.Context()), &provider.ID, nil)
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, original, models[0])
}

func TestModelRejectsInvalidNumericMetadata(t *testing.T) {
	s := newTestService(t, &fakeCatalog{})
	for _, in := range []model.LLMModelInput{
		{ModelRef: "x", ContextWindow: ptr(-1)},
		{ModelRef: "x", EmbeddingDims: ptr(0)},
		{ModelRef: "x", InputPricePerMTok: ptr(-1.0)},
	} {
		_, err := s.CreateModel(platformContext(t.Context()), in)
		require.Equal(t, errors.CodeValidationFailed, code(t, err))
	}
}

func TestListModelsPagesByDisplayNameAndFilters(t *testing.T) {
	s := newTestService(t, &fakeCatalog{})
	ctx := platformContext(context.Background())
	p := seedProvider(t, s)
	// Two models share a display name: the id tiebreak keeps the keyset page boundary from skipping either.
	for i, name := range []string{"Echo", "Alpha", "Alpha", "Delta", "Bravo", "Charlie 100%"} {
		_, err := s.CreateModel(ctx, model.LLMModelInput{ProviderID: p.ID, ModelRef: fmt.Sprintf("x/m%d", i), DisplayName: name, Capabilities: []model.Capability{model.CapabilityChat}})
		require.NoError(t, err)
	}

	var seen []string
	params := pagination.Params{Limit: 2}
	for range 10 {
		page, err := s.LLMModelService.ListModels(ctx, &p.ID, nil, "", params)
		require.NoError(t, err)
		for _, m := range page.Items {
			seen = append(seen, m.DisplayName)
		}
		if page.NextCursor == "" {
			break
		}
		params.Cursor = page.NextCursor
	}
	require.Equal(t, []string{"Alpha", "Alpha", "Bravo", "Charlie 100%", "Delta", "Echo"}, seen)

	page, err := s.LLMModelService.ListModels(ctx, nil, nil, "100%", pagination.Params{Limit: 5})
	require.NoError(t, err)
	require.Len(t, page.Items, 1, "q is a literal, case-insensitive contains")

	_, err = s.LLMModelService.ListModels(ctx, nil, nil, "", pagination.Params{Cursor: "garbage", Limit: 5})
	require.Equal(t, errors.CodeValidationFailed, code(t, err))
}
