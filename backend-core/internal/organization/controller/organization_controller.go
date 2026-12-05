package controller

import (
	"net/http"
	"strconv"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"

	"github.com/gin-gonic/gin"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const queryDeleted = "deleted"

// OrganizationController serves /api/v1/orgs. The path id goes to the service as a string: a malformed id must be
// NOT_FOUND, not VALIDATION_FAILED, so httpx.PathUUID is not used.
type OrganizationController struct {
	organizationService service.OrganizationService
	maxBodyBytes        int64
	retention           time.Duration
	limits              pagination.Limits
}

func NewOrganizationController(organizationService service.OrganizationService, maxBodyBytes int64, limits pagination.Limits, retention ...time.Duration) *OrganizationController {
	c := &OrganizationController{organizationService: organizationService, maxBodyBytes: maxBodyBytes, limits: limits}
	if len(retention) > 0 {
		c.retention = retention[0]
	}
	return c
}

func (c *OrganizationController) HandleListOrganizations(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	deleted := false
	if raw, ok := ctx.GetQuery(queryDeleted); ok {
		deleted, err = strconv.ParseBool(raw)
		if err != nil {
			httpx.Fail(ctx, errors.FieldError(queryDeleted, errors.FieldCodeInvalid))
			return
		}
	}
	page, err := c.listPage(ctx, params, deleted)
	responses := dto.NewOrganizationResponses(page.Items)
	for i := range responses {
		responses[i].DeleteRetentionSeconds = c.retention.Seconds()
	}
	httpx.RespondPage(ctx, http.StatusOK, responses, page.Info(params), err)
}

// listPage gives the platform admin every org as before; a member sees only the live orgs they belong to, and the
// deleted-orgs view is the operator's.
func (c *OrganizationController) listPage(ctx *gin.Context, params pagination.Params, deleted bool) (pagination.Page[model.Organization], error) {
	user, ok := authmiddleware.UserFromContext(ctx.Request.Context())
	if !ok {
		return pagination.Page[model.Organization]{}, errors.ErrUnauthenticated
	}
	q := ctx.Query(pagination.QueryText)
	if user.IsPlatformAdmin() {
		return c.organizationService.ListOrganizationsPage(ctx.Request.Context(), params, q, deleted)
	}
	if deleted {
		return pagination.Page[model.Organization]{}, errors.ErrForbidden
	}
	return c.organizationService.ListOrganizationsPageForMember(ctx.Request.Context(), user.ID, params, q)
}

func (c *OrganizationController) HandleCreateOrganization(ctx *gin.Context) {
	var request dto.CreateOrganizationRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	org, err := c.organizationService.CreateOrganization(ctx.Request.Context(), request.ToInput())
	httpx.Respond(ctx, http.StatusCreated, c.response(org), err)
}

func (c *OrganizationController) HandleGetOrganization(ctx *gin.Context) {
	org, err := c.organizationService.GetOrganization(ctx.Request.Context(), ctx.Param(middleware.PathParamOrgID))
	httpx.Respond(ctx, http.StatusOK, c.response(org), err)
}

func (c *OrganizationController) HandleDeleteOrganization(ctx *gin.Context) {
	org, err := c.organizationService.DeleteOrganization(ctx.Request.Context(), ctx.Param(middleware.PathParamOrgID), ctx.Query(service.FieldConfirmName))
	httpx.Respond(ctx, http.StatusAccepted, c.response(org), err)
}

func (c *OrganizationController) HandleUpdateOrganization(ctx *gin.Context) {
	var request dto.UpdateOrganizationRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	org, err := c.organizationService.UpdateOrganization(ctx.Request.Context(), ctx.Param(middleware.PathParamOrgID), request.ToPatch())
	httpx.Respond(ctx, http.StatusOK, c.response(org), err)
}

// HandleProvisionOrganization answers 200 with the org's real state, even when ragx failed (ruling P1).
func (c *OrganizationController) HandleProvisionOrganization(ctx *gin.Context) {
	org, err := c.organizationService.ProvisionOrganization(ctx.Request.Context(), ctx.Param(middleware.PathParamOrgID))
	httpx.Respond(ctx, http.StatusOK, c.response(org), err)
}

func (c *OrganizationController) response(org model.Organization) dto.OrganizationResponse {
	response := dto.NewOrganizationResponse(org)
	response.DeleteRetentionSeconds = c.retention.Seconds()
	return response
}

func (c *OrganizationController) HandleRestoreOrganization(ctx *gin.Context) {
	org, err := c.organizationService.RestoreOrganization(ctx.Request.Context(), ctx.Param(middleware.PathParamOrgID))
	httpx.Respond(ctx, http.StatusOK, c.response(org), err)
}
