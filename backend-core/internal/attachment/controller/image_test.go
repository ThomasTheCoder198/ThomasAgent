package controller

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

type previewService struct {
	service.AttachmentService
	err error
}

func (s previewService) Image(context.Context, uuid.UUID, uuid.UUID) (model.Image, error) {
	return model.Image{Bytes: []byte("png"), MediaType: "image/png"}, s.err
}
func TestImageResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{{"owner", nil, 200}, {"other", errors.ErrConversationNotFound, 404}, {"nonimage", errors.ErrAttachmentFailed, 422}, {"processing", errors.ErrAttachmentNotReady, 409}, {"down", errors.ErrRagxUnavailable, 503}} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewAttachmentController(previewService{err: tc.err}, pagination.Limits{}, 1, nil, 300)
			r := gin.New()
			r.GET(ImagePath, c.HandleImage)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/orgs/a/conversations/"+uuid.NewString()+"/attachments/"+uuid.NewString()+"/image", nil))
			require.Equal(t, tc.status, w.Code)
			if tc.err == nil {
				require.Equal(t, "png", w.Body.String())
				require.Equal(t, "image/png", w.Header().Get("Content-Type"))
				require.Equal(t, "private, max-age=300", w.Header().Get("Cache-Control"))
				require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
				require.Equal(t, "inline", w.Header().Get("Content-Disposition"))
			}
		})
	}
}
func (s previewService) Content(context.Context, uuid.UUID, uuid.UUID) (model.Preview, error) {
	text := "preview"
	return model.Preview{Mode: model.ModeInline, Markdown: &text}, s.err
}
func TestContentResponse(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{{nil, 200}, {errors.ErrConversationNotFound, 404}, {errors.ErrAttachmentNotReady, 409}, {errors.ErrRagxUnavailable, 503}} {
		c := NewAttachmentController(previewService{err: tc.err}, pagination.Limits{}, 1, nil, 300)
		r := gin.New()
		r.GET(ContentPath, c.HandleContent)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/orgs/a/conversations/"+uuid.NewString()+"/attachments/"+uuid.NewString()+"/content", nil))
		require.Equal(t, tc.status, w.Code)
		if tc.err == nil {
			require.Contains(t, w.Body.String(), `"markdown":"preview"`)
			require.Equal(t, "private, max-age=300", w.Header().Get("Cache-Control"))
		}
	}
}
