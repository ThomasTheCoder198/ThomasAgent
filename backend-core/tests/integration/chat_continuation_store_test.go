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
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// parkedConversation is a conversation whose run parked on the approvals named in the tests (a-1 is the assistant
// message, call_1 and call_2 are the tool calls), the state an owner's decisions continue.
type parkedConversation struct {
	*leaseFixture
	parked convmodel.Run
	toolID uuid.UUID
}

const parkedState = `{"version":1,"messages":[],"partialResponses":[null,null]}`

// parkWith parks the first run of a fresh conversation on the approvals; a call with always=true is bound to a real
// `ask` tool row (apps, tool_sources, tools) so "always allow" has something to change.
func parkWith(t *testing.T, calls ...string) parkedConversation {
	t.Helper()
	f := newLeaseFixture(t)
	toolID := seedAskTool(t, f)
	run := f.begin(t, "1")
	lease := claim(t, f.store, f.ctx, run)
	parked := run
	parked.Status = convmodel.RunStatusAwaitingApproval
	var approvals []approvalmodel.Approval
	parts := `[{"type":"text","text":"Tôi sẽ tạo ghi chú."}`
	for _, call := range calls {
		a := parkInput(run.ID, run.ConversationID, "appr_"+call, call)
		a.ToolID = &toolID
		approvals = append(approvals, a)
		parts += `,{"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":"` + call + `","state":"approval-requested","approval":{"id":"appr_` + call + `"}}`
	}
	parts += `]`
	assistant := convmodel.Message{ID: run.AssistantMessageID, Role: convmodel.RoleAssistant, Parts: json.RawMessage(parts)}
	require.NoError(t, f.store.ParkRun(f.ctx, lease, parked, assistant, json.RawMessage(parkedState), approvals))
	return parkedConversation{leaseFixture: f, parked: run, toolID: toolID}
}

// seedAskTool inserts a live app with one `ask` tool in the fixture's org.
func seedAskTool(t *testing.T, f *leaseFixture) uuid.UUID {
	t.Helper()
	appID, sourceID, toolID := uuid.New(), uuid.New(), uuid.New()
	ctx := context.Background()
	_, err := f.pool.Exec(ctx, `INSERT INTO apps (id, tenant_id, slug, name) VALUES ($1, 'org-a', 'sample', 'Sample')`, appID)
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO tool_sources (id, tenant_id, kind, app_id) VALUES ($1, 'org-a', 'app', $2)`, sourceID, appID)
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO tools (id, tenant_id, source_id, name, policy, fingerprint) VALUES ($1, 'org-a', $2, 'create_note', 'ask', 'fp')`, toolID, sourceID)
	require.NoError(t, err)
	return toolID
}

func decisionOf(call string, approved, always bool) approvalmodel.Decision {
	return approvalmodel.Decision{ApprovalID: "appr_" + call, ToolCallID: call, Approved: approved, Always: always}
}

func (f parkedConversation) continueWith(decisions ...approvalmodel.Decision) (convmodel.Run, string, error) {
	return f.store.BeginContinuation(f.ctx, convmodel.BeginContinuationInput{ConversationID: f.conv, AssistantMessageID: f.parked.AssistantMessageID,
		Decisions: decisions, UserID: f.user, Deadline: time.Now().Add(testRunDeadline)})
}

func (f parkedConversation) approvalStatuses(t *testing.T) map[string]string {
	t.Helper()
	rows, err := approvalrepository.NewApprovalRepo().ForRun(f.ctx, f.pool, f.parked.ID)
	require.NoError(t, err)
	out := map[string]string{}
	for _, row := range rows {
		out[row.ID] = string(row.Status)
	}
	return out
}

func (f parkedConversation) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

func (f parkedConversation) parentRow(t *testing.T) (status string, pendingSet bool) {
	t.Helper()
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status, pending_approval IS NOT NULL FROM runs WHERE id = $1`, f.parked.ID).Scan(&status, &pendingSet))
	return status, pendingSet
}

func (f parkedConversation) storedParts(t *testing.T) string {
	t.Helper()
	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE conversation_id = $1 AND id = $2`, f.conv, f.parked.AssistantMessageID).Scan(&parts))
	return parts
}

