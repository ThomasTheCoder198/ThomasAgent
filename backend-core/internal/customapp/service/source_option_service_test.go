package service_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type optionRepo struct {
	exists  bool
	queries []model.SourceOptionQuery
	after   *pagination.Position
}

func (r *optionRepo) Counts(_ context.Context, _ postgres.DBTX, _ uuid.UUID, q model.SourceOptionQuery) (model.SourceCounts, bool, error) {
	r.queries = append(r.queries, q)
	return model.SourceCounts{All: 123, Enabled: 2, Attention: 120}, r.exists, nil
}
func (r *optionRepo) List(_ context.Context, _ postgres.DBTX, _ uuid.UUID, q model.SourceOptionQuery, after *pagination.Position) ([]model.SourceOption, error) {
	r.queries = append(r.queries, q)
	r.after = after
	return []model.SourceOption{{ID: uuid.MustParse("10000000-0000-0000-0000-000000000001"), Name: "A"}, {ID: uuid.New(), Name: "B"}}, nil
}

func TestSourceOptionService_ValidatesBeforeReading(t *testing.T) {
	for _, q := range []model.SourceOptionQuery{
		{Kind: "unknown"}, {Kind: model.SourceKindMCP, Scope: "draft"},
		{Kind: model.SourceKindMCP, Params: pagination.Params{Cursor: "invalid"}},
		{Kind: model.SourceKindMCP, Params: pagination.Params{Cursor: pagination.Encode("name", "invalid-uuid")}},
	} {
		repo := &optionRepo{exists: true}
		svc := service.NewSourceOptionService(nil, repo)
		_, err := svc.List(t.Context(), uuid.New(), q)
		require.Equal(t, errors.CodeValidationFailed, errors.ToAppError(err).Code)
		require.Empty(t, repo.queries)
	}
}

func TestSourceOptionService_PagesAndKeepsUnscopedCounts(t *testing.T) {
	repo := &optionRepo{exists: true}
	svc := service.NewSourceOptionService(nil, repo)
	q := model.SourceOptionQuery{Kind: model.SourceKindMCP, Text: "orders", Params: pagination.Params{Limit: 1}}
	page, err := svc.List(t.Context(), uuid.New(), q)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, model.SourceCounts{All: 123, Enabled: 2, Attention: 120}, page.Counts)
	require.Equal(t, model.SourceScopeAll, repo.queries[0].Scope)
	require.Len(t, repo.queries, 2)
	q.Params.Cursor = page.NextCursor
	_, err = svc.List(t.Context(), uuid.New(), q)
	require.NoError(t, err)
	require.Equal(t, "A", repo.after.Key)
	repo.exists = false
	_, err = svc.List(t.Context(), uuid.New(), q)
	require.ErrorIs(t, err, errors.ErrAgentNotFound)
}

func TestPreviewAgentSources_UsesSaveCountWithoutSavingOrEnforcingCap(t *testing.T) {
	h := newHarness(t, withMaxTools(testTightMaxTools))
	app, err := h.svc.Upload(h.ctx(), model.UploadInput{Manifest: []byte(manifestWithTools("preview", 3))})
	require.NoError(t, err)
	agent := h.agent(testOrg)
	ids := []uuid.UUID{app.App.SourceID, app.App.SourceID}
	preview, err := h.svc.PreviewAgentSources(h.ctx(), agent, ids)
	require.NoError(t, err)
	require.Equal(t, testKBTools+3, preview.ToolCount)
	require.Len(t, preview.SourceIDs, 1)
	err = h.svc.SetAgentSources(h.ctx(), agent, ids)
	require.Equal(t, errors.FieldCodeTooManyTools, fieldCode(t, err, "sourceIds"))
	stored, err := h.svc.AgentSources(h.ctx(), agent)
	require.NoError(t, err)
	require.Empty(t, stored.SourceIDs)
	_, err = h.svc.PreviewAgentSources(h.ctx(), agent, []uuid.UUID{uuid.New()})
	require.Equal(t, errors.FieldCodeInvalid, fieldCode(t, err, "sourceIds"))
	_, err = h.svc.PreviewAgentSources(h.ctx(), uuid.New(), nil)
	require.ErrorIs(t, err, errors.ErrAgentNotFound)
}
