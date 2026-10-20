package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

const (
	doneFrame        = "[DONE]"
	clientRequestID  = "req_chat-http-client-id"
	otherOrgID       = "org-other"
	queuedLongEnough = 30 * time.Second
)

func readBody(t *testing.T, res *http.Response) string {
	t.Helper()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return string(body)
}

func TestChatHTTP_StreamsAKBRunAndStoresIt(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	f.ragx.setResponder(ragxJSON(http.StatusOK, ragxSearchBody))
	f.llm.Push(searchTurn(), genkitxtest.Turn{Text: "Hoàn tiền trong 7 ngày [1].", InputTokens: 50, OutputTokens: 9})

	res := f.chat(context.Background(), t, f.submitBody(f.conv, chatQuestion), "X-Request-Id", clientRequestID)
	defer res.Body.Close()

	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "v1", res.Header.Get("x-vercel-ai-ui-message-stream"))
	require.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
	require.Equal(t, clientRequestID, res.Header.Get("X-Request-Id"))
	done, seen := sseUntil(t, bufio.NewReader(res.Body), doneFrame)
	require.Equal(t, doneFrame, done)
	types := map[string]bool{}
	for _, payload := range seen {
		types[sseType(payload)] = true
	}
	for _, want := range []string{"start", "tool-input-available", "tool-output-available", "source-document", "text-delta", "data-usage", "finish"} {
		require.True(t, types[want], want)
	}
	f.waitForRunStatuses(t, "completed")
	_, parts := f.assistantMessage(t)
	require.Contains(t, parts, `"source-document"`)
	require.Contains(t, parts, "Hoàn tiền trong 7 ngày [1].")

	// One request id from the browser's request to the ragx call and the run row (amendment W9).
	call := f.ragx.calls()[0]
	require.Equal(t, "/v1/tools/kb_search", call.path)
	require.Equal(t, "tool:kb_search", call.claims["scp"])
	require.Equal(t, testOrgID, call.claims["oid"])
	require.Equal(t, clientRequestID, call.claims["rid"])
	var storedRequestID string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT request_id FROM runs WHERE conversation_id = $1`, f.conv).Scan(&storedRequestID))
	require.Equal(t, clientRequestID, storedRequestID)
}

// A new conversation is created by its first message, bound to the request's Agent.
func TestChatHTTP_ANewConversationIsCreatedByItsFirstMessage(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	f.llm.Push(genkitxtest.Turn{Text: "Xin chào."})
	fresh := uuid.New()

	res := f.chat(context.Background(), t, f.submitBody(fresh, "Chào"))
	defer res.Body.Close()
	done, _ := sseUntil(t, bufio.NewReader(res.Body), doneFrame)

	require.Equal(t, doneFrame, done)
	require.Equal(t, 1, countRows(t, f.pool, `SELECT count(*) FROM conversations WHERE id = $1 AND agent_id = $2 AND user_id = $3`, fresh, f.agent, f.user))
	require.Equal(t, 2, countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, fresh))
}

func TestChatHTTP_FailedBeginRunLeavesNoNewConversationAndKeepsAnExistingOne(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	_, err := f.pool.Exec(context.Background(), `CREATE FUNCTION chat_reject_run() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'forced BeginRun failure'; END $$`)
	require.NoError(t, err)
	_, err = f.pool.Exec(context.Background(), `CREATE TRIGGER chat_reject_run BEFORE INSERT ON runs
		FOR EACH ROW EXECUTE FUNCTION chat_reject_run()`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS chat_reject_run ON runs`)
		_, _ = f.pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS chat_reject_run()`)
	})

	fresh := uuid.New()
	var originalUpdatedAt time.Time
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT updated_at FROM conversations WHERE id = $1`, f.conv).Scan(&originalUpdatedAt))
	for _, conversationID := range []uuid.UUID{fresh, f.conv} {
		res := f.chat(context.Background(), t, f.submitBody(conversationID, "x"))
		require.Equal(t, http.StatusInternalServerError, res.StatusCode)
		_ = res.Body.Close()
	}
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM conversations WHERE id = $1`, fresh), "a failed run must roll back the new conversation")
	require.Equal(t, 1, countRows(t, f.pool, `SELECT count(*) FROM conversations WHERE id = $1`, f.conv), "an existing conversation remains")
	var updatedAt time.Time
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT updated_at FROM conversations WHERE id = $1`, f.conv).Scan(&updatedAt))
	require.Equal(t, originalUpdatedAt, updatedAt, "a failed run must not touch the existing conversation")
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id IN ($1, $2)`, fresh, f.conv))
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM runs WHERE conversation_id IN ($1, $2)`, fresh, f.conv))
}

