package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
)

const (
	logSteerRequested = "chat steer requested"
	logSteerApplied   = "chat steer applied"
	steerText         = "chỉ cần bảng giá"
)

// steerKeyFor is the Redis list of a run's waiting steer texts (control.Bus keys carry the run id; PW-2b6).
func steerKeyFor(runID uuid.UUID) string { return "steer:" + runID.String() }

// beginRunningRun starts a run the way the chat endpoint does but leaves it unclaimed: it is `running` and its job
// waits for a worker.
func beginRunningRun(t *testing.T, f *chatHTTPFixture) (convmodel.Run, string) {
	t.Helper()
	run, outboxID, err := f.store.BeginRun(f.ctx, submitInput(f.conv, f.agent, "u-"+uuid.NewString(), "Giá gói Pro?", "a-"+uuid.NewString()))
	require.NoError(t, err)
	return run, outboxID
}

type steerAnswer struct {
	status  int
	code    string
	message string
}

// steerAnswer posts one steer and reads the error answer (zero code when it was accepted); the body is closed here.
func (f *chatHTTPFixture) steerAnswer(t *testing.T, runID, text string, headers ...string) steerAnswer {
	t.Helper()
	res := f.steer(t, runID, text, headers...)
	defer res.Body.Close()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(readBody(t, res)), &body))
	return steerAnswer{status: res.StatusCode, code: body.Error.Code, message: body.Error.Message}
}

func TestSteer_RunningRunAcceptsText(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	run, _ := beginRunningRun(t, f)

	res := f.steer(t, run.ID.String(), "  "+steerText+" ")
	defer res.Body.Close()

	require.Equal(t, http.StatusAccepted, res.StatusCode)
	require.JSONEq(t, `true`, jsonField(t, readBody(t, res), "data", "queued"))
	require.Equal(t, []string{steerText}, f.redis.LRange(context.Background(), steerKeyFor(run.ID), 0, -1).Val(), "trimmed, one list entry")
	ttl := f.redis.PTTL(context.Background(), steerKeyFor(run.ID)).Val()
	require.Greater(t, ttl, time.Duration(0), "the key expires with the run")
	require.LessOrEqual(t, ttl, f.cfg.RunDeadline+f.cfg.FinishTimeout+time.Minute)
	logged := f.logs.find(t, logSteerRequested)
	require.Len(t, logged, 1)
	require.Equal(t, run.ID.String(), logged[0]["run_id"])
	require.NotContains(t, logged[0], "text", "the text is content and is not logged")
}

func jsonField(t *testing.T, payload string, keys ...string) string {
	t.Helper()
	var node any
	require.NoError(t, json.Unmarshal([]byte(payload), &node))
	for _, key := range keys {
		object, ok := node.(map[string]any)
		require.True(t, ok, "%s in %s", key, payload)
		node = object[key]
	}
	raw, err := json.Marshal(node)
	require.NoError(t, err)
	return string(raw)
}

// Review Focus #4 (plan): the cap is in Redis, so a sixth text is refused whichever replica takes it.
func TestSteer_TheSixthTextIsRefusedWithTheCatalogError(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	run, _ := beginRunningRun(t, f)

	for i := 0; i < chatSteerMaxPending; i++ {
		res := f.steer(t, run.ID.String(), strings.Repeat("x", i+1))
		require.Equal(t, http.StatusAccepted, res.StatusCode)
		_ = res.Body.Close()
	}
	refused := f.steerAnswer(t, run.ID.String(), "quá nhiều")

	require.Equal(t, steerAnswer{status: http.StatusTooManyRequests, code: "STEER_QUEUE_FULL", message: refused.message}, refused)
	require.EqualValues(t, chatSteerMaxPending, f.redis.LLen(context.Background(), steerKeyFor(run.ID)).Val())
}

func TestSteer_BadInputIsRefusedBeforeAnythingIsQueued(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	run, _ := beginRunningRun(t, f)

	for name, tc := range map[string]struct {
		text   string
		status int
		code   string
	}{
		"empty":      {"", http.StatusBadRequest, "VALIDATION_FAILED"},
		"whitespace": {"  \n ", http.StatusBadRequest, "VALIDATION_FAILED"},
		"too long":   {strings.Repeat("ế", chatSteerMaxRunes+1), http.StatusBadRequest, "VALIDATION_FAILED"},
	} {
		answer := f.steerAnswer(t, run.ID.String(), tc.text)
		require.Equal(t, tc.status, answer.status, name)
		require.Equal(t, tc.code, answer.code, name)
	}
	malformed := f.steerAnswer(t, "not-a-uuid", "x")
	require.Equal(t, http.StatusNotFound, malformed.status, "a malformed run id answers as on the stop route")
	require.Zero(t, f.redis.LLen(context.Background(), steerKeyFor(run.ID)).Val())
}

