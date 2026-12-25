package controller

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	fieldPageSessionID = "pageSessionId"
)

// PublicWidgetController serves /public/v1/widgets/{key}/config, /sessions and /visitor on the widget listener. The
// token routes read the visitor from the claims VisitorAuth verified, never from the body or the path.
type PublicWidgetController struct {
	public       service.PublicWidgetService
	clientIPs    *httpx.ClientIPResolver
	maxBodyBytes int64
}

func NewPublicWidgetController(public service.PublicWidgetService, clientIPs *httpx.ClientIPResolver, maxBodyBytes int64) *PublicWidgetController {
	return &PublicWidgetController{public: public, clientIPs: clientIPs, maxBodyBytes: maxBodyBytes}
}

func (c *PublicWidgetController) HandleConfig(ctx *gin.Context) {
	config, err := c.public.Config(ctx.Request.Context(), ctx.Param(middleware.PathParamKey))
	httpx.Respond(ctx, http.StatusOK, dto.NewPublicConfigResponse(config), err)
}

func (c *PublicWidgetController) HandleCreateSession(ctx *gin.Context) {
	var request dto.SessionRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	pageSessionID, err := parsePageSessionID(request.PageSessionID)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	session, err := c.public.CreateSession(ctx.Request.Context(), model.SessionInput{
		Key: ctx.Param(middleware.PathParamKey), ClientIP: c.clientIPs.Resolve(ctx.Request),
		ParentOrigin: request.ParentOrigin, VisitorID: request.VisitorID, Credential: request.Credential,
		PageSessionID: pageSessionID,
	})
	if err != nil {
		failWithRetryAfter(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, dto.NewSessionResponse(session))
}

// parsePageSessionID reads the optional frame session id: absent is uuid.Nil (core mints one), a malformed one is a
// field error. Nil itself is refused as text so a client cannot ask for the "no session" value.
func parsePageSessionID(raw string) (uuid.UUID, error) {
	if raw == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, errors.FieldError(fieldPageSessionID, errors.FieldCodeInvalid)
	}
	return id, nil
}

func (c *PublicWidgetController) HandleSetIdentity(ctx *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(ctx.Request.Context())
	if !ok {
		httpx.Fail(ctx, errors.ErrVisitorTokenInvalid)
		return
	}
	var request dto.IdentityRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := c.public.SetIdentity(ctx.Request.Context(), claims, request.Name, request.Email); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *PublicWidgetController) HandleEraseVisitor(ctx *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(ctx.Request.Context())
	if !ok {
		httpx.Fail(ctx, errors.ErrVisitorTokenInvalid)
		return
	}
	if err := c.public.EraseSelf(ctx.Request.Context(), claims); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

// failWithRetryAfter mirrors the login route: a refused call says when to come back, in the body and the header.
func failWithRetryAfter(ctx *gin.Context, err error) {
	if appErr := errors.ToAppError(err); appErr.Code == errors.CodeRateLimited {
		if seconds, ok := appErr.Details[ratelimit.DetailRetryAfterSeconds].(int64); ok {
			ctx.Writer.Header().Set(httpx.HeaderRetryAfter, strconv.FormatInt(seconds, 10))
		}
	}
	httpx.Fail(ctx, err)
}