// Index Review Focus #3: the browser's Stop aborts the fetch while kb_search runs.
func TestChatHTTP_StopDuringToolSavesPartialAndCancels(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	f.ragx.setResponder(slowly(queuedLongEnough, ragxJSON(http.StatusOK, ragxSearchBody)))
	f.llm.Push(searchTurn())
	ctx, cancel := context.WithCancel(context.Background())

	res := f.chat(ctx, t, f.submitBody(f.conv, "x"))
	_, _ = sseUntil(t, bufio.NewReader(res.Body), "tool-input-available")
	cancel() // the AI SDK's stop() aborts the fetch
	_ = res.Body.Close()

	f.waitForRunStatuses(t, "cancelled")
	_, parts := f.assistantMessage(t)
	require.Contains(t, parts, `"dynamic-tool"`)
	require.Contains(t, parts, `"output-error"`, "the open tool station is closed, never left running")
}

// The stop endpoint is the explicit Stop: the open stream ends as a normal finish, not as an error.
func TestChatHTTP_TheStopEndpointCancelsARunAndEndsItsStreamWithFinish(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	f.ragx.setResponder(slowly(queuedLongEnough, ragxJSON(http.StatusOK, ragxSearchBody)))
	f.llm.Push(searchTurn())
	res := f.chat(context.Background(), t, f.submitBody(f.conv, "x"))
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	start, _ := sseUntil(t, reader, "start")
	runID := jsonPath(t, start, "messageMetadata", "runId")
	_, _ = sseUntil(t, reader, "tool-input-available")

	stopped := f.stop(t, runID)
	defer stopped.Body.Close()

	require.Equal(t, http.StatusAccepted, stopped.StatusCode)
	require.Contains(t, readBody(t, stopped), `"runId":"`+runID+`"`)
	done, seen := sseUntil(t, reader, doneFrame)
	require.Equal(t, doneFrame, done)
	require.Equal(t, "finish", sseType(seen[len(seen)-2]), "a Stop is not an error: %v", seen)
	for _, payload := range seen {
		require.NotEqual(t, "error", sseType(payload), payload)
	}
	f.waitForRunStatuses(t, "cancelled")

	again := f.stop(t, runID)
	defer again.Body.Close()
	require.Equal(t, http.StatusAccepted, again.StatusCode, "stopping a finished run changes nothing")
	require.Contains(t, readBody(t, again), `"status":"cancelled"`)
}

func jsonPath(t *testing.T, payload string, keys ...string) string {
	t.Helper()
	var node any
	require.NoError(t, json.Unmarshal([]byte(payload), &node))
	for _, key := range keys {
		object, ok := node.(map[string]any)
		require.True(t, ok, "%s in %s", key, payload)
		node = object[key]
	}
	value, _ := node.(string)
	return value
}

func TestChatHTTP_StopIsScopedToTheRunsUserAndOrg(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	seedReadyOrg(t, f.pool, otherOrgID)
	stranger := seedUser(t, f.pool, "stranger@test.local")
	started, _, err := f.store.BeginRun(f.ctx, submitInput(f.conv, f.agent, "u-1", "Giá gói Pro?", "a-1"))
	require.NoError(t, err)

	otherUser := f.stop(t, started.ID.String(), headerTestUser, stranger.String())
	defer otherUser.Body.Close()
	otherOrg := f.stop(t, started.ID.String(), headerTestOrg, otherOrgID)
	defer otherOrg.Body.Close()
	unknown := f.stop(t, uuid.NewString())
	defer unknown.Body.Close()
	malformed := f.stop(t, "not-a-uuid")
	defer malformed.Body.Close()

	for name, res := range map[string]*http.Response{"another user": otherUser, "another org": otherOrg, "unknown run": unknown, "malformed id": malformed} {
		require.Equal(t, http.StatusNotFound, res.StatusCode, name)
	}
	exists, err := f.bus.IsStopped(context.Background(), started.ID)
	require.NoError(t, err)
	require.False(t, exists, "a refused stop never reaches the run")
}

