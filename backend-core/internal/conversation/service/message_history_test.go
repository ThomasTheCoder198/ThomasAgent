package service

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type historyReader struct {
	before   *int64
	beforeID string
	limit    int
}

func (reader *historyReader) ListPage(_ context.Context, _ postgres.DBTX, _ uuid.UUID, before *int64, id string, limit int) ([]model.Message, error) {
	reader.before, reader.beforeID, reader.limit = before, id, limit
	if before != nil {
		return []model.Message{{ID: "old", Seq: 1}}, nil
	}
	return []model.Message{{ID: "latest", Seq: 3}, {ID: "middle", Seq: 2}, {ID: "old", Seq: 1}}, nil
}
func TestReadMessagePage_ContinuesBySequenceAndID(t *testing.T) {
	reader := &historyReader{}
	page, err := ReadMessagePage(t.Context(), nil, reader, uuid.New(), pagination.Params{Limit: 2})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.Equal(t, 3, reader.limit)
	last, err := ReadMessagePage(t.Context(), nil, reader, uuid.New(), pagination.Params{Limit: 2, Cursor: page.NextCursor})
	require.NoError(t, err)
	require.EqualValues(t, 2, *reader.before)
	require.Equal(t, "middle", reader.beforeID)
	require.Equal(t, "old", last.Items[0].ID)
	require.Empty(t, last.NextCursor)
}
func TestReadMessagePage_RejectsInvalidSequence(t *testing.T) {
	for _, cursor := range []string{"!!!", pagination.Encode("0", "message"), pagination.Encode("not-a-sequence", "message")} {
		_, err := ReadMessagePage(t.Context(), nil, nil, uuid.New(), pagination.Params{Limit: 2, Cursor: cursor})
		require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err))
	}
}