func TestChatStore_BeginContinuationConsumesEveryApprovalOnce(t *testing.T) {
	f := parkWith(t, "call_1", "call_2")

	run, outboxID, err := f.continueWith(decisionOf("call_1", true, false), decisionOf("call_2", false, false))

	require.NoError(t, err)
	require.NotEmpty(t, outboxID)
	require.Equal(t, &f.parked.ID, run.ResumedFromRunID)
	require.Equal(t, f.parked.AssistantMessageID, run.AssistantMessageID, "the continuation writes into the same assistant message")
	require.Equal(t, convmodel.RunStatusRunning, run.Status)
	require.Equal(t, map[string]string{"appr_call_1": "approved", "appr_call_2": "denied"}, f.approvalStatuses(t))
	status, pendingSet := f.parentRow(t)
	require.Equal(t, "resumed", status, "R1: resumed, not completed")
	require.True(t, pendingSet, "the parked state stays until the continuation ends")
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM outbox WHERE topic = $1`, convmodel.StreamChatRuns), "one job for the first run, one for the continuation")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM runs WHERE resumed_from_run_id = $1`, f.parked.ID))
	var decidedBy uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT decided_by FROM approvals WHERE id = 'appr_call_1'`).Scan(&decidedBy))
	require.Equal(t, f.user, decidedBy)

	// Step 4b: the stored message shows no live buttons even if the continuation dies now.
	parts := f.storedParts(t)
	require.NotContains(t, parts, "approval-requested")
	require.JSONEq(t, `"approval-responded"`, partAt(t, parts, 1, "state"))
	require.JSONEq(t, `{"id":"appr_call_1","approved":true}`, partAt(t, parts, 1, "approval"))
	require.JSONEq(t, `{"id":"appr_call_2","approved":false}`, partAt(t, parts, 2, "approval"))

	// Audit: one decided row per decision, by the approving user.
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.approval.decided' AND actor = $1`, "user:"+f.user.String()))
	require.Zero(t, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.policy.changed'`))
}

func TestChatStore_BeginContinuationSecondTabGetsClosed(t *testing.T) {
	f := parkWith(t, "call_1")
	_, _, err := f.continueWith(decisionOf("call_1", true, false))
	require.NoError(t, err)

	_, _, err = f.continueWith(decisionOf("call_1", true, false))

	require.ErrorIs(t, err, errors.ErrToolApprovalClosed)
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM runs WHERE resumed_from_run_id = $1`, f.parked.ID), "exactly one continuation")
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM outbox WHERE topic = $1`, convmodel.StreamChatRuns), "the first run's job and one continuation job")
}

func TestChatStore_BeginContinuationMissingDecisionRejected(t *testing.T) {
	f := parkWith(t, "call_1", "call_2")

	_, _, err := f.continueWith(decisionOf("call_1", true, false))

	require.ErrorIs(t, err, errors.ErrValidationFailed)
	fields := errors.ToAppError(err).Details["fields"].([]map[string]string)
	require.Equal(t, []map[string]string{{"field": "message.parts", "code": errors.FieldCodeApprovalMissing}}, fields)
	require.Equal(t, map[string]string{"appr_call_1": "pending", "appr_call_2": "pending"}, f.approvalStatuses(t), "nothing consumed")
	status, pendingSet := f.parentRow(t)
	require.Equal(t, "awaiting_approval", status)
	require.True(t, pendingSet)
}

func TestChatStore_BeginContinuationExpiredApprovalClosed(t *testing.T) {
	f := parkWith(t, "call_1")
	_, err := f.pool.Exec(context.Background(), `UPDATE approvals SET expires_at = now() - interval '1 minute'`)
	require.NoError(t, err)

	_, _, err = f.continueWith(decisionOf("call_1", true, false))

	require.ErrorIs(t, err, errors.ErrToolApprovalClosed)
	status, _ := f.parentRow(t)
	require.Equal(t, "awaiting_approval", status, "the run is left for the sweep to cancel")
}

func TestChatStore_BeginContinuationForeignAndUnknownApprovals(t *testing.T) {
	f := parkWith(t, "call_1")
	seedReadyOrg(t, f.pool, "org-b")
	other := seedUser(t, f.pool, "b@test.local")

	_, _, err := f.store.BeginContinuation(conversationContext("org-b", other), convmodel.BeginContinuationInput{ConversationID: f.conv,
		AssistantMessageID: f.parked.AssistantMessageID, Decisions: []approvalmodel.Decision{decisionOf("call_1", true, false)}, UserID: other,
		Deadline: time.Now().Add(testRunDeadline)})
	require.ErrorIs(t, err, errors.ErrConversationNotFound, "the conversation itself is not org-b's")

	_, _, err = f.continueWith(decisionOf("call_9", true, false))
	require.ErrorIs(t, err, errors.ErrToolApprovalNotFound, "an approval id that is not this run's")

	wrongCall := approvalmodel.Decision{ApprovalID: "appr_call_1", ToolCallID: "call_9", Approved: true}
	_, _, err = f.continueWith(wrongCall)
	require.ErrorIs(t, err, errors.ErrToolApprovalNotFound, "the approval id must match its tool call")
	require.Equal(t, map[string]string{"appr_call_1": "pending"}, f.approvalStatuses(t))
}

