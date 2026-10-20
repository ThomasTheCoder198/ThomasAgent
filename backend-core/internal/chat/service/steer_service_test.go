package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

type steerPush struct {
	runID      uuid.UUID
	text       string
	maxPending int
	until      time.Time
}

type steerFakes struct {
	run     convmodel.Run
	runErr  error
	pushErr error
	asked   []uuid.UUID
	pushed  []steerPush
}

func (f *steerFakes) ActiveRun(_ context.Context, runID uuid.UUID) (convmodel.Run, error) {
	f.asked = append(f.asked, runID)
	return f.run, f.runErr
}

func (f *steerFakes) Steer(_ context.Context, runID uuid.UUID, text string, maxPending int, until time.Time) error {
	f.pushed = append(f.pushed, steerPush{runID, text, maxPending, until})
	return f.pushErr
}

func newSteerService(f *steerFakes, logs *bytes.Buffer) service.SteerService {
	return service.NewSteerService(f, f, testChatConfig(), slog.New(slog.NewJSONHandler(logs, nil)))
}

func runningRun() convmodel.Run {
	return convmodel.Run{ID: testRunID, Status: convmodel.RunStatusRunning, DeadlineAt: testNow.Add(5 * time.Minute)}
}

func TestSteerService_QueuesTheTrimmedTextForARunningRun(t *testing.T) {
	f := &steerFakes{run: runningRun()}

	err := newSteerService(f, &bytes.Buffer{}).Steer(context.Background(), testRunID, "  chỉ cần bảng giá \n")

	require.NoError(t, err)
	cfg := testChatConfig()
	require.Equal(t, []steerPush{{
		runID: testRunID, text: "chỉ cần bảng giá", maxPending: cfg.SteerMaxPending,
		until: testNow.Add(5*time.Minute + cfg.FinishTimeout),
	}}, f.pushed, "the text expires with the run: deadline_at plus the finish timeout, like the stop key")
}

func TestSteerService_ARunThatIsNotActiveIsNeverPushedTo(t *testing.T) {
	f := &steerFakes{runErr: errors.ErrRunNotActive}

	err := newSteerService(f, &bytes.Buffer{}).Steer(context.Background(), testRunID, "muộn")

	require.ErrorIs(t, err, errors.ErrRunNotActive)
	require.Empty(t, f.pushed)
}

func TestSteerService_RejectsAnEmptyOrTooLongTextBeforeAnyLookup(t *testing.T) {
	for name, tc := range map[string]struct{ text, code string }{
		"empty":      {"", errors.FieldCodeRequired},
		"whitespace": {" \n\t ", errors.FieldCodeRequired},
		"too long":   {strings.Repeat("ế", testChatConfig().SteerMaxRunes+1), errors.FieldCodeInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			f := &steerFakes{run: runningRun()}

			err := newSteerService(f, &bytes.Buffer{}).Steer(context.Background(), testRunID, tc.text)

			var app *errors.AppError
			require.ErrorAs(t, err, &app)
			require.Equal(t, errors.CodeValidationFailed, app.Code)
			require.Equal(t, []map[string]string{{"field": "text", "code": tc.code}}, app.Details["fields"])
			require.Empty(t, f.asked, "validation comes first: no lookup")
			require.Empty(t, f.pushed)
		})
	}
}

func TestSteerService_ATextOfExactlyTheLimitIsAccepted(t *testing.T) {
	f := &steerFakes{run: runningRun()}

	err := newSteerService(f, &bytes.Buffer{}).Steer(context.Background(), testRunID, strings.Repeat("ế", testChatConfig().SteerMaxRunes))

	require.NoError(t, err, "the limit counts runes, not bytes")
}

func TestSteerService_AFullQueueIsReportedAsIs(t *testing.T) {
	f := &steerFakes{run: runningRun(), pushErr: errors.ErrSteerQueueFull}

	err := newSteerService(f, &bytes.Buffer{}).Steer(context.Background(), testRunID, "thêm")

	require.ErrorIs(t, err, errors.ErrSteerQueueFull)
}

// W9: a steer keeps its own request id and joins the run's trail through run_id, whatever happened.
func TestSteerService_LogsTheRunIDAndTheOutcome(t *testing.T) {
	for name, tc := range map[string]struct {
		fakes    *steerFakes
		wantCode string
	}{
		"accepted":      {&steerFakes{run: runningRun()}, ""},
		"not active":    {&steerFakes{runErr: errors.ErrRunNotActive}, string(errors.CodeRunNotActive)},
		"queue full":    {&steerFakes{run: runningRun(), pushErr: errors.ErrSteerQueueFull}, string(errors.CodeSteerQueueFull)},
		"invalid input": {&steerFakes{run: runningRun()}, string(errors.CodeValidationFailed)},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			text := "chỉ cần bảng giá"
			if name == "invalid input" {
				text = ""
			}

			_ = newSteerService(tc.fakes, &logs).Steer(context.Background(), testRunID, text)

			var record map[string]any
			require.NoError(t, json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &record))
			require.Equal(t, "chat steer requested", record["msg"])
			require.Equal(t, testRunID.String(), record["run_id"])
			require.Contains(t, record, "duration_ms", "the steer boundary records its elapsed time")
			require.GreaterOrEqual(t, record["duration_ms"].(float64), float64(0))
			if tc.wantCode != "" {
				require.Equal(t, tc.wantCode, record["error_code"])
			}
			require.NotContains(t, logs.String(), "bảng giá", "the steer text is content: never logged")
		})
	}
}
