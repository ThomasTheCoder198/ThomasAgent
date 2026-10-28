package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	// Org-scoped routes; cmd/core mounts them behind RequireSession and RequireOrg.
	AddPath    = "/api/v1/orgs/:orgId/runs/:runId/eval-candidate"
	ListPath   = "/api/v1/orgs/:orgId/eval-candidates"
	DeletePath = "/api/v1/orgs/:orgId/eval-candidates/:candidateId"

	pathParamRunID       = "runId"
	pathParamCandidateID = "candidateId"
	queryCursor          = "cursor"
	queryLimit           = "limit"
)

// CandidateController serves the "add to eval dataset" routes of the Run Inspector.
type CandidateController struct {
	candidates   service.CandidateService
	paging       config.ConversationConfig
	maxBodyBytes int64
}

func NewCandidateController(candidates service.CandidateService, paging config.ConversationConfig, maxBodyBytes int64) *CandidateController {
	return &CandidateController{candidates: candidates, paging: paging, maxBodyBytes: maxBodyBytes}
}

// sessionUser is the signed-in user; a malformed id elsewhere is NOT_FOUND, never a 400 that confirms a route shape.
func sessionUser(ctx *gin.Context) (uuid.UUID, bool) {
	user, ok := authmiddleware.UserFromContext(ctx.Request.Context())
	if !ok || user.ID == uuid.Nil {
		httpx.Fail(ctx, errors.ErrUnauthenticated)
		return uuid.Nil, false
	}
	return user.ID, true
}

// HandleAddCandidate answers 201 for a new candidate and 200 with the stored one for a repeat. A run the caller
// cannot see (another org's, another user's, unknown, malformed id or not yet answered) is NOT_FOUND.
func (c *CandidateController) HandleAddCandidate(ctx *gin.Context) {
	runID, err := uuid.Parse(ctx.Param(pathParamRunID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrNotFound)
		return
	}
	userID, ok := sessionUser(ctx)
	if !ok {
		return
	}
	var request dto.AddCandidateRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	candidate, err := c.candidates.Add(ctx.Request.Context(), userID, runID, request.Input())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	status := http.StatusOK
	if candidate.Created {
		status = http.StatusCreated
	}
	httpx.Success(ctx, status, dto.NewCandidateResponse(candidate))
}

func (c *CandidateController) HandleListCandidates(ctx *gin.Context) {
	userID, ok := sessionUser(ctx)
	if !ok {
		return
	}
	limit, err := convservice.ParseLimit(ctx.Query(queryLimit), c.paging)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	list, next, err := c.candidates.List(ctx.Request.Context(), userID, limit, ctx.Query(queryCursor))
	page := httpx.PageInfo{Limit: limit}
	if next != "" {
		page.Cursor = &next
	}
	httpx.RespondPage(ctx, http.StatusOK, dto.NewCandidateItemResponses(list), page, err)
}

func (c *CandidateController) HandleDeleteCandidate(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param(pathParamCandidateID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrNotFound)
		return
	}
	userID, ok := sessionUser(ctx)
	if !ok {
		return
	}
	if err := c.candidates.Delete(ctx.Request.Context(), userID, id); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}
