package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const pathProviderID = "providerId"

// ProviderController serves /api/v1/providers.
type ProviderController struct {
	providerService  service.ProviderService
	modelSyncService service.ModelSyncService
	maxBodyBytes     int64
	limits           pagination.Limits
}

func NewProviderController(providerService service.ProviderService, modelSyncService service.ModelSyncService, maxBodyBytes int64, limits pagination.Limits) *ProviderController {
	return &ProviderController{providerService: providerService, modelSyncService: modelSyncService, maxBodyBytes: maxBodyBytes, limits: limits}
}

func (c *ProviderController) HandleListProviders(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.providerService.ListProviders(ctx.Request.Context(), params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewProviderResponses(page.Items), page.Info(params), err)
}

func (c *ProviderController) HandleCreateProvider(ctx *gin.Context) {
	var request dto.ProviderRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	provider, err := c.providerService.CreateProvider(ctx.Request.Context(), request.ToInput())
	httpx.Respond(ctx, http.StatusCreated, dto.NewProviderResponse(provider), err)
}

func (c *ProviderController) HandleUpdateProvider(ctx *gin.Context) {
	id, err := httpx.PathUUID(ctx, pathProviderID)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.ProviderRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	provider, err := c.providerService.UpdateProvider(ctx.Request.Context(), id, request.ToInput())
	httpx.Respond(ctx, http.StatusOK, dto.NewProviderResponse(provider), err)
}

func (c *ProviderController) HandleDeleteProvider(ctx *gin.Context) {
	id, err := httpx.PathUUID(ctx, pathProviderID)
	if err == nil {
		err = c.providerService.DeleteProvider(ctx.Request.Context(), id)
	}
	httpx.Respond(ctx, http.StatusOK, dto.DeleteResponse{Deleted: true}, err)
}

// upstreamCodes are the 5xx codes Test and Sync keep in their body (rule 4 exception): the operator needs to know whether
// the provider is down, slow, or its host cannot be reached at all.
var upstreamCodes = []errors.Code{errors.CodeProviderUnavailable, errors.CodeDependencyTimeout, errors.CodeLLMProviderUnreachable}

func (c *ProviderController) HandleTestProvider(ctx *gin.Context) {
	id, err := httpx.PathUUID(ctx, pathProviderID)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	modelCount, err := c.providerService.TestProvider(ctx.Request.Context(), id)
	httpx.RespondExposing(ctx, http.StatusOK, dto.TestProviderResponse{OK: true, ModelCount: modelCount}, err, upstreamCodes...)
}

func (c *ProviderController) HandleSyncProvider(ctx *gin.Context) {
	id, err := httpx.PathUUID(ctx, pathProviderID)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	result, err := c.modelSyncService.SyncModels(ctx.Request.Context(), id)
	httpx.RespondExposing(ctx, http.StatusOK, dto.NewSyncResultResponse(result), err, upstreamCodes...)
}
