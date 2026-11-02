package service

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type refreshCandidatesFake struct {
	items []mcpmodel.RefreshCandidate
	err   error
}

func (f refreshCandidatesFake) RefreshCandidates(context.Context, postgres.DBTX) ([]mcpmodel.RefreshCandidate, error) {
	return f.items, f.err
}

type refreshSyncFunc func(context.Context, uuid.UUID) (mcpmodel.ServerDetail, error)

func (f refreshSyncFunc) Refresh(ctx context.Context, id uuid.UUID) (mcpmodel.ServerDetail, error) {
	return f(ctx, id)
}

func TestMCPRefreshJob_TenantContextContinuationAndCounts(t *testing.T) {
	items := []mcpmodel.RefreshCandidate{{TenantID: "org-a", ServerID: uuid.New()}, {TenantID: "org-b", ServerID: uuid.New()}, {TenantID: "org-a", ServerID: uuid.New()}}
	var output bytes.Buffer
	log, err := logging.NewLogger(&output, "info", "core", "test", nil)
	require.NoError(t, err)
	now := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	called := 0
	sync := refreshSyncFunc(func(ctx context.Context, id uuid.UUID) (mcpmodel.ServerDetail, error) {
		org, err := tenant.ID(ctx)
		require.NoError(t, err)
		require.Equal(t, items[called].TenantID, org)
		require.Equal(t, items[called].ServerID, id)
		require.Equal(t, "job_12345678", requestid.FromContext(ctx))
		called++
		now = now.Add(time.Second)
		if called == 2 {
			return mcpmodel.ServerDetail{}, errors.ErrMCPUnavailable
		}
		return mcpmodel.ServerDetail{}, nil
	})
	job := NewMCPRefreshJob(refreshCandidatesFake{items: items}, nil, sync, log, func() time.Time { return now })
	ctx := requestid.NewContext(tenant.WithID(t.Context(), tenant.PlatformID), "job_12345678")
	count, err := job.Run(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	require.Equal(t, 3, called)
	decoder := json.NewDecoder(&output)
	var failure, summary map[string]any
	require.NoError(t, decoder.Decode(&failure))
	require.Equal(t, "mcp server refresh failed", failure["msg"])
	require.Equal(t, "MCP_UNAVAILABLE", failure["error_code"])
	require.NoError(t, decoder.Decode(&summary))
	require.Equal(t, "mcp servers refreshed", summary["msg"])
	require.EqualValues(t, 2, summary["count"])
	require.EqualValues(t, 1, summary["failed"])
	require.EqualValues(t, 3000, summary["duration_ms"])
}

func TestMCPRefreshJob_CandidateFailure(t *testing.T) {
	job := NewMCPRefreshJob(refreshCandidatesFake{err: errors.ErrInternalError}, nil, nil, nil, time.Now)
	count, err := job.Run(t.Context())
	require.ErrorIs(t, err, errors.ErrInternalError)
	require.Zero(t, count)
}

func TestMCPRefreshJob_StopsBeforeNextServerWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	called := 0
	sync := refreshSyncFunc(func(context.Context, uuid.UUID) (mcpmodel.ServerDetail, error) {
		called++
		cancel()
		return mcpmodel.ServerDetail{}, nil
	})
	job := NewMCPRefreshJob(refreshCandidatesFake{items: []mcpmodel.RefreshCandidate{{TenantID: "org-a"}, {TenantID: "org-b"}}}, nil, sync, nil, time.Now)
	count, err := job.Run(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.EqualValues(t, 1, count)
	require.Equal(t, 1, called)
}
