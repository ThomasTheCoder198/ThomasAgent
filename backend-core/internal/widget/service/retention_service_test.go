package service

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type retentionRepoFake struct {
	widgets []model.Widget
	calls   int
	cutoffs []time.Time
	tenants []string
}

func (f *retentionRepoFake) ListAcrossTenants(context.Context, postgres.DBTX) ([]model.Widget, error) {
	return f.widgets, nil
}
func (f *retentionRepoFake) PurgeConversations(ctx context.Context, _ postgres.DBTX, _ uuid.UUID, cutoff time.Time, batch int) (int64, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	f.tenants = append(f.tenants, id)
	f.cutoffs = append(f.cutoffs, cutoff)
	f.calls++
	if f.calls == 1 {
		return int64(batch), nil
	}
	return 0, nil
}
func (*retentionRepoFake) PurgeVisitors(context.Context, postgres.DBTX, uuid.UUID, time.Time, int) (int64, error) {
	return 0, nil
}

type retentionTxFake struct{}

func (retentionTxFake) WithTransaction(_ context.Context, fn func(pgx.Tx) error) error {
	return fn(nil)
}
func TestRetentionService_PerWidgetCutoffAndBatch(t *testing.T) {
	now := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	repo := &retentionRepoFake{widgets: []model.Widget{{ID: uuid.New(), TenantID: "a", RetentionDays: 1}, {ID: uuid.New(), TenantID: "b", RetentionDays: 90}}}
	svc := NewRetentionService(nil, retentionTxFake{}, repo, config.WidgetConfig{PurgeBatch: 2}, func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	count, err := svc.PurgeInactiveConversations(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	require.Equal(t, []string{"a", "a", "b"}, repo.tenants)
	require.Equal(t, []time.Time{now.Add(-24 * time.Hour), now.Add(-24 * time.Hour), now.Add(-90 * 24 * time.Hour)}, repo.cutoffs)
}
func TestRetentionService_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	repo := &retentionRepoFake{widgets: []model.Widget{{TenantID: "a", RetentionDays: 1}}}
	svc := NewRetentionService(nil, retentionTxFake{}, repo, config.WidgetConfig{PurgeBatch: 2}, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, err := svc.PurgeInactiveConversations(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, repo.calls)
}
