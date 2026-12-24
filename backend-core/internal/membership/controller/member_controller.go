// Package controller serves the members API: handlers read the request, call the service and write a DTO.
package controller

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	// PathParamMemberID is the route parameter of one member.
	PathParamMemberID = "memberId"

	CollectionPath = "/api/v1/orgs/:orgId/members"
	ItemPath       = CollectionPath + "/:" + PathParamMemberID
	ResendPath     = ItemPath + "/resend"

	fieldPermissions = "permissions"
)

// MemberController serves /api/v1/orgs/{orgId}/members; RequireOrg has already scoped the request to the org. A
// malformed member id is "not found" like a missing one.
type MemberController struct {
	members      service.MemberService
	maxBodyBytes int64
	limits       pagination.Limits
	now          func() time.Time
}

// NewMemberController takes the same clock as the service, so a member's status is judged by the time that set its
// expiry.
func NewMemberController(members service.MemberService, maxBodyBytes int64, limits pagination.Limits, now func() time.Time) *MemberController {
	return &MemberController{members: members, maxBodyBytes: maxBodyBytes, limits: limits, now: now}
}

func memberID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamMemberID))
	if err != nil {
		return uuid.Nil, errors.ErrMemberNotFound
	}
	return id, nil
}

// requirePermissionsField refuses a body that leaves out "permissions"; an empty list is a valid, empty set.
func requirePermissionsField(permissions []string) error {
	if permissions == nil {
		return errors.FieldError(fieldPermissions, errors.FieldCodeRequired)
	}
	return nil
}

// locale prefers the body's choice and falls back to the language of the request.
func locale(ctx *gin.Context, requested string) string {
	if requested != "" {
		return requested
	}
	return string(errors.LangFromHeader(ctx.GetHeader(httpx.HeaderAcceptLanguage)))
}

func (c *MemberController) HandleListMembers(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.members.List(ctx.Request.Context(), ctx.Query(pagination.QueryText), params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewMemberResponses(page.Items, c.now()), page.Info(params), err)
}

func (c *MemberController) HandleInviteMember(ctx *gin.Context) {
	var request dto.InviteRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := requirePermissionsField(request.Permissions); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	member, err := c.members.Invite(ctx.Request.Context(), request.Email, request.Permissions, locale(ctx, request.Locale))
	c.respond(ctx, http.StatusCreated, member, err)
}

func (c *MemberController) HandleUpdateMember(ctx *gin.Context) {
	id, err := memberID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.UpdateRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := requirePermissionsField(request.Permissions); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	member, err := c.members.UpdatePermissions(ctx.Request.Context(), id, request.Permissions)
	c.respond(ctx, http.StatusOK, member, err)
}

func (c *MemberController) HandleDeleteMember(ctx *gin.Context) {
	id, err := memberID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := c.members.Remove(ctx.Request.Context(), id); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

// HandleResendMember takes an optional body with the locale; no body means the request's language.
func (c *MemberController) HandleResendMember(ctx *gin.Context) {
	id, err := memberID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.ResendRequest
	if ctx.Request.ContentLength != 0 {
		if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
			httpx.Fail(ctx, err)
			return
		}
	}
	member, err := c.members.Resend(ctx.Request.Context(), id, locale(ctx, request.Locale))
	c.respond(ctx, http.StatusOK, member, err)
}

func (c *MemberController) respond(ctx *gin.Context, status int, member model.Member, err error) {
	httpx.Respond(ctx, status, dto.NewMemberResponse(member, c.now()), err)
}
