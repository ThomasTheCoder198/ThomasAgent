package errors_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestCatalog_M3aCodes(t *testing.T) {
	cases := []struct {
		named     errors.NamedError
		status    int
		retryable bool
	}{
		{errors.ErrAppNotFound, http.StatusNotFound, false},
		{errors.ErrAppVersionNotFound, http.StatusNotFound, false},
		{errors.ErrAppVersionExists, http.StatusConflict, false},
		{errors.ErrAppUnavailable, http.StatusServiceUnavailable, true},
		{errors.ErrAppDestinationRejected, http.StatusBadGateway, false},
		{errors.ErrAppResponseInvalid, http.StatusBadGateway, false},
		{errors.ErrAppToolFailed, http.StatusBadGateway, false},
		{errors.ErrToolNotFound, http.StatusNotFound, false},
		{errors.ErrToolApprovalNotFound, http.StatusNotFound, false},
		{errors.ErrToolApprovalClosed, http.StatusConflict, false},
		{errors.ErrToolApprovalDenied, http.StatusForbidden, false},
		{errors.ErrToolApprovalExpired, http.StatusConflict, false},
		{errors.ErrRunToolAborted, http.StatusBadGateway, false},
	}
	for _, c := range cases {
		t.Run(c.named.Error(), func(t *testing.T) {
			app := errors.ToAppError(c.named)
			require.Equal(t, c.status, app.HTTPStatus())
			require.Equal(t, c.retryable, app.Retryable())
			require.NotEmpty(t, app.LocalizedMessage(errors.LangVI))
			require.NotEmpty(t, app.LocalizedMessage(errors.LangEN))
		})
	}
}
