package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	customappdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	// PathParamAppID, PathParamVersionID, PathParamToolID and PathParamAgentID are the route parameters.
	PathParamAppID     = "appId"
	PathParamVersionID = "versionId"
	PathParamToolID    = "toolId"
	PathParamAgentID   = "agentId"

	queryAppID = "appId"

	// settingsBodyBytes bounds the small JSON bodies of the settings routes (a tool patch, a list of source ids).
	settingsBodyBytes = 64 << 10

	// manifestEnvelopeBytes is the room the JSON wrapper ({"manifest":"…","activate":…}) needs beyond the manifest.
	manifestEnvelopeBytes = 4096

	fieldSourceIDs = "sourceIds"
)

// AppController serves /api/v1/orgs/{orgId}/apps; RequireOrg has already scoped the request to the org. A malformed
// id is the same not-found as a missing one, so ids never leak through validation errors.
type AppController struct {
	appService  customappservice.AppService
	uploadLimit int64
	appLimits   pagination.Limits
	callLimits  pagination.Limits
}

// NewAppController takes the manifest size limit (CORE_CUSTOM_APP_MANIFEST_MAX_BYTES); the request body may carry
// the manifest plus its JSON envelope. The tool-call history pages with its own limits, the apps list with the shared ones.
func NewAppController(appService customappservice.AppService, manifestMaxBytes int, appLimits, callLimits pagination.Limits) *AppController {
	return &AppController{appService: appService, uploadLimit: int64(manifestMaxBytes) + manifestEnvelopeBytes, appLimits: appLimits, callLimits: callLimits}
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
	params, err := pagination.FromQuery(ctx, c.appLimits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.appService.List(ctx.Request.Context(), params)
	httpx.RespondPage(ctx, http.StatusOK, customappdto.NewAppSummaryResponses(page.Items), page.Info(params), err)
}

// HandleUploadApp answers 201 for a new version and 200 when the same version and content were already stored.
func (c *AppController) HandleUploadApp(ctx *gin.Context) {
	var request customappdto.UploadAppRequest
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
	httpx.Success(ctx, status, customappdto.NewAppDetailResponse(result.App))
}

func (c *AppController) HandleGetApp(ctx *gin.Context) {
	id, err := appID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	detail, err := c.appService.Get(ctx.Request.Context(), id)
	httpx.Respond(ctx, http.StatusOK, customappdto.NewAppDetailResponse(detail), err)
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
	httpx.Respond(ctx, http.StatusOK, customappdto.NewAppDetailResponse(detail), err)
}

// HandleUpdateTool is PATCH …/tools/{toolId}: the operator's policy and public switches.
func (c *AppController) HandleUpdateTool(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param(PathParamToolID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrToolNotFound)
		return
	}
	var request customappdto.UpdateToolRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, settingsBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	view, err := c.appService.UpdateTool(ctx.Request.Context(), id, request.ToUpdate())
	httpx.Respond(ctx, http.StatusOK, customappdto.NewToolResponse(view), err)
}

func agentID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamAgentID))
	if err != nil {
		return uuid.Nil, errors.ErrAgentNotFound
	}
	return id, nil
}

// HandleGetAgentToolSources is GET …/agents/{agentId}/tool-sources.
func (c *AppController) HandleGetAgentToolSources(ctx *gin.Context) {
	id, err := agentID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	sources, err := c.appService.AgentSources(ctx.Request.Context(), id)
	httpx.Respond(ctx, http.StatusOK, customappdto.NewAgentToolSourcesResponse(sources), err)
}

// HandlePutAgentToolSources is PUT …/agents/{agentId}/tool-sources: it replaces the Apps enabled for the Agent and
// answers with the stored set.
func (c *AppController) HandlePutAgentToolSources(ctx *gin.Context) {
	id, err := agentID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request customappdto.AgentToolSourcesRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, settingsBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if request.SourceIDs == nil {
		httpx.Fail(ctx, errors.FieldError(fieldSourceIDs, errors.FieldCodeRequired))
		return
	}
	reqCtx := ctx.Request.Context()
	if err := c.appService.SetAgentSources(reqCtx, id, request.SourceIDs); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	sources, err := c.appService.AgentSources(reqCtx, id)
	httpx.Respond(ctx, http.StatusOK, customappdto.NewAgentToolSourcesResponse(sources), err)
}

func (c *AppController) HandlePreviewAgentToolSources(ctx *gin.Context) {
	id, err := agentID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request customappdto.AgentToolSourcesRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, settingsBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if request.SourceIDs == nil {
		httpx.Fail(ctx, errors.FieldError(fieldSourceIDs, errors.FieldCodeRequired))
		return
	}
	preview, err := c.appService.PreviewAgentSources(ctx.Request.Context(), id, request.SourceIDs)
	httpx.Respond(ctx, http.StatusOK, customappdto.ToolSourcesPreviewResponse{ToolCount: preview.ToolCount, MaxTools: preview.MaxTools}, err)
}

// HandleListToolCalls is GET …/tool-calls?appId=&cursor=&limit=: audited calls, newest first, metadata only.
func (c *AppController) HandleListToolCalls(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.callLimits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	query := appmodel.ToolCallQuery{Params: params}
	if raw := ctx.Query(queryAppID); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.Fail(ctx, errors.FieldError(queryAppID, errors.FieldCodeInvalid))
			return
		}
		query.AppID = &id
	}
	page, err := c.appService.ListToolCalls(ctx.Request.Context(), query)
	httpx.RespondPage(ctx, http.StatusOK, customappdto.NewToolCallResponses(page.Items), page.Info(params), err)
}
