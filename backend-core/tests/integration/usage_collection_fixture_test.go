package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	usagecontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/controller"
)

func mountUsageCollections(routes gin.IRoutes, c *usagecontroller.UsageController) {
	routes.GET(usageAPIPath, c.HandleGetUsage)
	routes.GET(usageAPIPath+"/days", c.HandleListDays)
	routes.GET(usageAPIPath+"/models", c.HandleListModels)
	routes.GET(usageAPIPath+"/roles", c.HandleListRoles)
	routes.GET(usageAPIPath+"/tools", c.HandleListTools)
}

// The aggregate assertions consume the same metadata/breakdown split as the frontend.
func usageViewResponse(t *testing.T, router http.Handler, req *http.Request, res *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	if res.Code != http.StatusOK {
		return res
	}
	data := decodeData[map[string]any](t, res)
	for field, group := range map[string]string{"byDay": "days", "byModel": "models", "byRole": "roles", "toolErrorRate": "tools"} {
		url := *req.URL
		url.Path = strings.TrimSuffix(url.Path, "/") + "/" + group
		request := httptest.NewRequest(http.MethodGet, url.String(), nil)
		request.Header = req.Header.Clone()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		data[field] = decodeData[[]any](t, response)
	}
	result := httptest.NewRecorder()
	result.WriteHeader(res.Code)
	require.NoError(t, json.NewEncoder(result).Encode(map[string]any{"data": data}))
	return result
}
