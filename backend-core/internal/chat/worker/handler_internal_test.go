package worker

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

func TestDecodeJob_NeedsARunAndAUser(t *testing.T) {
	good := `{"runId":"` + uuid.NewString() + `","conversationId":"` + uuid.NewString() + `","userId":"` + uuid.NewString() + `"}`
	job, err := decodeJob([]byte(good))
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, job.RunID)
	for _, payload := range []string{``, `not json`, `{}`, `{"runId":"` + uuid.NewString() + `"}`, `{"userId":"` + uuid.NewString() + `"}`} {
		_, err := decodeJob([]byte(payload))
		require.ErrorIs(t, err, errors.ErrChatRunJobInvalid, payload)
	}
}

func TestFailureCode_PrefersTheCauseThatCancelledTheRun(t *testing.T) {
	plain := stderrors.New("boom")
	require.Equal(t, errors.CodeRunOutputTooLarge, failureCode(plain, errors.ErrRunOutputTooLarge))
	require.Equal(t, errors.CodeRunDeadlineExceeded, failureCode(plain, errors.ErrRunDeadlineExceeded))
	require.Equal(t, errors.CodeRagxUnavailable, failureCode(errors.ErrRagxUnavailable, nil))
	require.Equal(t, errors.CodeInternalError, failureCode(plain, nil), "an unknown error is masked by its code")
}

func TestCauseCode_NamesOnlyCapAndDeadline(t *testing.T) {
	cancelled := func(cause error) context.Context {
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(cause)
		return ctx
	}
	require.Empty(t, CauseCode(context.Background()))
	require.Equal(t, "RUN_OUTPUT_TOO_LARGE", CauseCode(cancelled(errors.ErrRunOutputTooLarge)))
	require.Equal(t, "RUN_DEADLINE_EXCEEDED", CauseCode(cancelled(errors.ErrRunDeadlineExceeded)))
	require.Empty(t, CauseCode(cancelled(errors.ErrRunLeaseLost)), "a lost lease writes nothing")
}

func TestLogFinished_NamesTheOutcomeOfTheRun(t *testing.T) {
	for name, tc := range map[string]struct {
		terminal model.Event
		want     string
	}{
		"an answer":     {model.Finish{}, outcomeCompleted},
		"a stopped run": {model.Finish{Cancelled: true}, outcomeCancelled},
		"a parked run":  {model.Finish{Parked: true}, outcomeParked},
		"a failed run":  {model.Error{Code: "PROVIDER_UNAVAILABLE"}, outcomeError},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			log, err := logging.NewLogger(&out, "info", "core-test", "test", nil)
			require.NoError(t, err)
			h := &Handler{Log: log}
			run := convmodel.Run{ID: uuid.New()}

			h.logFinished(context.Background(), run, time.Now(), tc.terminal)

			var line map[string]any
			require.NoError(t, json.Unmarshal(out.Bytes(), &line))
			require.Equal(t, tc.want, line[logging.FieldOutcome])
			require.Equal(t, run.ID.String(), line[logging.FieldRunID])
		})
	}
}

type runMetrics struct{ outcomes []string }

func (*runMetrics) ObserveChatRunQueue(time.Duration) {}
func (m *runMetrics) ObserveChatRun(outcome string, _ time.Duration) {
	m.outcomes = append(m.outcomes, outcome)
}

type endStore struct{ Store }

func (endStore) FailRun(context.Context, uuid.UUID, string, bool) (bool, error) { return true, nil }

type endStream struct{ Stream }

func (endStream) WriteTerminal(context.Context, uuid.UUID, time.Time, model.Event) error { return nil }