// Plan Review Focus #4.
func TestSteer_FinishedRunIsNotActive(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	run, _ := beginRunningRun(t, f)
	flipped, err := f.store.FailRun(f.ctx, run.ID, "RUN_INTERRUPTED", false)
	require.NoError(t, err)
	require.True(t, flipped)

	answer := f.steerAnswer(t, run.ID.String(), "muộn")

	require.Equal(t, http.StatusConflict, answer.status)
	require.Equal(t, "RUN_NOT_ACTIVE", answer.code)
	require.Zero(t, f.redis.LLen(context.Background(), steerKeyFor(run.ID)).Val())
}

// Index Review Focus #1 and Q8: another org's (or user's) run answers exactly like a missing or a finished one, and
// nothing reaches Redis under any key.
func TestSteer_OtherOrgRunIsNotFound(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	seedReadyOrg(t, f.pool, otherOrgID)
	stranger := seedUser(t, f.pool, "steer-stranger@test.local")
	finished, _ := beginRunningRun(t, f)
	flipped, err := f.store.FailRun(f.ctx, finished.ID, "RUN_INTERRUPTED", false)
	require.NoError(t, err)
	require.True(t, flipped)
	running, _ := beginRunningRun(t, f)

	missing := f.steerAnswer(t, uuid.NewString(), "xâm nhập")
	done := f.steerAnswer(t, finished.ID.String(), "xâm nhập")
	otherOrg := f.steerAnswer(t, running.ID.String(), "xâm nhập", headerTestOrg, otherOrgID)
	otherUser := f.steerAnswer(t, running.ID.String(), "xâm nhập", headerTestUser, stranger.String())

	require.Equal(t, http.StatusConflict, missing.status)
	require.Equal(t, "RUN_NOT_ACTIVE", missing.code)
	require.Equal(t, missing, done, "a finished run answers like a missing one")
	require.Equal(t, missing, otherOrg, "another org's running run answers like a missing one")
	require.Equal(t, missing, otherUser, "another user's running run answers like a missing one")
	keys, err := f.redis.Keys(context.Background(), "steer:*").Result()
	require.NoError(t, err)
	require.Empty(t, keys, "nothing was queued under any key")
}

// A steer sent while the job still waited for a worker is not lost: the worker finds it when it subscribes and
// the first model step carries it (subscribe-then-check, PW-2b6).
func TestSteer_APushBeforeTheWorkerClaimsReachesTheFirstStep(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	run, outboxID := beginRunningRun(t, f)
	res := f.steer(t, run.ID.String(), steerText)
	require.Equal(t, http.StatusAccepted, res.StatusCode)
	_ = res.Body.Close()
	f.llm.Push(genkitxtest.Turn{Text: "Bảng giá."})

	f.startWorker(t)
	relay := &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)}
	require.NoError(t, relay.PublishOne(context.Background(), outboxID))

	f.waitForRunStatuses(t, "completed")
	requests := answerRequests(t, f.llm.Requests())
	require.Len(t, requests, 1)
	require.Equal(t, steerText, lastUserTextOf(t, requests[0]))
	_, parts := f.assistantMessage(t)
	require.Contains(t, parts, `"data-steer"`)
	require.Zero(t, f.redis.LLen(context.Background(), steerKeyFor(run.ID)).Val(), "drained")
}

// titlePromptStart opens the chat.fast title request the run makes after a completed first turn (2b-8).
const titlePromptStart = "Đặt một tiêu đề"

// answerRequests drops the title request, so a test counts only the answering model steps.
func answerRequests(t *testing.T, requests []genkitxtest.Request) []genkitxtest.Request {
	t.Helper()
	var out []genkitxtest.Request
	for _, request := range requests {
		if !strings.HasPrefix(lastUserTextOf(t, request), titlePromptStart) {
			out = append(out, request)
		}
	}
	return out
}

func lastUserTextOf(t *testing.T, request genkitxtest.Request) string {
	t.Helper()
	var last string
	for _, m := range request.Body["messages"].([]any) {
		message := m.(map[string]any)
		if message["role"] != "user" {
			continue
		}
		parts, _ := message["content"].([]any)
		for _, p := range parts {
			if part, ok := p.(map[string]any); ok && part["type"] == "text" {
				last, _ = part["text"].(string)
			}
		}
	}
	require.NotEmpty(t, last)
	return last
}