// Index Review Focus #4.
func TestChatHTTP_SecondSendWhileRunningIsRejected(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	f.llm.Push(genkitxtest.Turn{Hold: queuedLongEnough, Text: "slow"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := f.chat(ctx, t, f.submitBody(f.conv, "một"))
	defer first.Body.Close()
	_, _ = sseUntil(t, bufio.NewReader(first.Body), "start")

	second := f.chat(context.Background(), t, f.submitBody(f.conv, "hai"))
	defer second.Body.Close()

	require.Equal(t, http.StatusConflict, second.StatusCode)
	require.Contains(t, second.Header.Get("Content-Type"), "application/json")
	require.Contains(t, readBody(t, second), "RUN_ALREADY_ACTIVE")
	require.Len(t, f.runStatuses(t), 1)
	require.Equal(t, 1, f.messageCount(t), "the rejected message is not stored")
}

// Plan Review Focus #5.
func TestChatHTTP_DeadlineFailsRunAndFreesConversation(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{mutate: func(c *config.ChatConfig) { c.RunDeadline = time.Second }})
	f.llm.Push(genkitxtest.Turn{Hold: 10 * time.Second, Text: "late"})

	res := f.chat(context.Background(), t, f.submitBody(f.conv, "chậm"), "X-Request-Id", clientRequestID)
	errorChunk, _ := sseUntil(t, bufio.NewReader(res.Body), "error")
	_ = res.Body.Close()

	require.Equal(t, "RUN_DEADLINE_EXCEEDED", sseField(t, errorChunk, "errorText"))
	require.Equal(t, clientRequestID, sseField(t, errorChunk, "requestId"), "W9: the failed run can be traced from the part")
	f.waitForRunStatuses(t, "failed")
	f.llm.Push(genkitxtest.Turn{Text: "Giờ thì được."})
	next := f.chat(context.Background(), t, f.submitBody(f.conv, "lại"))
	defer next.Body.Close()
	require.Equal(t, http.StatusOK, next.StatusCode)
	done, _ := sseUntil(t, bufio.NewReader(next.Body), doneFrame)
	require.Equal(t, doneFrame, done)
}

func TestChatHTTP_ARunThatFailsStreamsAnErrorPartWithTheRequestID(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	f.llm.Push(genkitxtest.Turn{Status: http.StatusBadRequest})

	res := f.chat(context.Background(), t, f.submitBody(f.conv, "x"), "X-Request-Id", clientRequestID)
	defer res.Body.Close()
	errorChunk, _ := sseUntil(t, bufio.NewReader(res.Body), "error")

	require.NotEmpty(t, errorChunk)
	require.NotEmpty(t, sseField(t, errorChunk, "errorText"))
	require.Equal(t, clientRequestID, sseField(t, errorChunk, "requestId"))
	f.waitForRunStatuses(t, "failed")
	finished := f.logs.find(t, logRunFinished)
	require.NotEmpty(t, finished)
	require.Equal(t, clientRequestID, finished[len(finished)-1]["request_id"], "the worker log carries the request's id")
}

// With no worker the run cannot start; when the window ends the relay tells the client the truth from the row.
func TestChatHTTP_AWorkerThatNeverAnswersEndsTheStreamWithRunInterrupted(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true, mutate: func(c *config.ChatConfig) {
		c.RunDeadline, c.FinishTimeout = 500*time.Millisecond, 500*time.Millisecond
	}})

	res := f.chat(context.Background(), t, f.submitBody(f.conv, "x"), "X-Request-Id", clientRequestID)
	defer res.Body.Close()
	errorChunk, seen := sseUntil(t, bufio.NewReader(res.Body), "error")

	require.Equal(t, "RUN_INTERRUPTED", sseField(t, errorChunk, "errorText"), "%v", seen)
	require.Equal(t, clientRequestID, sseField(t, errorChunk, "requestId"))
}

