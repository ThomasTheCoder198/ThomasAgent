package controller_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/controller"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

// keyService records SetKey only; the embedded interface stays nil so any other call fails loudly.
type keyService struct {
	composioservice.ComposioService
	err   error
	value string
}

func (s *keyService) SetKey(_ context.Context, value string) error {
	s.value = value
	return s.err
}

func putKey(svc *keyService, body string) *httptest.ResponseRecorder {
	c := controller.NewComposioController(svc, 1<<16)
	r := httpx.NewRouter(nil)
	r.PUT("/composio/key", c.HandlePutKey)
	req := httptest.NewRequest(http.MethodPut, "/composio/key", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestPutKey_Is204AndEchoesNothing(t *testing.T) {
	svc := &keyService{}
	rec := putKey(svc, `{"value":"ck-abc"}`)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, "ck-abc", svc.value)
}

func TestPutKey_ControlCharactersAre400WithTheFieldAndNoEcho(t *testing.T) {
	secret := "ck\r\nX-Evil: 1"
	body, err := json.Marshal(map[string]string{"value": secret})
	require.NoError(t, err)
	rec := putKey(&keyService{err: mcpmodel.ValidateSecretValue(secret)}, string(body))
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "VALIDATION_FAILED")
	require.Contains(t, rec.Body.String(), `"value"`)
	require.NotContains(t, rec.Body.String(), "X-Evil")
}
