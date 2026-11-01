package errors_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestCatalog_M3bCodes(t *testing.T) {
	cases := []struct {
		named  errors.NamedError
		status int
	}{
		{errors.ErrMCPServerNotFound, http.StatusNotFound},
		{errors.ErrMCPServerSlugTaken, http.StatusConflict},
		{errors.ErrMCPUnavailable, http.StatusBadGateway},
		{errors.ErrMCPAuthRequired, http.StatusConflict},
		{errors.ErrMCPDestinationRejected, http.StatusBadRequest},
		{errors.ErrMCPToolFailed, http.StatusBadGateway},
		{errors.ErrMCPResponseInvalid, http.StatusBadGateway},
		{errors.ErrMCPOAuthFailed, http.StatusBadRequest},
		{errors.ErrComposioNotConfigured, http.StatusConflict},
		{errors.ErrComposioUnavailable, http.StatusBadGateway},
		{errors.ErrComposioRejected, http.StatusBadRequest},
		{errors.ErrToolNeedsReview, http.StatusConflict},
	}
	for _, c := range cases {
		t.Run(c.named.Error(), func(t *testing.T) {
			app := errors.ToAppError(c.named)
			require.Equal(t, c.status, app.HTTPStatus())
			require.False(t, app.Retryable())
			require.NotEmpty(t, app.LocalizedMessage(errors.LangVI))
			require.NotEmpty(t, app.LocalizedMessage(errors.LangEN))
		})
	}
}