// The whole path in one process pair: a real run is inside kb_search when the steer arrives over HTTP; the worker
// drains it into the next model step, the stream shows data-steer, and the stored answer keeps it.
func TestSteer_ARunningRunTakesTheSteerIntoItsNextStep(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	toolStarted, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	search := ragxJSON(http.StatusOK, ragxSearchBody)
	f.ragx.setResponder(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(toolStarted) })
		select {
		case <-release:
			search(w, r)
		case <-r.Context().Done():
		}
	})
	f.llm.Push(searchTurn(), genkitxtest.Turn{Text: "Bảng giá: 500k [1]."})

	res := f.chat(context.Background(), t, f.submitBody(f.conv, chatQuestion), "X-Request-Id", clientRequestID)
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	start, _ := sseUntil(t, reader, "start")
	runID := jsonPath(t, start, "messageMetadata", "runId")
	select {
	case <-toolStarted:
	case <-time.After(testSignalWait):
		t.Fatal("the tool never started")
	}

	accepted := f.steer(t, runID, steerText, "X-Request-Id", "req_steer-http-1")
	require.Equal(t, http.StatusAccepted, accepted.StatusCode)
	_ = accepted.Body.Close()
	require.EqualValues(t, 1, f.redis.LLen(context.Background(), "steer:"+runID).Val(), "queued while the tool runs")
	close(release)

	done, seen := sseUntil(t, reader, doneFrame)
	require.Equal(t, doneFrame, done)
	var steerChunk string
	for _, payload := range seen {
		if sseType(payload) == "data-steer" {
			steerChunk = payload
		}
	}
	require.NotEmpty(t, steerChunk, "the stream shows the steer: %v", seen)
	require.Equal(t, steerText, jsonPath(t, steerChunk, "data", "text"))
	require.Equal(t, "finish", sseType(seen[len(seen)-2]))
	f.waitForRunStatuses(t, "completed")

	requests := answerRequests(t, f.llm.Requests())
	require.Len(t, requests, 2, "the steer adds no model call of its own")
	require.Equal(t, chatQuestion, lastUserTextOf(t, requests[0]))
	require.Equal(t, steerText, lastUserTextOf(t, requests[1]), "the second model step ends with the steer as a user turn")
	_, parts := f.assistantMessage(t)
	require.Contains(t, parts, `"data-steer"`)
	require.Contains(t, parts, "Bảng giá: 500k [1].")
	require.Zero(t, f.redis.LLen(context.Background(), "steer:"+runID).Val(), "drained once")
	applied := f.logs.find(t, logSteerApplied)
	require.Len(t, applied, 1)
	require.Equal(t, runID, applied[0]["run_id"])
	require.Equal(t, clientRequestID, applied[0]["request_id"], "the worker's line carries the run's request id")
	logged := f.logs.find(t, logSteerRequested)
	require.Len(t, logged, 1)
	require.Equal(t, "req_steer-http-1", logged[0]["request_id"], "the steer has its own request id and joins the trail by run_id")
	require.Equal(t, runID, logged[0]["run_id"])
}

// Steer rides the control subscription: one Redis subscriber per run covers both Stop and Steer.
func TestSteer_TheWorkerHoldsOneSubscriptionPerRun(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	release := make(chan struct{})
	f.ragx.setResponder(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
			ragxJSON(http.StatusOK, ragxSearchBody)(w, r)
		case <-r.Context().Done():
		}
	})
	f.llm.Push(searchTurn(), genkitxtest.Turn{Text: "Xong."})
	res := f.chat(context.Background(), t, f.submitBody(f.conv, chatQuestion))
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	start, _ := sseUntil(t, reader, "start")
	runID := uuid.MustParse(jsonPath(t, start, "messageMetadata", "runId"))
	_, _ = sseUntil(t, reader, "tool-input-available")

	channel := "run-control:" + runID.String() // the control channel Stop and Steer share
	counts, err := f.redis.PubSubNumSub(context.Background(), channel).Result()
	require.NoError(t, err)
	require.EqualValues(t, 1, counts[channel])
	close(release)
	done, _ := sseUntil(t, reader, doneFrame)
	require.Equal(t, doneFrame, done)
}

// A parked run listens to nobody: a steer on it is 409 RUN_NOT_ACTIVE (R5, the store's ActiveRun is unchanged), and
// nothing is queued.
func TestSteer_ParkedRunAnswersRunNotActiveOverHTTP(t *testing.T) {
	f := newApprovalFixture(t)
	f.parkTheRun(t)
	runID := f.parkedRunID(t)

	answer := f.steerAnswer(t, runID.String(), "thêm chi tiết")

	require.Equal(t, http.StatusConflict, answer.status)
	require.Equal(t, "RUN_NOT_ACTIVE", answer.code)
	require.Zero(t, f.redis.LLen(context.Background(), steerKeyFor(runID)).Val())
	require.Equal(t, []string{"awaiting_approval"}, f.runStatuses(t), "a refused steer leaves the parked run parked")
}
