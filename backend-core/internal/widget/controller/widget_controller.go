package controller

import (
	stderrors "errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/dto"
	widgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

// PathParamAgentID is the agent route parameter.
const PathParamAgentID = "agentId"

// WidgetController serves /api/v1/orgs/{orgId}/agents/{agentId}/widget; RequireOrg has already scoped the request to
// the org. A malformed agent id is "not found" like a missing one, so ids never leak through validation errors.
type WidgetController struct {
	widgets      service.WidgetService
	maxBodyBytes int64
}

func NewWidgetController(widgets service.WidgetService, maxBodyBytes int64) *WidgetController {
	return &WidgetController{widgets: widgets, maxBodyBytes: maxBodyBytes}
}

func agentID(ctx *gin.Context, notFound error) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamAgentID))
	if err != nil {
		return uuid.Nil, notFound
	}
	return id, nil
}

func (c *WidgetController) HandleGetWidget(ctx *gin.Context) {
	id, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	view, err := c.widgets.Get(ctx.Request.Context(), id)
	respondWidget(ctx, view, err)
}

func (c *WidgetController) HandlePutWidget(ctx *gin.Context) {
	id, err := agentID(ctx, errors.ErrAgentNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.WidgetRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := c.requireCreateWhenNew(ctx, id); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	view, err := c.widgets.Put(ctx.Request.Context(), id, request.ToInput())
	respondWidget(ctx, view, err)
}

// requireCreateWhenNew upgrades the route's widget.update to widget.create when the agent has no widget yet: Put both
// creates and edits, and only the service knows which, so the controller asks first. The admin and a holder of
// widget.create pass without the lookup.
func (c *WidgetController) requireCreateWhenNew(ctx *gin.Context, id uuid.UUID) error {
	principal, ok := membermiddleware.PrincipalFromContext(ctx.Request.Context())
	if !ok {
		return errors.ErrForbidden
	}
	if principal.Can(permission.WidgetCreate) {
		return nil
	}
	_, err := c.widgets.Get(ctx.Request.Context(), id)
	if stderrors.Is(err, errors.ErrWidgetNotFound) {
		return errors.ErrForbidden
	}
	return err
}

func (c *WidgetController) HandleRotateKey(ctx *gin.Context) {
	id, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	view, err := c.widgets.RotateKey(ctx.Request.Context(), id)
	respondWidget(ctx, view, err)
}

func (c *WidgetController) HandleDeleteWidget(ctx *gin.Context) {
	id, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	removed, err := c.widgets.Delete(ctx.Request.Context(), id)
	httpx.Respond(ctx, http.StatusOK, dto.DeleteWidgetResponse{RemovedConversations: removed}, err)
}

func respondWidget(ctx *gin.Context, view widgetmodel.WidgetView, err error) {
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, dto.NewWidgetResponse(view, membermiddleware.SeesMoney(ctx.Request.Context())))
}
