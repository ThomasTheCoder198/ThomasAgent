package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	// PathParamAppID and PathParamVersionID are the route parameters.
	PathParamAppID     = "appId"
	PathParamVersionID = "versionId"

	// manifestEnvelopeBytes is the room the JSON wrapper ({"manifest":"…","activate":…}) needs beyond the manifest.
	manifestEnvelopeBytes = 4096
)

// AppController serves /api/v1/orgs/{orgId}/apps; RequireOrg has already scoped the request to the org. A malformed
// id is the same not-found as a missing one, so ids never leak through validation errors.
type AppController struct {
	appService  service.AppService
	uploadLimit int64
}

// NewAppController takes the manifest size limit (CORE_CUSTOM_APP_MANIFEST_MAX_BYTES); the request body may carry
// the manifest plus its JSON envelope.
func NewAppController(appService service.AppService, manifestMaxBytes int) *AppController {
	return &AppController{appService: appService, uploadLimit: int64(manifestMaxBytes) + manifestEnvelopeBytes}
}

func appID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamAppID))
	if err != nil {
		return uuid.Nil, errors.ErrAppNotFound
	}
	return id, nil
}

func versionID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamVersionID))
	if err != nil {
		return uuid.Nil, errors.ErrAppVersionNotFound
	}
	return id, nil
}

func (c *AppController) HandleListApps(ctx *gin.Context) {
	apps, err := c.appService.List(ctx.Request.Context())
	httpx.Respond(ctx, http.StatusOK, dto.NewAppSummaryResponses(apps), err)
}

// HandleUploadApp answers 201 for a new version and 200 when the same version and content were already stored.
func (c *AppController) HandleUploadApp(ctx *gin.Context) {
	var request dto.UploadAppRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.uploadLimit); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	result, err := c.appService.Upload(ctx.Request.Context(), request.ToInput())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	status := http.StatusOK
	if result.Created {
		status = http.StatusCreated
	}
	httpx.Success(ctx, status, dto.NewAppDetailResponse(result.App))
}

func (c *AppController) HandleGetApp(ctx *gin.Context) {
	id, err := appID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	detail, err := c.appService.Get(ctx.Request.Context(), id)
	httpx.Respond(ctx, http.StatusOK, dto.NewAppDetailResponse(detail), err)
}

func (c *AppController) HandleDeleteApp(ctx *gin.Context) {
	id, err := appID(ctx)
	if err == nil {
		err = c.appService.Delete(ctx.Request.Context(), id)
	}
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *AppController) HandleActivateVersion(ctx *gin.Context) {
	id, err := appID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	version, err := versionID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	detail, err := c.appService.Activate(ctx.Request.Context(), id, version)
	httpx.Respond(ctx, http.StatusOK, dto.NewAppDetailResponse(detail), err)
}
