package controller_test

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	testRequestID = "req_controller-test"
	submitBody    = `{"id":"6f5cb07e-0000-4000-8000-000000000006","agentId":"4d3a9e5c-0000-4000-8000-000000000004",` +
		`"trigger":"submit-message","message":{"id":"u1","role":"user","parts":[{"type":"text","text":"Xin chào"}]}}`
	testMaxBody = 1 << 20
	// The trickled request promises declaredBodyBytes but sends only sentBodyBytes of them.
	declaredBodyBytes = 1000
	sentBodyBytes     = 20
)

var testRunID = uuid.MustParse("7a6dc18f-0000-4000-8000-000000000007")

type fakeChat struct {
	beginErr  error
	events    []model.Event
	begun     model.ChatRequest
	stopped   uuid.UUID
	stopErr   error
	stopState convmodel.RunStatus
	followed  bool
	// followDelay holds Follow open before it relays, standing in for a run that outlives the body-read deadline.
	followDelay time.Duration
}

func (f *fakeChat) Begin(_ context.Context, req model.ChatRequest) (model.StartedRun, error) {
	f.begun = req
	return model.StartedRun{RunID: testRunID, AssistantMessageID: "a-1", DeadlineAt: time.Now().Add(time.Minute)}, f.beginErr
}

func (f *fakeChat) Follow(_ context.Context, _ model.StartedRun, emit func(model.Event) error) {
	f.followed = true
	time.Sleep(f.followDelay)
	for _, event := range f.events {
		if emit(event) != nil {
			return
		}
	}
}

func (f *fakeChat) Stop(_ context.Context, runID uuid.UUID) (convmodel.RunStatus, error) {
	f.stopped = runID
	return f.stopState, f.stopErr
}

func testHTTPConfig() config.HTTPConfig {
	return config.HTTPConfig{
		MaxBodyBytes: testMaxBody, RequestTimeout: time.Minute,
		EventStreamHeartbeat: time.Second, EventStreamWriteTimeout: time.Second,
	}
}

func newServer(t *testing.T, chat *fakeChat) *httptest.Server {
	t.Helper()
	return newServerWithConfig(t, chat, testHTTPConfig())
}

