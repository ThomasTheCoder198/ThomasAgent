package controller_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

type fakeInspector struct {
	inspection    model.Inspection
	err           error
	runID, userID uuid.UUID
	calls         int
}

func (f *fakeInspector) Inspect(_ context.Context, runID, userID uuid.UUID) (model.Inspection, error) {
	f.calls++
	f.runID, f.userID = runID, userID
	return f.inspection, f.err
}

func serve(t *testing.T, inspector *fakeInspector, user *uuid.UUID, path string) *httptest.ResponseRecorder {
	t.Helper()
	router := httpx.NewRouter(nil)
	router.Use(func(c *gin.Context) {
		if user != nil {
			c.Request = c.Request.WithContext(authmiddleware.WithUser(c.Request.Context(), authmodel.User{ID: *user}))
		}
		c.Next()
	})
	router.GET(controller.RoutePath, controller.NewInspectorController(inspector).HandleInspectRun)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestInspectorController_PassesTheRunAndTheSessionUserToTheService(t *testing.T) {
	user, runID := uuid.New(), uuid.New()
	started := time.Date(2026, 10, 25, 1, 2, 3, 0, time.UTC)
	cost := 0.0125
	inspector := &fakeInspector{inspection: model.Inspection{
		Run: convmodel.Run{ID: runID, RequestID: "req-1", StartedAt: started},
		Steps: []model.InspectedStep{{
			RunStep: convmodel.RunStep{Step: 1, Kind: convmodel.StepKindTool, StartedAt: started},
			CostUSD: &cost, CostSource: model.CostSourceProvider, TraceURL: "http://phoenix/redirects/traces/x",
		}},
	}}

	rec := serve(t, inspector, &user, "/api/v1/orgs/org-a/runs/"+runID.String()+"/inspector")

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, runID, inspector.runID)
	require.Equal(t, user, inspector.userID, "the user comes from the session, never from the request")
	body := rec.Body.String()
	require.Contains(t, body, `"requestId":"req-1"`)
	require.Contains(t, body, `"costUsd":0.0125`)
	require.Contains(t, body, `"traceUrl":"http://phoenix/redirects/traces/x"`)
	require.Contains(t, body, `"detail":{}`, "a step without stored detail still shows the object")
}

func TestInspectorController_RunTheServiceHidesIsNotFound(t *testing.T) {
	user := uuid.New()
	inspector := &fakeInspector{err: errors.ErrNotFound}

	rec := serve(t, inspector, &user, "/api/v1/orgs/org-a/runs/"+uuid.NewString()+"/inspector")

	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestInspectorController_MalformedRunIDIsNotFoundWithoutCallingTheService(t *testing.T) {
	user := uuid.New()
	inspector := &fakeInspector{}

	rec := serve(t, inspector, &user, "/api/v1/orgs/org-a/runs/not-a-uuid/inspector")

	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Zero(t, inspector.calls)
}

func TestInspectorController_WithoutASessionUserIsUnauthenticated(t *testing.T) {
	inspector := &fakeInspector{}

	rec := serve(t, inspector, nil, "/api/v1/orgs/org-a/runs/"+uuid.NewString()+"/inspector")

	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Zero(t, inspector.calls)
}