func TestChatStore_ParkedRunPreChecks(t *testing.T) {
	f := parkWith(t, "call_1")

	run, conversation, err := f.store.ParkedRun(f.ctx, f.conv, f.parked.AssistantMessageID)
	require.NoError(t, err)
	require.Equal(t, f.parked.ID, run.ID)
	require.Equal(t, f.agent, conversation.AgentID, "the conversation gives CheckModel its Agent")
	require.Equal(t, convmodel.RunStatusAwaitingApproval, run.Status)

	_, _, err = f.store.ParkedRun(f.ctx, f.conv, "no-such-message")
	require.ErrorIs(t, err, errors.ErrToolApprovalClosed)

	seedReadyOrg(t, f.pool, "org-b")
	other := seedUser(t, f.pool, "b@test.local")
	_, _, err = f.store.ParkedRun(conversationContext("org-b", other), f.conv, f.parked.AssistantMessageID)
	require.ErrorIs(t, err, errors.ErrConversationNotFound)

	_, _, err = f.continueWith(decisionOf("call_1", true, false))
	require.NoError(t, err)
	_, _, err = f.store.ParkedRun(f.ctx, f.conv, f.parked.AssistantMessageID)
	require.ErrorIs(t, err, errors.ErrToolApprovalClosed, "a resumed run is not parked any more")
}

func TestChatStore_BeginContinuationOnARunThatIsNotParked(t *testing.T) {
	f := newLeaseFixture(t)
	run := f.begin(t, "1")
	lease := claim(t, f.store, f.ctx, run)
	done := run
	done.Status = convmodel.RunStatusCompleted
	require.NoError(t, f.store.FinishRun(f.ctx, lease, done, assistantParts("a-1", "output-available")))

	_, _, err := f.store.BeginContinuation(f.ctx, convmodel.BeginContinuationInput{ConversationID: f.conv, AssistantMessageID: "a-1",
		Decisions: []approvalmodel.Decision{decisionOf("call_1", true, false)}, UserID: f.user, Deadline: time.Now().Add(testRunDeadline)})

	require.ErrorIs(t, err, errors.ErrToolApprovalClosed)
}

