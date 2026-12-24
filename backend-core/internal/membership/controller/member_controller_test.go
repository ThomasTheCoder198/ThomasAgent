package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

type listedMembers struct {
	service.MemberService
	members []model.Member
}

func (s listedMembers) List(context.Context, string, pagination.Params) (pagination.Page[model.Member], error) {
	return pagination.Page[model.Member]{Items: s.members}, nil
}

// A clock far in the past proves the status comes from the injected clock and not from the wall clock.
func TestHandleListMembers_JudgesInvitationExpiryByTheInjectedClock(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	members := listedMembers{members: []model.Member{{Status: model.StatusInvited, InviteExpiresAt: now.Add(time.Hour)}}}
	handler := NewMemberController(members, 1, pagination.Limits{Default: 1, Max: 1}, func() time.Time { return now })
	res := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(res)
	ctx.Request = httptest.NewRequest(http.MethodGet, CollectionPath, nil)

	handler.HandleListMembers(ctx)

	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Body.String(), `"status":"`+model.StatusInvited+`"`)
}
