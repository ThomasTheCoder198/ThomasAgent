package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	approvalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
)

const (
	dueIn      = time.Hour
	overdueFor = time.Hour
)

func pendingApproval(runID, conversationID uuid.UUID, id, callID string, expiresAt time.Time) approvalmodel.Approval {
	return approvalmodel.Approval{ID: id, RunID: runID, ConversationID: conversationID, ToolCallID: callID, ToolName: "app_sample_create_note",
		InputSHA256: "h-" + callID, Status: approvalmodel.StatusPending, ExpiresAt: expiresAt}
}

func approvalStatuses(t *testing.T, repo approvalrepository.ApprovalRepo, ctx context.Context, pool *pgxpool.Pool, runID uuid.UUID) map[string]approvalmodel.Status {
	t.Helper()
	rows, err := repo.ForRun(ctx, pool, runID)
	require.NoError(t, err)
	out := map[string]approvalmodel.Status{}
	for _, a := range rows {
		out[a.ID] = a.Status
	}
	return out
}

func TestApprovalRepo_InsertAllAndForRunAreTenantScoped(t *testing.T) {
	pool := pgtest.Start(t)
	repo := approvalrepository.NewApprovalRepo()
	runID, convID := seedRun(t, pool, "org-a", "awaiting_approval")
	seedReadyOrg(t, pool, "org-b")
	ctx := orgContext("org-a")
	closedAt := time.Now()
	require.NoError(t, repo.InsertAll(ctx, pool, []approvalmodel.Approval{
		pendingApproval(runID, convID, "appr_1", "call_1", time.Now().Add(dueIn)),
		{ID: "appr_2", RunID: runID, ConversationID: convID, ToolCallID: "call_2", ToolName: "t", InputSHA256: "h", Status: approvalmodel.StatusCancelled,
			DecidedAt: &closedAt, ExpiresAt: time.Now().Add(dueIn)},
	}))

	got, err := repo.ForRun(ctx, pool, runID)
	require.NoError(t, err)
	require.Len(t, got, 2)
	byID := map[string]approvalmodel.Approval{got[0].ID: got[0], got[1].ID: got[1]}
	require.Equal(t, approvalmodel.StatusPending, byID["appr_1"].Status)
	require.Equal(t, "h-call_1", byID["appr_1"].InputSHA256)
	require.Equal(t, approvalmodel.StatusCancelled, byID["appr_2"].Status, "a call a cap cut off is stored already closed")
	require.NotNil(t, byID["appr_2"].DecidedAt)

	other, err := repo.ForRun(orgContext("org-b"), pool, runID)
	require.NoError(t, err)
	require.Empty(t, other, "another org never reads the run's approvals")
	require.Error(t, repo.InsertAll(orgContext("org-b"), pool, []approvalmodel.Approval{pendingApproval(runID, convID, "appr_x", "call_x", time.Now())}),
		"an approval of another org's run is an FK error")
}

