package client_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/util"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/client"
)

const (
	testCSRF    = "csrf-token-1"
	testOrg     = "0c2d4f6a-0000-4000-8000-000000000001"
	testAgent   = "7e1f0a2b-0000-4000-8000-000000000002"
	goldenRunID = "11111111-2222-4333-8444-555555555555"
)

type fakeCore struct {
	t          *testing.T
	chatStatus int
	chatBody   []byte
	chatRaw    map[string]any
	loginCount int
}

func (f *fakeCore) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/v1/auth/login":
		f.loginCount++
		http.SetCookie(w, &http.Cookie{Name: authutil.SessionCookie, Value: "session-1", Path: "/"})
		_, _ = io.WriteString(w, `{"data":{"user":{"id":"u"},"csrfToken":"`+testCSRF+`"},"meta":{}}`)
	case "/api/v1/orgs/" + testOrg + "/chat":
		f.chat(w, r)
	case "/api/v1/orgs/" + testOrg + "/runs/" + goldenRunID + "/inspector":
		_, _ = io.WriteString(w, `{"data":{"run":{"id":"`+goldenRunID+`","route":"kb"},"steps":[{"kind":"router","detail":{"route":"kb","confidence":0.83}}]},"meta":{}}`)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeCore) chat(w http.ResponseWriter, r *http.Request) {
	require.Equal(f.t, testCSRF, r.Header.Get(authutil.CSRFHeader), "unsafe methods carry the CSRF header")
	_, err := r.Cookie(authutil.SessionCookie)
	require.NoError(f.t, err, "the session cookie travels with the request")
	require.NoError(f.t, json.NewDecoder(r.Body).Decode(&f.chatRaw))
	if f.chatStatus != 0 {
		w.WriteHeader(f.chatStatus)
	}
	_, _ = w.Write(f.chatBody)
}

func newClient(t *testing.T, core *fakeCore) *client.ChatClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(core.serve))
	t.Cleanup(server.Close)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	return client.NewChatClient(server.URL, &http.Client{Jar: jar})
}

func TestChatClient_LogsInOnceAndAsksWithTheSessionAndCSRF(t *testing.T) {
	body, err := os.ReadFile("../../chat/uistream/testdata/kb-run.sse")
	require.NoError(t, err)
	core := &fakeCore{t: t, chatBody: body}
	c := newClient(t, core)
	require.NoError(t, c.Login(context.Background(), "eval@example.com", "secret"))

	conversation := uuid.New()
	turn, err := c.Ask(context.Background(), testOrg, testAgent, conversation, "Hoàn tiền trong bao lâu?")
	require.NoError(t, err)
	require.Equal(t, "Khách được hoàn tiền trong 7 ngày [1].", turn.Answer)
	require.Equal(t, "kb", turn.Route, "route and confidence come from the Run Inspector")
	require.InDelta(t, 0.83, turn.Confidence, 1e-9)
	require.Positive(t, turn.DurationMs+1)

	require.Equal(t, conversation.String(), core.chatRaw["id"], "a fresh conversation id per item")
	require.Equal(t, testAgent, core.chatRaw["agentId"])
	require.Equal(t, "submit-message", core.chatRaw["trigger"])
	message := core.chatRaw["message"].(map[string]any)
	require.Equal(t, "user", message["role"])
	require.Equal(t, "Hoàn tiền trong bao lâu?", message["parts"].([]any)[0].(map[string]any)["text"])
	require.Equal(t, 1, core.loginCount)
}

func TestChatClient_ABudgetRefusalBeforeTheStreamIsTheBudgetError(t *testing.T) {
	core := &fakeCore{t: t, chatStatus: http.StatusPaymentRequired,
		chatBody: []byte(`{"error":{"code":"BUDGET_DAILY_EXCEEDED","message":"x","details":{"spentUsd":5}}}`)}
	c := newClient(t, core)
	require.NoError(t, c.Login(context.Background(), "e", "p"))
	_, err := c.Ask(context.Background(), testOrg, testAgent, uuid.New(), "q")
	require.ErrorIs(t, err, errors.ErrBudgetDailyExceeded, "a server-side cap ends the loop like the client-side gate")
}

func TestChatClient_AnyOtherFailureNamesTheCodeAndNeverTheBody(t *testing.T) {
	core := &fakeCore{t: t, chatStatus: http.StatusNotFound, chatBody: []byte(`{"error":{"code":"NOT_FOUND","message":"secret detail"}}`)}
	c := newClient(t, core)
	require.NoError(t, c.Login(context.Background(), "e", "p"))
	_, err := c.Ask(context.Background(), testOrg, testAgent, uuid.New(), "q")
	require.ErrorIs(t, err, errors.ErrNotFound)
}

func TestChatClient_ALoginFailureIsAnErrorThatNeverPrintsTheCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"code":"INVALID_CREDENTIALS","message":"no"}}`)
	}))
	t.Cleanup(server.Close)
	c := client.NewChatClient(server.URL, &http.Client{})
	err := c.Login(context.Background(), "eval@example.com", "hunter2-password")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "hunter2-password")
}
