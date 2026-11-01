package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	approvalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/repository"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func parkInput(runID, conversationID uuid.UUID, id, callID string) approvalmodel.Approval {
	return approvalmodel.Approval{ID: id, RunID: runID, ConversationID: conversationID, ToolCallID: callID, ToolName: "app_sample_create_note",
		InputSHA256: "h", Status: approvalmodel.StatusPending, ExpiresAt: time.Now().Add(time.Hour)}
}

func assistantParts(id, state string) convmodel.Message {
	return convmodel.Message{ID: id, Role: convmodel.RoleAssistant, Parts: json.RawMessage(`[{"type":"dynamic-tool","state":"` + state + `"}]`)}
}

// ParkRun is fenced like FinishRun: the lease must be live, and everything it writes (run state, message, approvals,
// totals) commits together or not at all.
func TestChatStore_ParkRunStoresStateMessageApprovalsAndReleasesTheLease(t *testing.T) {
	f := newLeaseFixture(t)
	run := f.begin(t, "1")
	lease := claim(t, f.store, f.ctx, run)
	cost := 0.25
	parked := run
	parked.Status, parked.ModelRef, parked.InputTokens, parked.OutputTokens, parked.CostUSD = convmodel.RunStatusAwaitingApproval, "test/chat", 10, 3, &cost

	err := f.store.ParkRun(f.ctx, lease, parked, assistantParts("a-1", "approval-requested"), json.RawMessage(`{"version":1}`),
		[]approvalmodel.Approval{parkInput(run.ID, run.ConversationID, "appr_1", "call_1"), parkInput(run.ID, run.ConversationID, "appr_2", "call_2")})

	require.NoError(t, err)
	status, code, token, until := f.runRow(t, run.ID)
	require.Equal(t, "awaiting_approval", status)
	require.Empty(t, code)
	require.Nil(t, token, "a parked run holds no lease")
	require.Nil(t, until)
	var state string
	var finished bool
	var in, out int64
	var storedCost float64
	require.NoError(t, f.pool.QueryRow(context.Background(),
		`SELECT pending_approval::text, finished_at IS NOT NULL, input_tokens, output_tokens, cost_usd::float8 FROM runs WHERE id = $1`, run.ID).Scan(&state, &finished, &in, &out, &storedCost))
	require.JSONEq(t, `{"version":1}`, state)
	require.True(t, finished)
	require.Equal(t, int64(10), in)
	require.Equal(t, int64(3), out)
	require.InDelta(t, cost, storedCost, 1e-9)
	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE id = 'a-1'`).Scan(&parts))
	require.Contains(t, parts, "approval-requested")
	stored, err := approvalrepository.NewApprovalRepo().ForRun(f.ctx, f.pool, run.ID)
	require.NoError(t, err)
	require.Len(t, stored, 2)

	// A parked run does not block the conversation: uq_runs_one_active covers only 'running' runs. A new message
	// supersedes it (M3a R5, 3a.3-5): the parked run ends cancelled in the new run's transaction.
	next := f.begin(t, "2")
	require.NotEqual(t, run.ID, next.ID)
	read, err := f.store.RunStatus(f.ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, convmodel.RunStatusCancelled, read.Status)
}

func TestChatStore_ParkRunAfterLeaseLossWritesNothing(t *testing.T) {
	f := newLeaseFixture(t)
	run := f.begin(t, "1")
	lease := claim(t, f.store, f.ctx, run)
	_, err := f.pool.Exec(context.Background(), `UPDATE runs SET lease_until = now() - interval '1 second' WHERE id = $1`, run.ID)
	require.NoError(t, err)

	err = f.store.ParkRun(f.ctx, lease, run, assistantParts("a-1", "approval-requested"), json.RawMessage(`{"version":1}`),
		[]approvalmodel.Approval{parkInput(run.ID, run.ConversationID, "appr_1", "call_1")})

	require.ErrorIs(t, err, errors.ErrRunLeaseLost)
	var approvals, messages int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM approvals`).Scan(&approvals))
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE id = 'a-1'`).Scan(&messages))
	require.Zero(t, approvals)
	require.Zero(t, messages)
	status, _, _, _ := f.runRow(t, run.ID)
	require.Equal(t, "running", status, "the row is the new owner's to settle")
}

// FinishRun takes the approvals a cap or a Stop cut off and stores them already cancelled (R6), in the same transaction.
func TestChatStore_FinishRunStoresCancelledApprovals(t *testing.T) {
	f := newLeaseFixture(t)
	run := f.begin(t, "1")
	lease := claim(t, f.store, f.ctx, run)
	closedAt := time.Now()
	cancelled := parkInput(run.ID, run.ConversationID, "appr_1", "call_1")
	cancelled.Status, cancelled.DecidedAt = approvalmodel.StatusCancelled, &closedAt
	failed := run
	failed.Status, failed.ErrorCode = convmodel.RunStatusFailed, string(errors.CodeRunBudgetExceeded)

	require.NoError(t, f.store.FinishRun(f.ctx, lease, failed, assistantParts("a-1", "output-error"), cancelled))

	stored, err := approvalrepository.NewApprovalRepo().ForRun(f.ctx, f.pool, run.ID)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Equal(t, approvalmodel.StatusCancelled, stored[0].Status)
	require.NotNil(t, stored[0].DecidedAt)

	// A parked status is not a finish: only ParkRun may write it.
	second := f.begin(t, "2")
	secondLease := claim(t, f.store, f.ctx, second)
	second.Status = convmodel.RunStatusAwaitingApproval
	require.Error(t, f.store.FinishRun(f.ctx, secondLease, second, convmodel.Message{}))
}
