package service

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type MessagePageReader interface {
	ListPage(context.Context, postgres.DBTX, uuid.UUID, *int64, string, int) ([]model.Message, error)
}

// ReadMessagePage is shared by operator and visitor histories after their caller proves conversation ownership.
func ReadMessagePage(ctx context.Context, db postgres.DBTX, reader MessagePageReader, conversationID uuid.UUID, params pagination.Params) (pagination.Page[model.Message], error) {
	var before *int64
	var beforeID string
	if params.Cursor != "" {
		position, err := pagination.Decode(params.Cursor)
		if err != nil {
			return pagination.Page[model.Message]{}, err
		}
		seq, err := strconv.ParseInt(position.Key, 10, 64)
		if err != nil || seq < 1 {
			return pagination.Page[model.Message]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
		before, beforeID = &seq, position.ID
	}
	rows, err := reader.ListPage(ctx, db, conversationID, before, beforeID, params.Fetch())
	if err != nil {
		return pagination.Page[model.Message]{}, errors.Normalize(err)
	}
	return pagination.Trim(rows, params, func(message model.Message) string {
		return pagination.Encode(strconv.FormatInt(message.Seq, 10), message.ID)
	}), nil
}
