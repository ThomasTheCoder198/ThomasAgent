package service

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

func TestAppService_ListRejectsMalformedCursorIDBeforeQuery(t *testing.T) {
	svc := &AppServiceImpl{}
	_, err := svc.List(t.Context(), pagination.Params{Cursor: pagination.Encode("slug", "not-a-uuid"), Limit: 5})
	require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err))
}

func TestCollectionService_VersionsRejectsNonTimestampCursorKeyBeforeQuery(t *testing.T) {
	svc := &CollectionServiceImpl{}
	cursor := pagination.Encode("not-a-time", uuid.NewString())
	_, _, err := svc.Versions(t.Context(), uuid.New(), pagination.Params{Cursor: cursor, Limit: 5})
	require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err))
}
