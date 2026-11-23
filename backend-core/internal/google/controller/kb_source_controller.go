package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googledto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/dto"
	googleservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	PathParamKBID     = "kbId"
	PathParamSourceID = "sourceId"

	// SourcesPath and the paths below are the route patterns the router registers.
	SourcesPath    = "/api/v1/orgs/:orgId/knowledge-bases/:kbId/sources"
	SourcePath     = SourcesPath + "/:sourceId"
	SourceSyncPath = SourcePath + "/sync"
)

// KBSourceController serves the Google sources of a Knowledge Base.
type KBSourceController struct {
	sources      googleservice.KBSourceService
	limits       pagination.Limits
	maxBodyBytes int64
}

func NewKBSourceController(sources googleservice.KBSourceService, limits pagination.Limits, maxBodyBytes int64) *KBSourceController {
	return &KBSourceController{sources: sources, limits: limits, maxBodyBytes: maxBodyBytes}
}

// kbID answers the not-found code of what the path names: a malformed id never reaches the database.
func kbID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamKBID))
	if err != nil {
		return uuid.Nil, errors.ErrKbNotFound
	}
	return id, nil
}

func sourceIDs(ctx *gin.Context) (uuid.UUID, uuid.UUID, error) {
	kb, err := kbID(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	source, err := uuid.Parse(ctx.Param(PathParamSourceID))
	if err != nil {
		return uuid.Nil, uuid.Nil, errors.ErrKbSourceNotFound
	}
	return kb, source, nil
}

func (c *KBSourceController) HandleList(ctx *gin.Context) {
	kb, err := kbID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.sources.List(ctx.Request.Context(), kb, params)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.RespondPage(ctx, http.StatusOK, googledto.NewSourceResponses(page.Items), page.Info(params), nil)
}

func (c *KBSourceController) HandleCreate(ctx *gin.Context) {
	kb, err := kbID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var body googledto.SourceInput
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &body, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := body.Validate(); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	source, err := c.sources.Add(ctx.Request.Context(), kb, body.DriveFileID)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusCreated, googledto.NewSourceResponse(source))
}

func (c *KBSourceController) HandleSync(ctx *gin.Context) {
	kb, source, err := sourceIDs(ctx)
	if err == nil {
		err = c.sources.Sync(ctx.Request.Context(), kb, source)
	}
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusAccepted)
}

func (c *KBSourceController) HandleDelete(ctx *gin.Context) {
	kb, source, err := sourceIDs(ctx)
	if err == nil {
		err = c.sources.Delete(ctx.Request.Context(), kb, source)
	}
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}
