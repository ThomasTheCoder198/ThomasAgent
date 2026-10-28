package service_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type exportRepo struct {
	candidateRepoFake
	rows []model.Candidate
}

func (r *exportRepo) ListForExport(context.Context, postgres.DBTX) ([]model.Candidate, error) {
	return r.rows, nil
}

func TestExport_OneLinePerCandidateOfTheOrgInTheRepoOrder(t *testing.T) {
	repo := &exportRepo{rows: []model.Candidate{{ID: uuid.New(), Question: "q1", Label: "good"}, {ID: uuid.New(), Question: "q2", Label: "bad"}}}
	lines, err := service.NewCandidateExporter(nil, repo).Export(tenant.WithID(t.Context(), "org-a"))
	require.NoError(t, err)
	require.Len(t, lines, 2)
	require.Equal(t, "q1", lines[0].Question)
	require.Equal(t, "q2", lines[1].Question)
}

func TestExport_WithoutATenantInContextIsRefused(t *testing.T) {
	_, err := service.NewCandidateExporter(nil, &exportRepo{}).Export(t.Context())
	require.ErrorIs(t, err, errors.ErrMissingTenant)
}
