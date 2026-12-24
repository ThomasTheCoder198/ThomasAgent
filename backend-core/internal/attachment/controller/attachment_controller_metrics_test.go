package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

type countingRecorder struct{ calls [][2]string }

func (r *countingRecorder) ObserveAttachmentRequest(route, outcome string) {
	r.calls = append(r.calls, [2]string{route, outcome})
}

// getService answers Get and Delete only; any other method would panic on the nil embedded interface.
type getService struct {
	service.AttachmentService
	getErr error
}

func (s getService) Get(context.Context, uuid.UUID, uuid.UUID) (model.View, error) {
	return model.View{}, s.getErr
}

func (s getService) Delete(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func serve(c *AttachmentController, method, target string) int {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET(ItemPath, c.HandleGet)
	router.DELETE(ItemPath, c.HandleDelete)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(method, target, nil))
	return res.Code
}

func TestAttachmentRoutesCountEveryRequestByRouteAndOutcome(t *testing.T) {
	path := "/api/v1/orgs/org-a/conversations/" + uuid.NewString() + "/attachments/" + uuid.NewString()
	recorder := &countingRecorder{}
	c := NewAttachmentController(getService{getErr: errors.ErrAttachmentNotFound}, pagination.Limits{}, 1, recorder, 0)

	require.Equal(t, http.StatusNotFound, serve(c, http.MethodGet, path))
	require.Equal(t, http.StatusNoContent, serve(c, http.MethodDelete, path))
	require.Equal(t, http.StatusNotFound, serve(c, http.MethodGet, "/api/v1/orgs/org-a/conversations/not-a-uuid/attachments/"+uuid.NewString()), "a malformed id is counted too")

	require.Equal(t, [][2]string{
		{metrics.AttachmentRouteGet, metrics.AttachmentOutcomeError},
		{metrics.AttachmentRouteDelete, metrics.AttachmentOutcomeOK},
		{metrics.AttachmentRouteGet, metrics.AttachmentOutcomeError},
	}, recorder.calls)
}

func TestAttachmentRoutesWorkWithoutARecorder(t *testing.T) {
	c := NewAttachmentController(getService{}, pagination.Limits{}, 1, nil, 0)
	path := "/api/v1/orgs/org-a/conversations/" + uuid.NewString() + "/attachments/" + uuid.NewString()
	require.Equal(t, http.StatusOK, serve(c, http.MethodGet, path))
}