func newServerWithConfig(t *testing.T, chat *fakeChat, cfg config.HTTPConfig) *httptest.Server {
	t.Helper()
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authmiddleware.WithUser(c.Request.Context(), authmodel.User{ID: uuid.MustParse("5e4baf6d-0000-4000-8000-000000000005")}))
		c.Next()
	})
	ctrl := controller.NewChatController(chat, cfg, cfg.MaxBodyBytes)
	router.POST("/orgs/:orgId/chat", ctrl.HandleChat)
	router.POST("/orgs/:orgId/runs/:runId/stop", ctrl.HandleStopRun)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func post(t *testing.T, url, body, language string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-Id", testRequestID)
	if language != "" {
		req.Header.Set("Accept-Language", language)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func readAll(t *testing.T, res *http.Response) string {
	t.Helper()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return string(body)
}

func TestHandleChat_ABadBodyIsAJSONErrorAndStartsNothing(t *testing.T) {
	chat := &fakeChat{}
	server := newServer(t, chat)

	res := post(t, server.URL+"/orgs/o/chat", `{"id":"not-a-uuid"}`, "")
	defer res.Body.Close()

	require.Equal(t, http.StatusBadRequest, res.StatusCode)
	require.Contains(t, res.Header.Get("Content-Type"), "application/json")
	require.Empty(t, res.Header.Get("x-vercel-ai-ui-message-stream"))
	require.Equal(t, uuid.Nil, chat.begun.ConversationID)
}

func TestHandleChat_APreRunFailureIsJSONWithItsCatalogStatus(t *testing.T) {
	chat := &fakeChat{beginErr: errors.ErrRunAlreadyActive}
	server := newServer(t, chat)

	res := post(t, server.URL+"/orgs/o/chat", submitBody, "")
	defer res.Body.Close()

	require.Equal(t, http.StatusConflict, res.StatusCode)
	require.Contains(t, res.Header.Get("Content-Type"), "application/json")
	require.Contains(t, readAll(t, res), "RUN_ALREADY_ACTIVE")
	require.False(t, chat.followed, "no stream exists for a run that never began")
}

func TestHandleChat_TheRequestCarriesTheUserAndTheLanguage(t *testing.T) {
	chat := &fakeChat{events: []model.Event{model.Finish{}}}
	server := newServer(t, chat)

	res := post(t, server.URL+"/orgs/o/chat", submitBody, "en-US,en;q=0.9")
	defer res.Body.Close()
	_ = readAll(t, res)

	require.Equal(t, errors.LangEN, chat.begun.Lang)
	require.Equal(t, uuid.MustParse("5e4baf6d-0000-4000-8000-000000000005"), chat.begun.UserID)
	require.Equal(t, "Xin chào", chat.begun.Message.Text)
}

func TestHandleChat_StreamsFramesThenDoneWithTheRequestIDOnErrors(t *testing.T) {
	chat := &fakeChat{events: []model.Event{
		model.Start{MessageID: "a-1", RunID: testRunID},
		model.TextStart{ID: "t1"},
		model.Error{Code: "RUN_INTERRUPTED", Message: "m"},
	}}
	server := newServer(t, chat)

	res := post(t, server.URL+"/orgs/o/chat", submitBody, "")
	defer res.Body.Close()
	body := readAll(t, res)

	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "v1", res.Header.Get("x-vercel-ai-ui-message-stream"))
	require.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
	require.Equal(t, testRequestID, res.Header.Get("X-Request-Id"))
	require.Contains(t, res.Header.Get("Cache-Control"), "no-transform")
	require.Contains(t, body, `data: {"type":"start"`)
	require.Contains(t, body, `"errorText":"RUN_INTERRUPTED","requestId":"`+testRequestID+`"`)
	require.True(t, strings.HasSuffix(body, "data: [DONE]\n\n"), body)
}

func TestHandleStopRun_AcceptsAndReportsTheRowStatus(t *testing.T) {
	chat := &fakeChat{stopState: convmodel.RunStatusRunning}
	server := newServer(t, chat)

	res := post(t, server.URL+"/orgs/o/runs/"+testRunID.String()+"/stop", "", "")
	defer res.Body.Close()

	require.Equal(t, http.StatusAccepted, res.StatusCode)
	require.Equal(t, testRunID, chat.stopped)
	require.JSONEq(t, `{"data":{"runId":"`+testRunID.String()+`","status":"running"},"meta":{"requestId":"`+testRequestID+`"}}`, readAll(t, res))
}

func TestHandleStopRun_ARunTheCallerCannotSeeIsNotFound(t *testing.T) {
	chat := &fakeChat{stopErr: errors.ErrNotFound}
	server := newServer(t, chat)

	res := post(t, server.URL+"/orgs/o/runs/"+testRunID.String()+"/stop", "", "")
	defer res.Body.Close()

	require.Equal(t, http.StatusNotFound, res.StatusCode)
}

func TestHandleStopRun_AMalformedRunIDIsNotFoundWithoutTouchingTheService(t *testing.T) {
	chat := &fakeChat{}
	server := newServer(t, chat)

	res := post(t, server.URL+"/orgs/o/runs/not-a-uuid/stop", "", "")
	defer res.Body.Close()

	require.Equal(t, http.StatusNotFound, res.StatusCode)
	require.Equal(t, uuid.Nil, chat.stopped)
}

func TestHandleChat_AFailedStreamOpenIsAJSONErrorWithoutTheStreamHeaderAndStopsTheRun(t *testing.T) {
	chat := &fakeChat{}
	cfg := testHTTPConfig()
	cfg.EventStreamWriteTimeout = 0 // NewEventStream refuses to open a stream with no write bound
	server := newServerWithConfig(t, chat, cfg)

	res := post(t, server.URL+"/orgs/o/chat", submitBody, "")
	defer res.Body.Close()

	require.Equal(t, http.StatusInternalServerError, res.StatusCode)
	require.Contains(t, res.Header.Get("Content-Type"), "application/json")
	require.Empty(t, res.Header.Get("x-vercel-ai-ui-message-stream"))
	require.Equal(t, testRunID, chat.stopped, "a run nobody can read is stopped")
	require.False(t, chat.followed)
}

// trickle sends a request head promising more body than it ever delivers, then goes quiet.
func trickle(t *testing.T, server *httptest.Server) *http.Response {
	t.Helper()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	head := "POST /orgs/o/chat HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nX-Request-Id: " + testRequestID +
		"\r\nContent-Length: " + strconv.Itoa(declaredBodyBytes) + "\r\n\r\n" + submitBody[:sentBodyBytes]
	_, err = conn.Write([]byte(head))
	require.NoError(t, err)
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestHandleChat_ABodyTrickledPastTheReadDeadlineIsAJSONErrorAndStartsNothing(t *testing.T) {
	chat := &fakeChat{}
	cfg := testHTTPConfig()
	cfg.RequestTimeout = 150 * time.Millisecond
	server := newServerWithConfig(t, chat, cfg)

	started := time.Now()
	res := trickle(t, server)
	defer res.Body.Close()

	require.Less(t, time.Since(started), 3*time.Second, "the read deadline, not the client, ended the request")
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
	require.Contains(t, res.Header.Get("Content-Type"), "application/json")
	require.Contains(t, readAll(t, res), "VALIDATION_FAILED")
	require.Empty(t, res.Header.Get("x-vercel-ai-ui-message-stream"))
	require.Equal(t, uuid.Nil, chat.begun.ConversationID)
	require.False(t, chat.followed)
}

func TestHandleChat_TheReadDeadlineEndsWithTheBodySoAStreamOutlivesIt(t *testing.T) {
	chat := &fakeChat{events: []model.Event{model.Finish{}}, followDelay: 400 * time.Millisecond}
	cfg := testHTTPConfig()
	cfg.RequestTimeout = 150 * time.Millisecond
	server := newServerWithConfig(t, chat, cfg)

	// Two requests on one keep-alive connection: a deadline left on it would fail the second read.
	for range 2 {
		res := post(t, server.URL+"/orgs/o/chat", submitBody, "")
		body := readAll(t, res)
		require.NoError(t, res.Body.Close())

		require.Equal(t, http.StatusOK, res.StatusCode)
		require.Contains(t, body, `data: {"type":"finish"`)
		require.True(t, strings.HasSuffix(body, "data: [DONE]\n\n"), body)
	}
}