func TestChatHTTP_RegenerateReplacesTheLastAnswerUnderTheSameID(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	// The first run's chat.fast title call (2b-8) takes the second turn.
	f.llm.Push(genkitxtest.Turn{Text: "Lần một."}, genkitxtest.Turn{Text: "Tiêu đề"}, genkitxtest.Turn{Text: "Lần hai."})
	first := f.chat(context.Background(), t, f.submitBody(f.conv, "câu hỏi"))
	start, _ := sseUntil(t, bufio.NewReader(first.Body), "start")
	_, _ = io.Copy(io.Discard, first.Body)
	_ = first.Body.Close()
	f.waitForRunStatuses(t, "completed")
	messageID := sseField(t, start, "messageId")

	regenerate := f.chat(context.Background(), t, f.regenerateBody(messageID))
	done, _ := sseUntil(t, bufio.NewReader(regenerate.Body), doneFrame)
	_ = regenerate.Body.Close()

	require.Equal(t, doneFrame, done)
	f.waitForRunStatuses(t, "completed", "completed")
	require.Equal(t, 2, f.messageCount(t), "one user message, one (replaced) answer")
	id, parts := f.assistantMessage(t)
	require.Equal(t, messageID, id, "R6: the new answer takes the dropped answer's id")
	require.Contains(t, parts, "Lần hai.")
	require.NotContains(t, parts, "Lần một.")
}

// W7: a run stopped before it saved an answer leaves the user's message last; regenerate may name it.
func TestChatHTTP_RegenerateOnTheUserMessageOfAStoppedRun(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	f.llm.Push(genkitxtest.Turn{Hold: queuedLongEnough, Text: "never"})
	body := f.submitBody(f.conv, "câu hỏi")
	var sent struct {
		Message struct{ ID string } `json:"message"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &sent))
	ctx, cancel := context.WithCancel(context.Background())
	first := f.chat(ctx, t, body)
	_, _ = sseUntil(t, bufio.NewReader(first.Body), "start")
	cancel()
	_ = first.Body.Close()
	f.waitForRunStatuses(t, "cancelled")
	require.Equal(t, 1, f.messageCount(t), "nothing streamed, so no answer was saved")
	f.llm.Push(genkitxtest.Turn{Text: "Đây là câu trả lời."})

	regenerate := f.chat(context.Background(), t, f.regenerateBody(sent.Message.ID))
	defer regenerate.Body.Close()
	done, _ := sseUntil(t, bufio.NewReader(regenerate.Body), doneFrame)

	require.Equal(t, doneFrame, done)
	f.waitForRunStatuses(t, "cancelled", "completed")
	id, parts := f.assistantMessage(t)
	require.NotEqual(t, sent.Message.ID, id, "the answer gets an id of its own")
	require.Contains(t, parts, "Đây là câu trả lời.")
	require.Equal(t, 2, f.messageCount(t))
}

// Finding F2b4-1: a model the request names is checked before any row exists.
func TestChatHTTP_AModelThatCannotChatFailsBeforeAnyRowExists(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	embeddingOnly := f.models.chat
	embeddingOnly.Capabilities = []llmmodel.Capability{llmmodel.CapabilityChat}
	noTools, unknown := uuid.New(), uuid.New()
	f.models.byID[noTools] = embeddingOnly
	fresh := uuid.New()
	for name, tc := range map[string]struct {
		model  uuid.UUID
		status int
		code   string
	}{
		"a model without the tools capability": {noTools, http.StatusUnprocessableEntity, "LLM_MODEL_CAPABILITY_MISMATCH"},
		"an unknown model":                     {unknown, http.StatusNotFound, "LLM_MODEL_NOT_FOUND"},
	} {
		body := fmt.Sprintf(`{"id":%q,"agentId":%q,"modelId":%q,"trigger":"submit-message","message":{"id":"u-1","role":"user","parts":[{"type":"text","text":"x"}]}}`,
			fresh, f.agent, tc.model)

		res := f.chat(context.Background(), t, body)

		require.Equal(t, tc.status, res.StatusCode, name)
		require.Contains(t, res.Header.Get("Content-Type"), "application/json", name)
		var response struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		require.NoError(t, json.NewDecoder(res.Body).Decode(&response), name)
		require.Equal(t, tc.code, response.Error.Code, name)
		_ = res.Body.Close()
	}
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM runs WHERE conversation_id = $1`, fresh))
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, fresh))
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM conversations WHERE id = $1`, fresh), "no empty conversation is left behind")
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM outbox WHERE topic = 'chat.runs'`))
}