func TestChatStore_BeginContinuationAlwaysAllow(t *testing.T) {
	t.Run("sets the tool policy to auto and audits it once", func(t *testing.T) {
		f := parkWith(t, "call_1", "call_2")

		_, _, err := f.continueWith(decisionOf("call_1", true, true), decisionOf("call_2", true, true))

		require.NoError(t, err)
		require.Equal(t, "auto", f.toolPolicy(t))
		require.Equal(t, 1, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.policy.changed'`),
			"two approvals of one tool change its policy once")
		var meta string
		var actor string
		require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata::text, actor FROM audit_events WHERE action = 'tool.policy.changed'`).Scan(&meta, &actor))
		require.Equal(t, "user:"+f.user.String(), actor)
		require.JSONEq(t, `{"toolId":"`+f.toolID.String()+`","from":"ask","to":"auto","reason":"always_allow","approvalId":"appr_call_1"}`, meta)
	})

	t.Run("a denial never carries always", func(t *testing.T) {
		f := parkWith(t, "call_1")

		_, _, err := f.continueWith(decisionOf("call_1", false, true))

		require.NoError(t, err)
		require.Equal(t, "ask", f.toolPolicy(t))
		require.Zero(t, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.policy.changed'`))
	})

	t.Run("an operator who set the tool off meanwhile is not overridden", func(t *testing.T) {
		f := parkWith(t, "call_1")
		_, err := f.pool.Exec(context.Background(), `UPDATE tools SET policy = 'off' WHERE id = $1`, f.toolID)
		require.NoError(t, err)

		_, _, err = f.continueWith(decisionOf("call_1", true, true))

		require.NoError(t, err)
		require.Equal(t, "off", f.toolPolicy(t))
		require.Zero(t, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.policy.changed'`))
	})

	t.Run("rollback after the policy write", func(t *testing.T) {
		f := parkWith(t, "call_1")
		// A second run of the conversation is live: steps 3, 4 and 4b succeed inside the transaction, then step 6 hits
		// uq_runs_one_active. BeginContinuation does not run ExpireStale, so the seeded run stays live.
		_, err := f.pool.Exec(context.Background(), `INSERT INTO runs (id, tenant_id, conversation_id, assistant_message_id, status, deadline_at, request_id, lease_token, lease_until)
			VALUES ($1, 'org-a', $2, 'a-live', 'running', now() + interval '1 hour', 'req_live', $3, now() + interval '1 hour')`, uuid.New(), f.conv, uuid.New())
		require.NoError(t, err)

		_, _, err = f.continueWith(decisionOf("call_1", true, true))

		require.ErrorIs(t, err, errors.ErrRunAlreadyActive)
		require.Equal(t, "ask", f.toolPolicy(t), "the policy write rolled back with the transaction")
		require.Zero(t, f.count(t, `SELECT count(*) FROM audit_events WHERE action IN ('tool.policy.changed', 'tool.approval.decided')`))
		require.Equal(t, map[string]string{"appr_call_1": "pending"}, f.approvalStatuses(t))
		status, pendingSet := f.parentRow(t)
		require.Equal(t, "awaiting_approval", status)
		require.True(t, pendingSet, "pending_approval is intact")
		require.Contains(t, f.storedParts(t), "approval-requested")
		require.NotContains(t, f.storedParts(t), "approval-responded")
		require.Equal(t, 1, f.count(t, `SELECT count(*) FROM outbox WHERE topic = $1`, convmodel.StreamChatRuns), "only the first run's job: none for the continuation")
		require.Zero(t, f.count(t, `SELECT count(*) FROM runs WHERE resumed_from_run_id = $1`, f.parked.ID))
	})
}

