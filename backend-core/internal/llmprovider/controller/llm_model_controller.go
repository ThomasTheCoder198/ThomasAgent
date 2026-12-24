package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	pathModelID     = "modelId"
	queryProviderID = "providerId"
	queryCapability = "capability"
)

// LLMModelController serves /api/v1/models.
type LLMModelController struct {
	llmModelService service.LLMModelService
	maxBodyBytes    int64
	limits          pagination.Limits
}

func NewLLMModelController(llmModelService service.LLMModelService, maxBodyBytes int64, limits pagination.Limits) *LLMModelController {
	return &LLMModelController{llmModelService: llmModelService, maxBodyBytes: maxBodyBytes, limits: limits}
}

// HandleListModels accepts optional providerId and capability query filters.
func (c *LLMModelController) HandleListModels(ctx *gin.Context) {
	providerID, err := optionalProviderID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	capability, err := optionalCapability(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.llmModelService.ListModels(ctx.Request.Context(), providerID, capability, ctx.Query(pagination.QueryText), params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewLLMModelResponses(page.Items), page.Info(params), err)
}

func (c *LLMModelController) HandleCreateModel(ctx *gin.Context) {
	var request dto.LLMModelRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	llmModel, err := c.llmModelService.CreateModel(ctx.Request.Context(), request.ToInput())
	httpx.Respond(ctx, http.StatusCreated, dto.NewLLMModelResponse(llmModel), err)
}

func (c *LLMModelController) HandleDeleteModel(ctx *gin.Context) {
	id, err := httpx.PathUUID(ctx, pathModelID)
	if err == nil {
		err = c.llmModelService.DeleteModel(ctx.Request.Context(), id)
	}
	httpx.Respond(ctx, http.StatusOK, dto.DeleteResponse{Deleted: true}, err)
}

func (c *LLMModelController) HandleUpdateModel(ctx *gin.Context) {
	id, err := httpx.PathUUID(ctx, pathModelID)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.UpdateModelRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	llmModel, err := c.llmModelService.UpdateModel(ctx.Request.Context(), id, request.ToEdit())
	httpx.Respond(ctx, http.StatusOK, dto.NewLLMModelResponse(llmModel), err)
}

// HandleResetModel restores the named edited fields to the provider's last published values.
func (c *LLMModelController) HandleResetModel(ctx *gin.Context) {
	id, err := httpx.PathUUID(ctx, pathModelID)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.ResetModelRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	llmModel, err := c.llmModelService.ResetModelFields(ctx.Request.Context(), id, request.Fields)
	httpx.Respond(ctx, http.StatusOK, dto.NewLLMModelResponse(llmModel), err)
}

func optionalProviderID(ctx *gin.Context) (*uuid.UUID, error) {
	raw := ctx.Query(queryProviderID)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, errors.FieldError(queryProviderID, errors.FieldCodeInvalid)
	}
	return &id, nil
}

func optionalCapability(ctx *gin.Context) (*model.Capability, error) {
	raw := ctx.Query(queryCapability)
	if raw == "" {
		return nil, nil
	}
	capability := model.Capability(raw)
	if !model.IsValidCapability(capability) {
		return nil, errors.FieldError(queryCapability, errors.FieldCodeInvalid)
	}
	return &capability, nil
}
