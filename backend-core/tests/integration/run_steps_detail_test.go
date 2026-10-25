package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

func TestRunSteps_DetailRoundTripsAndDefaultsToEmptyObject(t *testing.T) {
	f := newChatFixture(t)
	databaseURL := f.pool.Config().ConnString()
	require.NoError(t, postgres.MigrateDownTo(context.Background(), databaseURL, migrations.FS, "20261021000001_llm_usage_budget.sql"))
	var remaining int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='run_steps' AND column_name='detail'`).Scan(&remaining))
	require.Zero(t, remaining, "Down removes the detail column")
	require.NoError(t, postgres.Migrate(context.Background(), databaseURL, migrations.FS, postgres.Up))
	require.NoError(t, f.runs.InsertStep(f.ctxA, f.pool, convmodel.RunStep{RunID: f.runA, Step: 1,
		Kind: convmodel.StepKindTool, Name: "kb_search", Outcome: convmodel.StepOutcomeSuccess, StartedAt: time.Now()}))
	require.NoError(t, f.runs.InsertStep(f.ctxA, f.pool, convmodel.RunStep{RunID: f.runA, Step: 2,
		Kind: convmodel.StepKindRouter, Name: "smalltalk", Outcome: convmodel.StepOutcomeSuccess, StartedAt: time.Now(),
		Detail: json.RawMessage(`{"route":"smalltalk","confidence":0.93,"calibrated":true}`)}))
	lease := convmodel.Lease{RunID: f.runA, Token: uuid.New(), Owner: "detail-test"}
	_, claimed, err := f.runs.ClaimRun(f.ctxA, f.pool, f.runA, lease, time.Minute)
	require.NoError(t, err)
	require.True(t, claimed)
	store := newChatStore(f.pool)
	require.NoError(t, store.RecordStep(f.ctxA, lease, convmodel.RunStep{RunID: f.runA, Step: 3,
		Kind: convmodel.StepKindTool, Name: "kb_search", Outcome: convmodel.StepOutcomeSuccess, StartedAt: time.Now(),
		Detail: json.RawMessage(`{"toolCallId":"call_1"}`)}))
	steps, err := f.runs.ListSteps(f.ctxA, f.pool, f.runA)
	require.NoError(t, err)
	require.Len(t, steps, 3)
	require.JSONEq(t, `{}`, string(steps[0].Detail))
	require.JSONEq(t, `{"route":"smalltalk","confidence":0.93,"calibrated":true}`, string(steps[1].Detail))
	require.JSONEq(t, `{"toolCallId":"call_1"}`, string(steps[2].Detail), "RecordStep writes fenced detail")
	foreign, err := f.runs.ListSteps(f.ctxB, f.pool, f.runA)
	require.NoError(t, err)
	require.Empty(t, foreign)
}
