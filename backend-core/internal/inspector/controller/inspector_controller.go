package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	// RoutePath is the org-scoped Run Inspector route; cmd/core mounts it behind RequireOrg.
	RoutePath      = "/api/v1/orgs/:orgId/runs/:runId/inspector"
	pathParamRunID = "runId"
)

// InspectorController serves the Run Inspector read.
type InspectorController struct{ inspector service.InspectorService }

func NewInspectorController(inspector service.InspectorService) *InspectorController {
	return &InspectorController{inspector: inspector}
}

// HandleInspectRun answers 200 with the run, its steps and their cost. A run the caller cannot see (another org's,
// another user's, unknown, or a malformed id) is NOT_FOUND, never 403, as on the stop route.
func (c *InspectorController) HandleInspectRun(ctx *gin.Context) {
	runID, err := uuid.Parse(ctx.Param(pathParamRunID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrNotFound)
		return
	}
	user, ok := authmiddleware.UserFromContext(ctx.Request.Context())
	if !ok || user.ID == uuid.Nil {
		httpx.Fail(ctx, errors.ErrUnauthenticated)
		return
	}
	inspection, err := c.inspector.Inspect(ctx.Request.Context(), runID, user.ID)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, dto.NewRunInspection(inspection))
}
