package controller_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/controller"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

type settingsService struct {
	composioservice.ComposioService
	configured bool
}

func (s settingsService) Settings(context.Context) (composiomodel.Settings, error) {
	settings := composiomodel.EmptySettings()
	settings.Configured, settings.HasKey = s.configured, s.configured
	return settings, nil
}
func TestSettings_PlatformConfiguration(t *testing.T) {
	for _, configured := range []bool{false, true} {
		c := controller.NewComposioController(settingsService{configured: configured}, 1<<16, pagination.Limits{Default: 10, Max: 20})
		router := httpx.NewRouter(nil)
		router.GET("/composio", c.HandleGetSettings)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/composio", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		if configured {
			require.Contains(t, rec.Body.String(), `"configured":true`)
		} else {
			require.Contains(t, rec.Body.String(), `"configured":false`)
		}
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/composio/key", nil))
		require.Equal(t, http.StatusNotFound, rec.Code)
	}
}