func TestApprovalRepo_ConsumeAllDecidesOnlyMatchingPendingUnexpiredRows(t *testing.T) {
	pool := pgtest.Start(t)
	repo := approvalrepository.NewApprovalRepo()
	runID, convID := seedRun(t, pool, "org-a", "awaiting_approval")
	ctx := orgContext("org-a")
	require.NoError(t, repo.InsertAll(ctx, pool, []approvalmodel.Approval{
		pendingApproval(runID, convID, "appr_1", "call_1", time.Now().Add(dueIn)),
		pendingApproval(runID, convID, "appr_2", "call_2", time.Now().Add(dueIn)),
		pendingApproval(runID, convID, "appr_3", "call_3", time.Now().Add(-overdueFor)),
		pendingApproval(runID, convID, "appr_4", "call_4", time.Now().Add(dueIn)),
	}))
	owner := uuid.New()

	changed, err := repo.ConsumeAll(ctx, pool, runID, []approvalmodel.Decision{
		{ApprovalID: "appr_1", ToolCallID: "call_1", Approved: true, Always: true},
		{ApprovalID: "appr_2", ToolCallID: "call_2", Approved: false, Always: true},
		{ApprovalID: "appr_3", ToolCallID: "call_3", Approved: true},
		{ApprovalID: "appr_4", ToolCallID: "call_other", Approved: true},
	}, owner)

	require.NoError(t, err)
	require.Len(t, changed, 2, "an expired approval and an id bound to another tool call are never consumed")
	byID := map[string]approvalmodel.Approval{changed[0].ID: changed[0], changed[1].ID: changed[1]}
	require.Equal(t, approvalmodel.StatusApproved, byID["appr_1"].Status)
	require.True(t, byID["appr_1"].Always)
	require.Equal(t, approvalmodel.StatusDenied, byID["appr_2"].Status)
	require.False(t, byID["appr_2"].Always, "a denial never carries always-allow")
	require.NotNil(t, byID["appr_1"].DecidedBy)
	require.Equal(t, owner, *byID["appr_1"].DecidedBy)
	require.NotNil(t, byID["appr_1"].DecidedAt)
	require.Equal(t, approvalmodel.StatusPending, approvalStatuses(t, repo, ctx, pool, runID)["appr_3"])

	again, err := repo.ConsumeAll(ctx, pool, runID, []approvalmodel.Decision{{ApprovalID: "appr_1", ToolCallID: "call_1", Approved: false}}, owner)
	require.NoError(t, err)
	require.Empty(t, again, "a decided approval is final: a second tab changes nothing")

	foreign, err := repo.ConsumeAll(orgContext("org-b"), pool, runID, []approvalmodel.Decision{{ApprovalID: "appr_4", ToolCallID: "call_4", Approved: true}}, owner)
	require.NoError(t, err)
	require.Empty(t, foreign, "another org cannot decide this run's approval")
}

func TestApprovalRepo_CloseAllEndsOnlyPendingRows(t *testing.T) {
	pool := pgtest.Start(t)
	repo := approvalrepository.NewApprovalRepo()
	runID, convID := seedRun(t, pool, "org-a", "awaiting_approval")
	ctx := orgContext("org-a")
	require.NoError(t, repo.InsertAll(ctx, pool, []approvalmodel.Approval{
		pendingApproval(runID, convID, "appr_1", "call_1", time.Now().Add(dueIn)),
		pendingApproval(runID, convID, "appr_2", "call_2", time.Now().Add(dueIn)),
	}))
	_, err := repo.ConsumeAll(ctx, pool, runID, []approvalmodel.Decision{{ApprovalID: "appr_1", ToolCallID: "call_1", Approved: true}}, uuid.New())
	require.NoError(t, err)

	closed, err := repo.CloseAll(ctx, pool, runID, approvalmodel.StatusSuperseded)

	require.NoError(t, err)
	require.Len(t, closed, 1)
	require.Equal(t, "appr_2", closed[0].ID)
	require.Equal(t, approvalmodel.StatusSuperseded, closed[0].Status)
	require.Equal(t, approvalmodel.StatusApproved, approvalStatuses(t, repo, ctx, pool, runID)["appr_1"])
	none, err := repo.CloseAll(ctx, pool, runID, approvalmodel.StatusCancelled)
	require.NoError(t, err)
	require.Empty(t, none, "CloseAll after ConsumeAll and a first close returns 0 rows")
}

func TestApprovalRepo_ExpireForRunSkipsANotYetDueRow(t *testing.T) {
	pool := pgtest.Start(t)
	repo := approvalrepository.NewApprovalRepo()
	runID, convID := seedRun(t, pool, "org-a", "awaiting_approval")
	ctx := orgContext("org-a")
	require.NoError(t, repo.InsertAll(ctx, pool, []approvalmodel.Approval{
		pendingApproval(runID, convID, "appr_due", "call_1", time.Now().Add(-overdueFor)),
		pendingApproval(runID, convID, "appr_later", "call_2", time.Now().Add(dueIn)),
	}))

	expired, err := repo.ExpireForRun(ctx, pool, runID)

	require.NoError(t, err)
	require.Len(t, expired, 1)
	require.Equal(t, "appr_due", expired[0].ID)
	require.Equal(t, approvalmodel.StatusExpired, expired[0].Status)
	require.Equal(t, approvalmodel.StatusPending, approvalStatuses(t, repo, ctx, pool, runID)["appr_later"], "a not-yet-due row is left alone")
	again, err := repo.ExpireForRun(ctx, pool, runID)
	require.NoError(t, err)
	require.Empty(t, again)
}

