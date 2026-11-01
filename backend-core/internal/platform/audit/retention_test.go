package audit

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type retentionFailureDB struct {
	postgres.DBTX
	calls  int
	cancel context.CancelFunc
}

func (db *retentionFailureDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	db.calls++
	if db.calls == 1 {
		if db.cancel != nil {
			db.cancel()
		}
		return pgconn.NewCommandTag("DELETE 2"), nil
	}
	return pgconn.CommandTag{}, errors.ErrInternalError
}

func TestRetention_PartialProgressSurvivesFailureOrCancellation(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "database failure", true: "cancellation"}[cancelled], func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			db := &retentionFailureDB{}
			if cancelled {
				db.cancel = cancel
			}
			var logs bytes.Buffer
			retention := NewRetention(db, config.AuditRetentionConfig{ToolCallRetention: time.Hour, RetentionBatch: 2}, time.Now, slog.New(slog.NewJSONHandler(&logs, nil)))
			count, err := retention.PurgeToolCalls(ctx)
			require.EqualValues(t, 2, count)
			if cancelled {
				require.ErrorIs(t, err, context.Canceled)
				require.Equal(t, 1, db.calls)
			} else {
				require.ErrorIs(t, err, errors.ErrInternalError)
				require.Equal(t, 2, db.calls)
			}
			require.Empty(t, logs.String(), "the periodic runner logs the failure once")
		})
	}
}
