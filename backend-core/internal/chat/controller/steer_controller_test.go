package controller_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

type fakeSteer struct {
	runID uuid.UUID
	text  string
	calls int
	err   error
}

func (f *fakeSteer) Steer(_ context.Context, runID uuid.UUID, text string) error {
	f.calls++
	f.runID, f.text = runID, text
	return f.err
}

func newSteerServer(t *testing.T, steer *fakeSteer, maxBody int64) *httptest.Server {
	t.Helper()
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authmiddleware.WithUser(c.Request.Context(), authmodel.User{ID: uuid.New()}))
		c.Next()
	})
	router.POST("/orgs/:orgId/runs/:runId/steer", controller.NewSteerController(steer, maxBody).HandleSteer)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func steerURL(server *httptest.Server, runID string) string {
	return server.URL + "/orgs/org-a/runs/" + runID + "/steer"
}

func TestHandleSteer_QueuedIs202WithTheQueuedFlag(t *testing.T) {
	steer := &fakeSteer{}
	server := newSteerServer(t, steer, testMaxBody)

	res := post(t, steerURL(server, testRunID.String()), `{"text":"chỉ cần bảng giá"}`, "")
	defer res.Body.Close()

	require.Equal(t, http.StatusAccepted, res.StatusCode)
	var envelope struct {
		Data struct {
			Queued bool `json:"queued"`
		} `json:"data"`
		Meta struct {
			RequestID string `json:"requestId"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal([]byte(readAll(t, res)), &envelope))
	require.True(t, envelope.Data.Queued)
	require.Equal(t, testRequestID, envelope.Meta.RequestID)
	require.Equal(t, testRunID, steer.runID)
	require.Equal(t, "chỉ cần bảng giá", steer.text)
}

func TestHandleSteer_CatalogErrorsKeepTheirStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"not active":  {errors.ErrRunNotActive, http.StatusConflict, "RUN_NOT_ACTIVE"},
		"queue full":  {errors.ErrSteerQueueFull, http.StatusTooManyRequests, "STEER_QUEUE_FULL"},
		"empty text":  {errors.FieldError("text", errors.FieldCodeRequired), http.StatusBadRequest, "VALIDATION_FAILED"},
		"other fault": {errors.ErrInternalError, http.StatusInternalServerError, "INTERNAL_ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			server := newSteerServer(t, &fakeSteer{err: tc.err}, testMaxBody)

			res := post(t, steerURL(server, testRunID.String()), `{"text":"x"}`, "")
			defer res.Body.Close()

			require.Equal(t, tc.status, res.StatusCode)
			require.Contains(t, readAll(t, res), `"code":"`+tc.code+`"`)
		})
	}
}

func TestHandleSteer_ABadRequestNeverReachesTheService(t *testing.T) {
	for name, tc := range map[string]struct {
		path   string
		body   string
		status int
		code   string
	}{
		"malformed run id": {"not-a-uuid", `{"text":"x"}`, http.StatusNotFound, "NOT_FOUND"},
		"unknown field":    {testRunID.String(), `{"text":"x","runId":"y"}`, http.StatusBadRequest, "VALIDATION_FAILED"},
		"not json":         {testRunID.String(), `text=x`, http.StatusBadRequest, "VALIDATION_FAILED"},
		"empty body":       {testRunID.String(), ``, http.StatusBadRequest, "VALIDATION_FAILED"},
		"oversized body":   {testRunID.String(), `{"text":"` + strings.Repeat("a", 200) + `"}`, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE"},
	} {
		t.Run(name, func(t *testing.T) {
			steer := &fakeSteer{}
			server := newSteerServer(t, steer, 100)

			res := post(t, steerURL(server, tc.path), tc.body, "")
			defer res.Body.Close()

			require.Equal(t, tc.status, res.StatusCode)
			require.Contains(t, readAll(t, res), `"code":"`+tc.code+`"`)
			require.Zero(t, steer.calls)
		})
	}
}