func TestApprovalRepo_ExpiryCandidatesIsOneRowPerDueRunAcrossTenants(t *testing.T) {
	pool := pgtest.Start(t)
	repo := approvalrepository.NewApprovalRepo()
	runA, convA := seedRun(t, pool, "org-a", "awaiting_approval")
	runB, convB := seedRun(t, pool, "org-b", "awaiting_approval")
	runLater, convLater := seedRun(t, pool, "org-a", "awaiting_approval")
	owner := func(conversationID uuid.UUID) uuid.UUID {
		var id uuid.UUID
		require.NoError(t, pool.QueryRow(context.Background(), `SELECT user_id FROM conversations WHERE id = $1`, conversationID).Scan(&id))
		return id
	}
	require.NoError(t, repo.InsertAll(orgContext("org-a"), pool, []approvalmodel.Approval{
		pendingApproval(runA, convA, "appr_a1", "call_1", time.Now().Add(-2*overdueFor)),
		pendingApproval(runA, convA, "appr_a2", "call_2", time.Now().Add(-overdueFor)),
		pendingApproval(runLater, convLater, "appr_l1", "call_1", time.Now().Add(dueIn)),
	}))
	require.NoError(t, repo.InsertAll(orgContext("org-b"), pool, []approvalmodel.Approval{
		pendingApproval(runB, convB, "appr_b1", "call_1", time.Now().Add(-overdueFor)),
	}))

	got, err := repo.ExpiryCandidates(context.Background(), pool, 10)

	require.NoError(t, err)
	require.Equal(t, []approvalmodel.ExpiryCandidate{
		{TenantID: "org-a", UserID: owner(convA), ConversationID: convA, RunID: runA},
		{TenantID: "org-b", UserID: owner(convB), ConversationID: convB, RunID: runB},
	}, got, "one row per due run, oldest due first, each with its own tenant and its conversation owner")
	limited, err := repo.ExpiryCandidates(context.Background(), pool, 1)
	require.NoError(t, err)
	require.Len(t, limited, 1)
}

// A widget conversation has no user (M7 R2), so the cross-tenant expiry read must neither crash on its NULL user_id nor
// offer it for closing: the close needs the conversation owner.
func TestApprovalRepo_ExpiryCandidatesSkipsAWidgetConversationWithoutAUser(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	repo := approvalrepository.NewApprovalRepo()
	runApp, convApp := seedRun(t, pool, "org-a", "awaiting_approval")
	agent := seedAgent(t, pool, "org-a", "widget-agent").String()
	require.NoError(t, insertWidget(t, ctx, pool, widgetID, "org-a", agent, "wk_a"))
	require.NoError(t, insertVisitor(t, ctx, pool, visitorID, "org-a", widgetID))
	convWidget, runWidget := uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, channel, widget_id, visitor_id) VALUES ($1, 'org-a', $2, 'widget', $3, $4)`,
		convWidget, agent, widgetID, visitorID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO runs (id, tenant_id, conversation_id, assistant_message_id, status, deadline_at, request_id)
		VALUES ($1, 'org-a', $2, 'm-w', 'awaiting_approval', now() + interval '5 minutes', 'req_abcdefgh')`, runWidget, convWidget)
	require.NoError(t, err)
	require.NoError(t, repo.InsertAll(orgContext("org-a"), pool, []approvalmodel.Approval{
		pendingApproval(runApp, convApp, "appr_app", "call_1", time.Now().Add(-overdueFor)),
		pendingApproval(runWidget, convWidget, "appr_w", "call_1", time.Now().Add(-overdueFor)),
	}))

	got, err := repo.ExpiryCandidates(context.Background(), pool, 10)

	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, runApp, got[0].RunID)
}
