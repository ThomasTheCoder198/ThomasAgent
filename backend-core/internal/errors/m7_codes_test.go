package errors_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestCatalog_M7Codes(t *testing.T) {
	cases := []struct {
		named  errors.NamedError
		status int
	}{
		{errors.ErrWidgetNotFound, http.StatusNotFound},
		{errors.ErrWidgetOriginNotAllowed, http.StatusForbidden},
		{errors.ErrWidgetOriginInvalid, http.StatusBadRequest},
		{errors.ErrVisitorTokenInvalid, http.StatusUnauthorized},
		{errors.ErrVisitorIdentityRequired, http.StatusConflict},
		{errors.ErrVisitorNotFound, http.StatusNotFound},
		{errors.ErrVisitorRunInProgress, http.StatusConflict},
		{errors.ErrWidgetBudgetExceeded, http.StatusPaymentRequired},
		{errors.ErrWidgetAlreadyExists, http.StatusConflict},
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
