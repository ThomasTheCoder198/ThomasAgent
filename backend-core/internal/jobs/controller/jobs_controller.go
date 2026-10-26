package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

// The org-scoped Jobs routes; cmd/core mounts them behind RequireSession and RequireOrg. A source name has a colon
// ("core:chat.runs"), which is a valid path character.
const (
	DeadLettersPath       = "/api/v1/orgs/:orgId/jobs/dead-letters"
	ReplayDeadLettersPath = "/api/v1/orgs/:orgId/jobs/dead-letters/replay"
	DeadLetterPath        = "/api/v1/orgs/:orgId/jobs/dead-letters/:source/:entryId"
	IngestSummaryPath     = "/api/v1/orgs/:orgId/jobs/ingest-summary"

	pathParamSource  = "source"
	pathParamEntryID = "entryId"
)

// JobsController serves the Jobs API. The org comes from RequireOrg in the context; nothing in a path or body names
// a tenant to the service.
type JobsController struct {
	deadLetters  service.DeadLetterService
	maxBodyBytes int64
}

func NewJobsController(deadLetters service.DeadLetterService, maxBodyBytes int64) *JobsController {
	return &JobsController{deadLetters: deadLetters, maxBodyBytes: maxBodyBytes}
}

func (c *JobsController) HandleListDeadLetters(ctx *gin.Context) {
	lists, err := c.deadLetters.List(ctx.Request.Context())
	httpx.Respond(ctx, http.StatusOK, dto.NewDeadLetterSourceLists(lists), err)
}

func (c *JobsController) HandleReplayDeadLetters(ctx *gin.Context) {
	actor, err := sessionUser(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.ReplayRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	source, selection, err := request.ToSelection()
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	replayed, err := c.deadLetters.Replay(ctx.Request.Context(), actor, source, selection)
	httpx.Respond(ctx, http.StatusOK, dto.ReplayResponse{Replayed: replayed}, err)
}

// HandleDiscardDeadLetter answers 204; an entry that is missing or another org's is DEAD_LETTER_NOT_FOUND.
func (c *JobsController) HandleDiscardDeadLetter(ctx *gin.Context) {
	actor, err := sessionUser(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := c.deadLetters.Discard(ctx.Request.Context(), actor, ctx.Param(pathParamSource), ctx.Param(pathParamEntryID)); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *JobsController) HandleGetIngestSummary(ctx *gin.Context) {
	summary, err := c.deadLetters.IngestSummary(ctx.Request.Context())
	httpx.Respond(ctx, http.StatusOK, dto.NewIngestSummaryResponse(summary), err)
}

// sessionUser is the id RequireSession authenticated, the actor of an audited write; none is a wiring bug.
func sessionUser(ctx *gin.Context) (uuid.UUID, error) {
	user, ok := authmiddleware.UserFromContext(ctx.Request.Context())
	if !ok || user.ID == uuid.Nil {
		return uuid.Nil, errors.ErrUnauthenticated
	}
	return user.ID, nil
}
