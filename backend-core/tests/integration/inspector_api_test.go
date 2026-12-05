package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	inspectorcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/controller"
	inspectorservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/service"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
)

const (
	inspectorPathFormat = "/api/v1/orgs/%s/runs/%s/inspector"
	inspectorPhoenixURL = "http://localhost:6006/"
	inspectorTraceID    = "0af7651916cd43dd8448eb211c80319c"
	headerTestUserID    = "X-Test-User-Id"
)

// inspectorFixture is the chat API fixture plus the inspector route, mounted as cmd/core/routes.go does behind RequireOrg.
type inspectorFixture struct {
	*chatAPIFixture
	runs  convrepository.RunRepo
	usage usagerepository.UsageRepo
}

func newInspectorFixture(t *testing.T) *inspectorFixture {
	t.Helper()
	f := &inspectorFixture{chatAPIFixture: newChatAPIFixture(t), runs: convrepository.NewRunRepo(), usage: usagerepository.NewUsageRepo()}
	pool := f.llm.pool
	service := inspectorservice.NewInspectorService(pool, f.runs, convrepository.NewConversationRepo(), f.usage, nil, inspectorPhoenixURL)
	f.router.GET(inspectorcontroller.RoutePath, inspectorcontroller.NewInspectorController(service).HandleInspectRun)
	return f
}

// seedRun starts a run of user in org with a tool step (trace id in its detail), a model step and a router step that
// has no ledger row, plus the ledger rows of the first two. It returns the run and its request id.
func (f *inspectorFixture) seedRun(t *testing.T, org string, user uuid.UUID) (convmodel.Run, string) {
	t.Helper()
	pool := f.llm.pool
	ctx, requestID := withRequestID(conversationContext(org, user))
	agent, conversation := seedAgent(t, pool, org, "inspector-"+uuid.NewString()), uuid.New()
	_, _, err := f.store.EnsureConversation(ctx, conversation, agent, user)
	require.NoError(t, err)
	run, _, err := f.store.BeginRun(ctx, submitInput(conversation, agent, "u-"+uuid.NewString(), "Chính sách hoàn tiền bí mật là gì?", "a-"+uuid.NewString()))
	require.NoError(t, err)

	started := time.Now().UTC().Truncate(time.Millisecond)
	steps := []convmodel.RunStep{
		{RunID: run.ID, Step: 1, Kind: convmodel.StepKindRouter, Name: "router", Outcome: convmodel.StepOutcomeSuccess, StartedAt: started, DurationMS: 5,
			Detail: json.RawMessage(`{"route":"kb","confidence":0.9,"calibrated":true}`)},
		{RunID: run.ID, Step: 2, Kind: convmodel.StepKindTool, Name: "kb_search", Outcome: convmodel.StepOutcomeSuccess, StartedAt: started.Add(time.Second), DurationMS: 120,
			Detail: json.RawMessage(`{"toolCallId":"call-1","ragxTraceId":"` + inspectorTraceID + `"}`)},
		{RunID: run.ID, Step: 3, Kind: convmodel.StepKindModel, Name: "chat", Outcome: convmodel.StepOutcomeSuccess, StartedAt: started.Add(2 * time.Second), DurationMS: 900,
			InputTokens: 800, OutputTokens: 60, Detail: json.RawMessage(`{"promptRunes":{"system":10,"history":20,"summary":0},"toolsOffered":["kb_search"]}`)},
	}
	for _, step := range steps {
		require.NoError(t, f.runs.InsertStep(ctx, pool, step))
	}
	for _, e := range []usagemodel.Entry{
		{CallKey: "run:" + run.ID.String() + ":c1", Step: 3, Attempts: 2, CostUSD: costPtr(0.0125), CostSource: usagemodel.CostSourceProvider},
		{CallKey: "run:" + run.ID.String() + ":c2", Step: 3, Attempts: 1, CostUSD: costPtr(0.0075), CostSource: usagemodel.CostSourcePriceTable},
		{CallKey: "run:" + run.ID.String() + ":c3", Step: 2, Attempts: 1, CostSource: usagemodel.CostSourceUnknown},
	} {
		e.TenantID, e.RunID, e.ConversationID = org, &run.ID, &conversation
		e.Provider, e.ModelRef, e.Role, e.Outcome, e.RequestID = "openrouter", "vendor/model", "chat", usagemodel.OutcomeSuccess, requestID
		inserted, err := f.usage.InsertEntry(ctx, pool, e)
		require.NoError(t, err)
		require.True(t, inserted)
	}
	return run, requestID
}