func (f parkedConversation) toolPolicy(t *testing.T) string {
	t.Helper()
	var policy string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT policy FROM tools WHERE id = $1`, f.toolID).Scan(&policy))
	return policy
}

// A continuation ends in the message it continues, and the parent's parked state goes with it (R1, I6).
func TestChatStore_ContinuationFinishUpdatesTheMessageAndClearsTheParent(t *testing.T) {
	f := parkWith(t, "call_1")
	cont, _, err := f.continueWith(decisionOf("call_1", true, false))
	require.NoError(t, err)
	lease := claim(t, f.store, f.ctx, cont)
	done := cont
	done.Status = convmodel.RunStatusCompleted
	final := convmodel.Message{ID: cont.AssistantMessageID, Role: convmodel.RoleAssistant,
		Parts: json.RawMessage(`[{"type":"text","text":"Tôi sẽ tạo ghi chú."},{"type":"dynamic-tool","toolCallId":"call_1","state":"output-available"},{"type":"text","text":"Xong."}]`)}

	require.NoError(t, f.store.FinishRun(f.ctx, lease, done, final))

	status, pendingSet := f.parentRow(t)
	require.Equal(t, "resumed", status)
	require.False(t, pendingSet, "the parked output never outlives the chain")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM messages WHERE conversation_id = $1 AND id = $2`, f.conv, cont.AssistantMessageID), "one message, updated")
	require.Contains(t, f.storedParts(t), "Xong.")
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM messages WHERE conversation_id = $1`, f.conv), "the user message and the one assistant message")
}

func TestChatStore_ContinuationThatParksAgainUpdatesTheMessageAndClearsTheParent(t *testing.T) {
	f := parkWith(t, "call_1")
	cont, _, err := f.continueWith(decisionOf("call_1", true, false))
	require.NoError(t, err)
	lease := claim(t, f.store, f.ctx, cont)
	again := cont
	again.Status = convmodel.RunStatusAwaitingApproval
	second := parkInput(cont.ID, cont.ConversationID, "appr_call_2", "call_2")
	second.ToolID = &f.toolID
	msg := convmodel.Message{ID: cont.AssistantMessageID, Role: convmodel.RoleAssistant, Parts: json.RawMessage(
		`[{"type":"dynamic-tool","toolCallId":"call_1","state":"output-available"},{"type":"dynamic-tool","toolCallId":"call_2","state":"approval-requested","approval":{"id":"appr_call_2"}}]`)}

	require.NoError(t, f.store.ParkRun(f.ctx, lease, again, msg, json.RawMessage(parkedState), []approvalmodel.Approval{second}))

	_, pendingSet := f.parentRow(t)
	require.False(t, pendingSet)
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM messages WHERE conversation_id = $1 AND id = $2`, f.conv, cont.AssistantMessageID))
	require.Contains(t, f.storedParts(t), "appr_call_2")
	var status string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status FROM runs WHERE id = $1`, cont.ID).Scan(&status))
	require.Equal(t, "awaiting_approval", status, "the chain goes on: the continuation is now the parked run")

	// The chain can be continued again from the second park.
	next, _, err := f.store.BeginContinuation(f.ctx, convmodel.BeginContinuationInput{ConversationID: f.conv, AssistantMessageID: cont.AssistantMessageID,
		Decisions: []approvalmodel.Decision{decisionOf("call_2", true, false)}, UserID: f.user, Deadline: time.Now().Add(testRunDeadline)})
	require.NoError(t, err)
	require.Equal(t, &cont.ID, next.ResumedFromRunID)
}

// I6: every terminal path of a continuation clears the parent's parked state, and the parent stays resumed.
func TestResume_FailedContinuationClearsParentState(t *testing.T) {
	ends := map[string]func(t *testing.T, f parkedConversation, cont convmodel.Run, lease convmodel.Lease){
		"worker interrupted (FailRun RUN_INTERRUPTED)": func(t *testing.T, f parkedConversation, cont convmodel.Run, _ convmodel.Lease) {
			flipped, err := f.store.FailRun(f.ctx, cont.ID, string(errors.CodeRunInterrupted), false)
			require.NoError(t, err)
			require.True(t, flipped)
		},
		"queued past deadline after the lease lapsed (FailRun onlyIfExpired)": func(t *testing.T, f parkedConversation, cont convmodel.Run, _ convmodel.Lease) {
			_, err := f.pool.Exec(context.Background(), `UPDATE runs SET lease_until = now() - interval '1 second' WHERE id = $1`, cont.ID)
			require.NoError(t, err)
			flipped, err := f.store.FailRun(f.ctx, cont.ID, string(errors.CodeRunDeadlineExceeded), true)
			require.NoError(t, err)
			require.True(t, flipped)
		},
		"janitor: the next message's ExpireStale fails it": func(t *testing.T, f parkedConversation, cont convmodel.Run, _ convmodel.Lease) {
			_, err := f.pool.Exec(context.Background(), `UPDATE runs SET lease_until = now() - interval '1 second' WHERE id = $1`, cont.ID)
			require.NoError(t, err)
			_, _, err = f.store.BeginRun(f.ctx, submitInput(f.conv, f.agent, "u-next", "tiếp", "a-next"))
			require.NoError(t, err)
		},
		"Stop during the continuation (FinishRun cancelled)": func(t *testing.T, f parkedConversation, cont convmodel.Run, lease convmodel.Lease) {
			cancelled := cont
			cancelled.Status = convmodel.RunStatusCancelled
			require.NoError(t, f.store.FinishRun(f.ctx, lease, cancelled, convmodel.Message{}))
		},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			f := parkWith(t, "call_1", "call_2")
			cont, _, err := f.continueWith(decisionOf("call_1", true, false), decisionOf("call_2", false, false))
			require.NoError(t, err)
			lease := claim(t, f.store, f.ctx, cont)

			end(t, f, cont, lease)

			var contStatus string
			require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status FROM runs WHERE id = $1`, cont.ID).Scan(&contStatus))
			require.NotEqual(t, "running", contStatus, "the continuation is terminal")
			status, pendingSet := f.parentRow(t)
			require.Equal(t, "resumed", status, "the parent stays resumed; the chain's failure is the continuation's error_code")
			require.False(t, pendingSet, "pending_approval IS NULL on every terminal path")
			require.Equal(t, 1, f.count(t, `SELECT count(*) FROM messages WHERE conversation_id = $1 AND id = $2`, f.conv, f.parked.AssistantMessageID),
				"the assistant message row still exists")
			parts := f.storedParts(t)
			require.NotContains(t, parts, "approval-requested", "a reload shows no live buttons")
			require.Contains(t, parts, "approval-responded")
		})
	}
}