func TestConclude_CountsHowEveryClaimedRunEnded(t *testing.T) {
	for name, tc := range map[string]struct {
		terminal model.Event
		execErr  error
		cause    error
		want     string
	}{
		"an answer":          {terminal: model.Finish{}, want: "completed"},
		"a stopped run":      {terminal: model.Finish{Cancelled: true}, want: "cancelled"},
		"a parked run":       {terminal: model.Finish{Parked: true}, want: "parked"},
		"an error terminal":  {terminal: model.Error{Code: "PROVIDER_UNAVAILABLE"}, want: "failed"},
		"an executor error":  {execErr: errors.ErrProviderUnavailable, want: "failed"},
		"a lost lease":       {execErr: errors.ErrRunLeaseLost, want: "lease_lost"},
		"an output over cap": {terminal: model.Finish{}, cause: errors.ErrRunOutputTooLarge, want: "failed"},
		// R1: the heartbeat ticked after the executor's fenced FinishRun released the lease; the run is already stored.
		"a late heartbeat refusal after the answer": {terminal: model.Finish{}, cause: errors.ErrRunLeaseLost, want: "completed"},
		"lease cause with no terminal":              {cause: errors.ErrRunLeaseLost, want: "lease_lost"},
	} {
		t.Run(name, func(t *testing.T) {
			metrics := &runMetrics{}
			h := &Handler{Store: endStore{}, Stream: endStream{}, Log: slog.New(slog.DiscardHandler), Metrics: metrics}

			require.NoError(t, h.conclude(context.Background(), convmodel.Run{ID: uuid.New()}, time.Now(), tc.terminal, tc.execErr, tc.cause))

			require.Equal(t, []string{tc.want}, metrics.outcomes)
		})
	}
}

// The worker opens no span of its own: it only hands the request's span context on, so the executor's chat.run is a
// direct child of the API's server span (B2-4).
func TestWithTraceParent_PutsTheRequestSpanContextIntoCtx(t *testing.T) {
	const traceParent = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	ctx := withTraceParent(context.Background(), traceParent)
	remote := trace.SpanContextFromContext(ctx)
	require.True(t, remote.IsValid())
	require.True(t, remote.IsRemote())
	require.Equal(t, "0af7651916cd43dd8448eb211c80319c", remote.TraceID().String())
	require.Equal(t, "b7ad6b7169203331", remote.SpanID().String())
	require.False(t, trace.SpanFromContext(ctx).IsRecording(), "the handler records nothing")

	require.False(t, trace.SpanContextFromContext(withTraceParent(context.Background(), "")).IsValid(), "no traceparent, no parent")
	require.False(t, trace.SpanContextFromContext(withTraceParent(context.Background(), "garbage")).IsValid())
}

func TestDecodeJob_AWidgetJobNeedsBothVisitorAndWidgetAndNeverAUserToo(t *testing.T) {
	run, widget, user := uuid.NewString(), uuid.NewString(), uuid.NewString()
	base := `"runId":"` + run + `","conversationId":"` + uuid.NewString() + `"`
	job, err := decodeJob([]byte(`{` + base + `,"visitorId":"vis_x","widgetId":"` + widget + `"}`))
	require.NoError(t, err)
	require.Equal(t, "vis_x", job.VisitorID)
	for name, payload := range map[string]string{
		"visitor without widget": `{` + base + `,"visitorId":"vis_x"}`,
		"widget without visitor": `{` + base + `,"widgetId":"` + widget + `"}`,
		"user and visitor":       `{` + base + `,"userId":"` + user + `","visitorId":"vis_x","widgetId":"` + widget + `"}`,
		"user and stray widget":  `{` + base + `,"userId":"` + user + `","widgetId":"` + widget + `"}`,
	} {
		_, err := decodeJob([]byte(payload))
		require.ErrorIs(t, err, errors.ErrChatRunJobInvalid, name)
	}
}

func TestHandler_RestoresMCPCaller(t *testing.T) {
	run, key, widget, user := uuid.New(), uuid.New(), uuid.NewString(), uuid.NewString()
	base := `"runId":"` + run.String() + `","conversationId":"` + uuid.NewString() + `"`
	job, err := decodeJob([]byte(`{` + base + `,"mcpKeyId":"` + key.String() + `"}`))
	require.NoError(t, err)
	require.Equal(t, key, job.MCPKeyID)

	caller, ok := mcpcaller.From(ownerContext(context.Background(), job))
	require.True(t, ok)
	require.Equal(t, key, caller.KeyID)
	_, isVisitor := visitorctx.From(ownerContext(context.Background(), job))
	require.False(t, isVisitor)

	for name, payload := range map[string]string{
		"key and visitor": `{` + base + `,"mcpKeyId":"` + key.String() + `","visitorId":"vis_x","widgetId":"` + widget + `"}`,
		"key and user":    `{` + base + `,"mcpKeyId":"` + key.String() + `","userId":"` + user + `"}`,
		"key and widget":  `{` + base + `,"mcpKeyId":"` + key.String() + `","widgetId":"` + widget + `"}`,
	} {
		_, err := decodeJob([]byte(payload))
		require.ErrorIs(t, err, errors.ErrChatRunJobInvalid, name)
	}
}