func TestChatHTTP_TheRequestedModelAndLocaleRideOnTheRun(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	chosen := uuid.New()
	other := f.models.chat
	other.ModelRef = "test/chosen"
	f.models.byID[chosen] = other
	f.llm.Push(genkitxtest.Turn{Text: "ok"})
	body := fmt.Sprintf(`{"id":%q,"modelId":%q,"trigger":"submit-message","message":{"id":"u-9","role":"user","parts":[{"type":"text","text":"x"}]}}`, f.conv, chosen)

	res := f.chat(context.Background(), t, body, "Accept-Language", "en-US,en;q=0.9")
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()

	f.waitForRunStatuses(t, "completed")
	var requested uuid.UUID
	var locale, modelRef string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT requested_model_id, locale, model_ref FROM runs WHERE conversation_id = $1`, f.conv).Scan(&requested, &locale, &modelRef))
	require.Equal(t, chosen, requested)
	require.Equal(t, "en", locale)
	require.Equal(t, "test/chosen", modelRef, "the worker ran the requested model")
}

// Plan Review Focus #1: no key, question or document text in the logs by default.
func TestChatHTTP_RunLogsHaveNoKeyOrContent(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{})
	f.ragx.setResponder(ragxJSON(http.StatusOK, ragxSearchBody))
	f.llm.Push(searchTurn(), genkitxtest.Turn{Text: "ok [1]"})

	res := f.chat(context.Background(), t, f.submitBody(f.conv, chatQuestion))
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()

	require.Eventually(t, func() bool { return len(f.logs.find(t, logRunFinished)) > 0 }, chatEventuallyFor, chatEventuallyGap)
	logs := f.logs.buf.String()
	require.Contains(t, logs, "llm.call")
	require.NotContains(t, logs, chatTestKey)
	require.NotContains(t, logs, chatQuestion)
	require.NotContains(t, logs, chatEvidenceText)
	require.Len(t, f.logs.find(t, "chat stream ended"), 1, "the API side logs the relay's end once")
}

func TestChatHTTP_BadBodiesAreJSONErrorsAndStartNothing(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	for name, body := range map[string]string{
		"not a uuid":          `{"id":"not-a-uuid"}`,
		"no conversation id":  `{"trigger":"submit-message","message":{"id":"u","role":"user","parts":[{"type":"text","text":"x"}]}}`,
		"unknown trigger":     fmt.Sprintf(`{"id":%q,"trigger":"nope"}`, f.conv),
		"an attachment":       fmt.Sprintf(`{"id":%q,"trigger":"submit-message","message":{"id":"u","role":"user","parts":[{"type":"file","url":"x","mediaType":"image/png"}]}}`, f.conv),
		"an empty message":    fmt.Sprintf(`{"id":%q,"trigger":"submit-message","message":{"id":"u","role":"user","parts":[{"type":"text","text":"  "}]}}`, f.conv),
		"regenerate, no id":   fmt.Sprintf(`{"id":%q,"trigger":"regenerate-message"}`, f.conv),
		"an unknown property": fmt.Sprintf(`{"id":%q,"trigger":"submit-message","surprise":1}`, f.conv),
	} {
		res := f.chat(context.Background(), t, body)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, name)
		require.Contains(t, res.Header.Get("Content-Type"), "application/json", name)
		require.NotEmpty(t, res.Header.Get("X-Request-Id"), name)
		_ = res.Body.Close()
	}
	require.Empty(t, f.runStatuses(t))
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM outbox WHERE topic = 'chat.runs'`))
}

func TestChatHTTP_AnotherUsersConversationIsNotFound(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: true})
	stranger := seedUser(t, f.pool, "stranger@test.local")

	res := f.chat(context.Background(), t, f.submitBody(f.conv, "x"), headerTestUser, stranger.String())
	defer res.Body.Close()

	require.Equal(t, http.StatusNotFound, res.StatusCode)
	require.Contains(t, readBody(t, res), "CONVERSATION_NOT_FOUND")
	require.Empty(t, f.runStatuses(t))
}
