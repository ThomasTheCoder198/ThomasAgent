package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// countingDB stands for a database that must not be asked; a query on it fails like any database error.
type countingDB struct {
	postgres.DBTX
	queries *int
}

func (d countingDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	*d.queries++
	return nil, context.Canceled
}

// The id reaches a ::uuid cast, so a forged one must be a 400 on the cursor rather than a database error.
func TestSourceRepoList_RefusesACursorWhoseIDIsNotAUUID(t *testing.T) {
	queries := 0
	ctx := tenant.WithID(t.Context(), "org-a")
	params := pagination.Params{Limit: 1, Cursor: pagination.EncodeTime(time.Now(), "not-a-uuid")}

	_, err := NewSourceRepo().List(ctx, countingDB{queries: &queries}, uuid.New(), params)

	require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err))
	require.Zero(t, queries)
}
