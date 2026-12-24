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
)

const pathRole = "role"

// decodeAssignRole reads the body of both role assignment routes; a missing model id is refused before the service.
func decodeAssignRole(ctx *gin.Context, maxBodyBytes int64) (dto.AssignRoleRequest, error) {
	var request dto.AssignRoleRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, maxBodyBytes); err != nil {
		return dto.AssignRoleRequest{}, err
	}
	if request.ModelID == uuid.Nil {
		return dto.AssignRoleRequest{}, errors.FieldError(model.FieldModelID, errors.FieldCodeRequired)
	}
	return request, nil
}

// RoleController serves /api/v1/model-roles.
type RoleController struct {
	roleService  service.RoleService
	maxBodyBytes int64
}

func NewRoleController(roleService service.RoleService, maxBodyBytes int64) *RoleController {
	return &RoleController{roleService: roleService, maxBodyBytes: maxBodyBytes}
}

func (c *RoleController) HandleListRoles(ctx *gin.Context) {
	assignments, err := c.roleService.ListRoles(ctx.Request.Context())
	httpx.Respond(ctx, http.StatusOK, dto.NewRoleAssignmentResponses(assignments), err)
}

func (c *RoleController) HandleAssignRole(ctx *gin.Context) {
	request, err := decodeAssignRole(ctx, c.maxBodyBytes)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	role := model.Role(ctx.Param(pathRole))
	err = c.roleService.AssignRole(ctx.Request.Context(), role, request.ModelID)
	httpx.Respond(ctx, http.StatusOK, dto.RoleAssignmentResponse{Role: role, ModelID: request.ModelID}, err)
}

func (c *RoleController) HandleClearRole(ctx *gin.Context) {
	if err := c.roleService.ClearRole(ctx.Request.Context(), model.Role(ctx.Param(pathRole))); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}