func TestResume_FailRunAndExpireStaleKeepTheirContracts(t *testing.T) {
	t.Run("FailRun on a plain run still reports flipped", func(t *testing.T) {
		f := newLeaseFixture(t)
		run := f.begin(t, "1")
		claim(t, f.store, f.ctx, run)

		flipped, err := f.store.FailRun(f.ctx, run.ID, string(errors.CodeRunInterrupted), false)
		require.NoError(t, err)
		require.True(t, flipped)
		flipped, err = f.store.FailRun(f.ctx, run.ID, string(errors.CodeRunInterrupted), false)
		require.NoError(t, err)
		require.False(t, flipped, "already failed: nothing changed")
	})
	t.Run("FailRun with onlyIfExpired leaves a live lease alone", func(t *testing.T) {
		f := newLeaseFixture(t)
		run := f.begin(t, "1")
		claim(t, f.store, f.ctx, run)

		flipped, err := f.store.FailRun(f.ctx, run.ID, string(errors.CodeRunDeadlineExceeded), true)
		require.NoError(t, err)
		require.False(t, flipped)
	})
	t.Run("ExpireStale counts the runs it failed, not the parents it cleared", func(t *testing.T) {
		f := parkWith(t, "call_1")
		cont, _, err := f.continueWith(decisionOf("call_1", true, false))
		require.NoError(t, err)
		claim(t, f.store, f.ctx, cont)
		_, err = f.pool.Exec(context.Background(), `UPDATE runs SET lease_until = now() - interval '1 second' WHERE id = $1`, cont.ID)
		require.NoError(t, err)

		n, err := convrepository.NewRunRepo().ExpireStale(f.ctx, f.pool, f.conv, time.Minute)

		require.NoError(t, err)
		require.Equal(t, int64(1), n, "one continuation failed")
		_, pendingSet := f.parentRow(t)
		require.False(t, pendingSet)
	})
}

// LoadHistory leaves the continued message out in SQL, so the window keeps its size (a filter after the read would
// shrink it by one).
func TestChatStore_LoadHistoryExcludesOneMessageWithoutShrinkingTheWindow(t *testing.T) {
	f := newLeaseFixture(t)
	for i, m := range []struct{ id, role string }{{"m1", "user"}, {"m2", "assistant"}, {"m3", "user"}, {"m4", "assistant"}} {
		_, err := f.pool.Exec(context.Background(), `INSERT INTO messages (conversation_id, id, tenant_id, seq, role, parts) VALUES ($1, $2, 'org-a', $3, $4, '[]')`,
			f.conv, m.id, i+1, m.role)
		require.NoError(t, err)
	}

	history, err := f.store.LoadHistory(f.ctx, f.conv, 1, "m4")

	require.NoError(t, err)
	ids := []string{}
	for _, m := range history.Messages {
		ids = append(ids, m.ID)
	}
	require.Equal(t, []string{"m2", "m3"}, ids, "two messages after leaving m4 out")
	whole, err := f.store.LoadHistory(f.ctx, f.conv, 1, "")
	require.NoError(t, err)
	require.Len(t, whole.Messages, 2)
	require.Equal(t, "m4", whole.Messages[1].ID)
}

func TestChatStore_LoadResumeReadsTheParentState(t *testing.T) {
	f := parkWith(t, "call_1", "call_2")
	cont, _, err := f.continueWith(decisionOf("call_1", true, false), decisionOf("call_2", false, false))
	require.NoError(t, err)

	resume, err := f.store.LoadResume(f.ctx, cont)

	require.NoError(t, err)
	require.JSONEq(t, parkedState, string(resume.Parked))
	require.Len(t, resume.Approvals, 2)
	statuses := map[string]approvalmodel.Status{}
	for _, a := range resume.Approvals {
		statuses[a.ToolCallID] = a.Status
		require.NotNil(t, a.DecidedBy)
	}
	require.Equal(t, map[string]approvalmodel.Status{"call_1": approvalmodel.StatusApproved, "call_2": approvalmodel.StatusDenied}, statuses)
	require.Equal(t, f.parked.AssistantMessageID, resume.Message.ID)
	require.Contains(t, string(resume.Message.Parts), "approval-responded")

	_, err = f.store.LoadResume(f.ctx, convmodel.Run{ID: uuid.New(), ConversationID: f.conv})
	require.Error(t, err, "a run that continues nothing has no resume state")
}

func partAt(t *testing.T, parts string, index int, key string) string {
	t.Helper()
	var list []map[string]any
	require.NoError(t, json.Unmarshal([]byte(parts), &list))
	raw, err := json.Marshal(list[index][key])
	require.NoError(t, err)
	return string(raw)
}