func (f *inspectorFixture) inspect(org string, runID string, user uuid.UUID) *httptest.ResponseRecorder {
	return send(f.router, http.MethodGet, "/api/v1/orgs/"+org+"/runs/"+runID+"/inspector", "", map[string]string{headerTestUserID: user.String()})
}

func TestInspectorAPI_ShapesTheResponse(t *testing.T) {
	f := newInspectorFixture(t)
	run, requestID := f.seedRun(t, "org-a", f.user)

	res := f.inspect("org-a", run.ID.String(), f.user)

	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var body struct {
		Data struct {
			Run           map[string]any   `json:"run"`
			Steps         []map[string]any `json:"steps"`
			UnpricedCalls float64          `json:"unpricedCalls"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body), res.Body.String())
	require.Equal(t, requestID, body.Data.Run["requestId"], "the id of the chat request that began the run")
	require.Equal(t, run.ID.String(), body.Data.Run["id"])
	require.Equal(t, run.ConversationID.String(), body.Data.Run["conversationId"])
	require.Equal(t, run.AssistantMessageID, body.Data.Run["assistantMessageId"])
	require.Equal(t, "running", body.Data.Run["status"])
	require.Contains(t, body.Data.Run, "costUsd", "the key is always present, null while nothing is priced on the run row")
	require.EqualValues(t, 1, body.Data.UnpricedCalls)

	require.Len(t, body.Data.Steps, 3)
	router, tool, model := body.Data.Steps[0], body.Data.Steps[1], body.Data.Steps[2]
	require.EqualValues(t, 1, router["step"])
	require.Equal(t, "router", router["kind"])
	require.Equal(t, map[string]any{"route": "kb", "confidence": 0.9, "calibrated": true}, router["detail"])
	require.Contains(t, router, "costUsd")
	require.Nil(t, router["costUsd"], "no ledger row is null, never 0")
	require.Equal(t, "", router["costSource"])
	require.Equal(t, "", router["traceUrl"])
	require.EqualValues(t, 0, router["calls"])

	require.Equal(t, "kb_search", tool["name"])
	require.Equal(t, map[string]any{"toolCallId": "call-1", "ragxTraceId": inspectorTraceID}, tool["detail"])
	require.Equal(t, "http://localhost:6006/redirects/traces/"+inspectorTraceID, tool["traceUrl"], "no double slash from the configured base")
	require.Nil(t, tool["costUsd"], "an unknown cost is not 0")
	require.Equal(t, "unknown", tool["costSource"])
	require.EqualValues(t, 1, tool["calls"])

	require.InDelta(t, 0.02, model["costUsd"], 1e-9)
	require.Equal(t, "mixed", model["costSource"])
	require.EqualValues(t, 2, model["calls"])
	require.EqualValues(t, 3, model["attempts"])
	require.EqualValues(t, 800, model["inputTokens"])
	require.EqualValues(t, 900, model["durationMs"])
	require.NotEmpty(t, model["startedAt"])
	require.NotContains(t, res.Body.String(), "bí mật", "the question stays in messages.parts, never in the inspection")
}

func TestInspectorAPI_PreM4RunRendersWithoutDetailOrLedger(t *testing.T) {
	f := newInspectorFixture(t)
	run, _ := f.seedRun(t, "org-a", f.user)
	// A run from before M4 has steps stored with the column default and no llm_usage rows.
	pool := f.llm.pool
	_, err := pool.Exec(context.Background(), `DELETE FROM llm_usage WHERE run_id = $1`, run.ID)
	require.NoError(t, err)
	_, err = pool.Exec(context.Background(), `UPDATE run_steps SET detail = DEFAULT WHERE run_id = $1`, run.ID)
	require.NoError(t, err)

	res := f.inspect("org-a", run.ID.String(), f.user)

	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var body struct {
		Data struct {
			Steps         []map[string]any `json:"steps"`
			UnpricedCalls float64          `json:"unpricedCalls"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
	require.Len(t, body.Data.Steps, 3)
	for _, step := range body.Data.Steps {
		require.Equal(t, map[string]any{}, step["detail"])
		require.Nil(t, step["costUsd"])
		require.Equal(t, "", step["costSource"])
		require.Equal(t, "", step["traceUrl"])
	}
	require.Zero(t, body.Data.UnpricedCalls)
}

func TestInspector_ForeignTenantLedgerRowsDoNotJoin(t *testing.T) {
	f := newInspectorFixture(t)
	run, _ := f.seedRun(t, "org-a", f.user)
	inspect := func() map[string]any {
		res := f.inspect("org-a", run.ID.String(), f.user)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var body struct {
			Data struct {
				Steps         []map[string]any `json:"steps"`
				UnpricedCalls float64          `json:"unpricedCalls"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body), res.Body.String())
		require.EqualValues(t, 1, body.Data.Steps[0]["step"])
		return map[string]any{
			"calls": body.Data.Steps[0]["calls"], "attempts": body.Data.Steps[0]["attempts"],
			"costUsd": body.Data.Steps[0]["costUsd"], "costSource": body.Data.Steps[0]["costSource"],
			"unpricedCalls": body.Data.UnpricedCalls,
		}
	}
	want := inspect()
	require.Equal(t, map[string]any{
		"calls": float64(0), "attempts": float64(0), "costUsd": nil, "costSource": "", "unpricedCalls": float64(1),
	}, want)

	ctx, requestID := withRequestID(conversationContext("org-a", f.user))
	for _, entry := range []usagemodel.Entry{
		{CallKey: "foreign-priced:" + uuid.NewString(), TenantID: "org-b", RunID: &run.ID, Step: 1, Attempts: 4,
			Provider: "openrouter", ModelRef: "vendor/model", Role: "chat", CostUSD: costPtr(0.031),
			CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, RequestID: requestID},
		{CallKey: "foreign-unpriced:" + uuid.NewString(), TenantID: "org-b", RunID: &run.ID, Step: 1, Attempts: 2,
			Provider: "openrouter", ModelRef: "vendor/model", Role: "chat", CostSource: usagemodel.CostSourceUnknown,
			Outcome: usagemodel.OutcomeSuccess, RequestID: requestID},
	} {
		inserted, err := f.usage.InsertEntry(ctx, f.llm.pool, entry)
		require.NoError(t, err)
		require.True(t, inserted)
	}
	require.Equal(t, want, inspect(), "same run_id and step from another tenant must not change any inspector ledger field")
}

func TestInspector_OtherOrgRunIsNotFound(t *testing.T) {
	f := newInspectorFixture(t)
	runA, requestA := f.seedRun(t, "org-a", f.user)
	userB := seedUser(t, f.llm.pool, "org-b-user@test.local")
	runB, _ := f.seedRun(t, "org-b", userB)
	require.Equal(t, http.StatusOK, f.inspect("org-a", runA.ID.String(), f.user).Code, "control: the owner reads its own run")
	require.Equal(t, http.StatusOK, f.inspect("org-b", runB.ID.String(), userB).Code, "control: org B reads its own run")

	for name, attempt := range map[string]struct {
		org  string
		run  convmodel.Run
		user uuid.UUID
	}{
		"org A's run under org B's path, by A's user":  {"org-b", runA, f.user},
		"org A's run under org B's path, by B's user":  {"org-b", runA, userB},
		"org A's run under org A's path, by B's user":  {"org-a", runA, userB},
		"org B's run under org A's path, by B's user":  {"org-a", runB, userB},
		"org B's run under org A's path, by A's user":  {"org-a", runB, f.user},
		"org B's run under org B's path, by A's user":  {"org-b", runB, f.user},
		"org A's run under an org that does not exist": {"org-c", runA, f.user},
	} {
		t.Run(name, func(t *testing.T) {
			res := f.inspect(attempt.org, attempt.run.ID.String(), attempt.user)

			require.Equal(t, http.StatusNotFound, res.Code, res.Body.String())
			require.Equal(t, "NOT_FOUND", errorOf(t, res)["code"], "never 403: a caller learns nothing about runs it cannot see")
			require.NotContains(t, res.Body.String(), requestA)
			require.NotContains(t, res.Body.String(), inspectorTraceID)
		})
	}
}

func TestInspector_OtherUsersRunIsNotFound(t *testing.T) {
	f := newInspectorFixture(t)
	run, requestID := f.seedRun(t, "org-a", f.user)
	other := seedUser(t, f.llm.pool, "same-org-other@test.local")
	require.Equal(t, http.StatusOK, f.inspect("org-a", run.ID.String(), f.user).Code, "control: the run's user reads it")

	res := f.inspect("org-a", run.ID.String(), other)

	require.Equal(t, http.StatusNotFound, res.Code, res.Body.String())
	require.Equal(t, "NOT_FOUND", errorOf(t, res)["code"])
	require.NotContains(t, res.Body.String(), requestID)
	require.Equal(t, http.StatusNotFound, f.inspect("org-a", uuid.NewString(), f.user).Code, "an unknown run")
	require.Equal(t, http.StatusNotFound, f.inspect("org-a", "not-a-uuid", f.user).Code, "a malformed id")
}

// A continuation overwrites the run metadata of the message it continues, so the Inspector follows the chain: the parked
// run names the run that continued it and the continuation names its parent, and neither is visible to another org.
func TestInspector_ChainLinks(t *testing.T) {
	f := newInspectorFixture(t)
	ctx, _ := withRequestID(conversationContext("org-a", f.user))
	parked, _ := f.seedRun(t, "org-a", f.user)
	lease := claim(t, f.store, ctx, parked)
	parkedRow := parked
	parkedRow.Status = convmodel.RunStatusAwaitingApproval
	require.NoError(t, f.store.ParkRun(ctx, lease, parkedRow, assistantParts(parked.AssistantMessageID, "approval-requested"),
		json.RawMessage(`{"version":1}`), []approvalmodel.Approval{parkInput(parked.ID, parked.ConversationID, "appr_1", "call_1")}))
	continued, _, err := f.store.BeginContinuation(ctx, convmodel.BeginContinuationInput{ConversationID: parked.ConversationID,
		AssistantMessageID: parked.AssistantMessageID, UserID: f.user, Deadline: time.Now().Add(testRunDeadline),
		Decisions: []approvalmodel.Decision{{ApprovalID: "appr_1", ToolCallID: "call_1", Approved: true}}})
	require.NoError(t, err)

	read := func(org string, id uuid.UUID) (int, map[string]any) {
		res := f.inspect(org, id.String(), f.user)
		var body struct {
			Data struct {
				Run map[string]any `json:"run"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body), res.Body.String())
		return res.Code, body.Data.Run
	}

	code, parkedView := read("org-a", parked.ID)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "resumed", parkedView["status"])
	require.Equal(t, continued.ID.String(), parkedView["resumedByRunId"], "the parked run names its continuation")
	require.Nil(t, parkedView["resumedFromRunId"])

	code, continuedView := read("org-a", continued.ID)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, parked.ID.String(), continuedView["resumedFromRunId"], "the continuation names its parent")
	require.Nil(t, continuedView["resumedByRunId"])

	for _, id := range []uuid.UUID{parked.ID, continued.ID} {
		res := f.inspect("org-b", id.String(), f.user)
		require.Equal(t, http.StatusNotFound, res.Code, "org B cannot read either link")
	}
}
