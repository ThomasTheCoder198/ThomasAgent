package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

type usageRepoStub struct {
	from, to time.Time
	orgID    string
}

func (r *usageRepoStub) SummaryAcrossTenants(_ context.Context, _ postgres.DBTX, from, to time.Time, orgID string) (model.Summary, error) {
	r.from, r.to, r.orgID = from, to, orgID
	return model.Summary{}, nil
}

func TestUsageService_DefaultRangeIsLast30UTCDays(t *testing.T) {
	repo := &usageRepoStub{}
	now := func() time.Time { return time.Date(2026, 10, 21, 10, 0, 0, 0, time.UTC) }
	svc := NewUsageService(nil, repo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, now)
	summary, err := svc.Summary(context.Background(), "", "", "")
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC), summary.From)
	require.Equal(t, time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC), summary.To)
}

func TestUsageService_RangeTooWide(t *testing.T) {
	repo := &usageRepoStub{}
	svc := NewUsageService(nil, repo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC) })
	_, err := svc.Summary(context.Background(), "2026-01-01T00:00:00Z", "2026-04-04T00:00:00Z", "")
	requireField(t, err, "to")
}

func TestUsageService_FromAfterTo(t *testing.T) {
	repo := &usageRepoStub{}
	svc := NewUsageService(nil, repo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC) })
	_, err := svc.Summary(context.Background(), "2026-01-02T00:00:00Z", "2026-01-01T00:00:00Z", "")
	requireField(t, err, "from")
}

func TestUsageService_ForwardsNormalizedBoundsAndOrg(t *testing.T) {
	repo := &usageRepoStub{}
	svc := NewUsageService(nil, repo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC) })
	_, err := svc.Summary(context.Background(), "2026-01-01T00:00:00+07:00", "2026-04-03T00:00:00+07:00", "org-a")
	require.NoError(t, err)
	require.Equal(t, time.Date(2025, 12, 31, 17, 0, 0, 0, time.UTC), repo.from)
	require.Equal(t, time.Date(2026, 4, 2, 17, 0, 0, 0, time.UTC), repo.to)
	require.Equal(t, "org-a", repo.orgID)
}

func TestUsageService_RejectsMalformedRangeAndOrg(t *testing.T) {
	svc := NewUsageService(nil, &usageRepoStub{}, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC) })
	_, err := svc.Summary(context.Background(), "bad", "2026-01-02T00:00:00Z", "")
	requireField(t, err, "from")
	_, err = svc.Summary(context.Background(), "2026-01-01T00:00:00Z", "", "")
	requireField(t, err, "to")
	_, err = svc.Summary(context.Background(), "", "2026-01-02T00:00:00Z", "")
	requireField(t, err, "from")
	_, err = svc.Summary(context.Background(), "", "", "bad\x00org")
	requireField(t, err, "orgId")
	_, err = svc.Summary(context.Background(), "", "", string([]byte{0xff}))
	requireField(t, err, "orgId")
}

func TestUsageService_AcceptsMaximumRange(t *testing.T) {
	repo := &usageRepoStub{}
	svc := NewUsageService(nil, repo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC) })
	_, err := svc.Summary(context.Background(), "2026-01-01T00:00:00Z", "2026-04-03T00:00:00Z", "")
	require.NoError(t, err)
}

func requireField(t *testing.T, err error, field string) {
	t.Helper()
	var appErr *errors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, errors.CodeValidationFailed, appErr.Code)
	fields, ok := appErr.Details["fields"].([]map[string]string)
	require.True(t, ok)
	require.Equal(t, field, fields[0]["field"])
}
