package repository

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
)

func TestSourceOptionRepo_RequiresTenantBeforeDatabaseAccess(t *testing.T) {
	repo := NewSourceOptionRepo()
	_, _, err := repo.Counts(t.Context(), nil, uuid.New(), model.SourceOptionQuery{})
	require.Error(t, err)
	_, err = repo.List(t.Context(), nil, uuid.New(), model.SourceOptionQuery{}, nil)
	require.Error(t, err)
}
