package controller_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/controller"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const bodyLimit = 4096

var testNow = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)

// stubService answers every call from its fields and records what the controller passed.
type stubService struct {
	server      mcpmodel.Server
	list        []mcpmodel.Server
	err         error
	created     mcpmodel.ServerInput
	patched     mcpmodel.ServerPatch
	deleted     uuid.UUID
	secretFor   uuid.UUID
	secretValue string
}

func (s *stubService) List(context.Context, pagination.Params) (pagination.Page[mcpmodel.Server], error) {
	return pagination.Page[mcpmodel.Server]{Items: s.list}, s.err
}
func (s *stubService) Get(context.Context, uuid.UUID) (mcpmodel.Server, error) {
	return s.server, s.err
}
func (s *stubService) Create(_ context.Context, in mcpmodel.ServerInput) (mcpmodel.Server, error) {
	s.created = in
	return s.server, s.err
}
func (s *stubService) Update(_ context.Context, _ uuid.UUID, p mcpmodel.ServerPatch) (mcpmodel.Server, error) {
	s.patched = p
	return s.server, s.err
}
func (s *stubService) Delete(_ context.Context, id uuid.UUID) error {
	s.deleted = id
	return s.err
}

func (s *stubService) SetSecret(_ context.Context, id uuid.UUID, value string) error {
	s.secretFor, s.secretValue = id, value
	return s.err
}
func (s *stubService) HeadersFor(context.Context, mcpmodel.Server) (http.Header, error) {
	return nil, s.err
}

func (s *stubService) MarkUnreachable(context.Context, uuid.UUID, string) error { return nil }

// stubSync answers the sync calls from its fields.
type stubSync struct {
	detail mcpmodel.ServerDetail
	result mcpmodel.TestResult
	err    error
}

func (s *stubSync) Detail(context.Context, uuid.UUID) (mcpmodel.ServerDetail, error) {
	return s.detail, s.err
}
func (s *stubSync) Test(context.Context, uuid.UUID) (mcpmodel.TestResult, error) {
	return s.result, s.err
}
func (s *stubSync) Refresh(context.Context, uuid.UUID) (mcpmodel.ServerDetail, error) {
	return s.detail, s.err
}

func sampleServer() mcpmodel.Server {
	secret := uuid.New()
	return mcpmodel.Server{ID: uuid.New(), SourceID: uuid.New(), Slug: "notes", Name: "Notes", URL: "https://mcp.example.com/mcp",
		Transport: mcpx.TransportStreamableHTTP, AuthKind: mcpmodel.AuthHeader, HeaderName: "X-Api-Key", SecretID: &secret, HasSecret: true,
		Status: mcpmodel.StatusUnknown, ToolCount: 2, CreatedAt: testNow, UpdatedAt: testNow}
}

func newRouter(svc *stubService) http.Handler {
	return newRouterWithSync(svc, &stubSync{detail: mcpmodel.ServerDetail{Server: svc.server}, err: svc.err})
}

func newRouterWithSync(svc *stubService, sync *stubSync) http.Handler {
	c := controller.NewMCPServerController(svc, sync, bodyLimit, pagination.Limits{Default: 10, Max: 20})
	r := httpx.NewRouter(nil)
	r.GET("/mcp-servers", c.HandleListServers)
	r.POST("/mcp-servers", c.HandleCreateServer)
	r.GET("/mcp-servers/:serverId", c.HandleGetServer)
	r.PATCH("/mcp-servers/:serverId", c.HandleUpdateServer)
	r.DELETE("/mcp-servers/:serverId", c.HandleDeleteServer)
	r.PUT("/mcp-servers/:serverId/secret", c.HandlePutSecret)
	r.POST("/mcp-servers/:serverId/test", c.HandleTestServer)
	r.POST("/mcp-servers/:serverId/refresh", c.HandleRefreshServer)
	return r
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func dataOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	return body.Data
}

func TestCreate_Is201AndNeverReturnsTheSecret(t *testing.T) {
	svc := &stubService{server: sampleServer()}
	rec := do(newRouter(svc), http.MethodPost, "/mcp-servers",
		`{"slug":"notes","name":"Notes","url":"https://mcp.example.com/mcp","transport":"streamable_http","authKind":"header","headerName":"X-Api-Key"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, mcpmodel.AuthHeader, svc.created.AuthKind)
	require.Equal(t, "X-Api-Key", svc.created.HeaderName)
	data := dataOf(t, rec)
	require.Equal(t, true, data["hasSecret"])
	require.NotContains(t, data, "secretId")
	require.NotContains(t, data, "secret")
	require.Equal(t, "", data["lastErrorCode"], "never null")
	require.Nil(t, data["lastCheckedAt"])
	require.Equal(t, "X-Api-Key", data["headerName"])
	require.NotContains(t, data, "tools", "tools only on the single read")
}

func TestCreate_RejectsUnknownFieldsAndMapsErrors(t *testing.T) {
	router := newRouter(&stubService{server: sampleServer()})
	rec := do(router, http.MethodPost, "/mcp-servers", `{"slug":"notes","secret":"x"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)

	for err, status := range map[error]int{
		errors.ErrMCPServerSlugTaken:         http.StatusConflict,
		errors.ErrMCPDestinationRejected:     http.StatusBadRequest,
		errors.FieldError("slug", "INVALID"): http.StatusBadRequest,
	} {
		rec := do(newRouter(&stubService{err: err}), http.MethodPost, "/mcp-servers", `{"slug":"notes"}`)
		require.Equal(t, status, rec.Code, err)
	}
}

func TestGet_ReturnsMetadataAndOmitsHeaderNameForOtherKinds(t *testing.T) {
	server := sampleServer()
	server.AuthKind, server.HeaderName, server.SecretID, server.HasSecret = mcpmodel.AuthNone, "", nil, false
	rec := do(newRouter(&stubService{server: server}), http.MethodGet, "/mcp-servers/"+server.ID.String(), "")
	require.Equal(t, http.StatusOK, rec.Code)
	data := dataOf(t, rec)
	require.NotContains(t, data, "tools")
	require.NotContains(t, data, "headerName")
	require.Equal(t, false, data["hasSecret"])
}

func TestList_IsAnEmptyArrayNeverNull(t *testing.T) {
	rec := do(newRouter(&stubService{}), http.MethodGet, "/mcp-servers", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `[]`, string(rawData(t, rec)))
}

func rawData(t *testing.T, rec *httptest.ResponseRecorder) []byte {
	t.Helper()
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body.Data
}

func TestPatch_PassesOnlyTheSentFields(t *testing.T) {
	svc := &stubService{server: sampleServer()}
	rec := do(newRouter(svc), http.MethodPatch, "/mcp-servers/"+uuid.NewString(), `{"name":"Renamed","clearSecret":true}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "Renamed", *svc.patched.Name)
	require.True(t, svc.patched.ClearSecret)
	require.Nil(t, svc.patched.URL)
	require.Nil(t, svc.patched.AuthKind)
}

func TestDelete_Is204(t *testing.T) {
	svc := &stubService{}
	id := uuid.New()
	rec := do(newRouter(svc), http.MethodDelete, "/mcp-servers/"+id.String(), "")
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, id, svc.deleted)
}

func TestMalformedAndMissingIDsAreTheSameNotFound(t *testing.T) {
	missing := newRouter(&stubService{err: errors.ErrMCPServerNotFound})
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/mcp-servers/not-a-uuid", ""},
		{http.MethodPatch, "/mcp-servers/not-a-uuid", `{"name":"x"}`},
		{http.MethodDelete, "/mcp-servers/not-a-uuid", ""},
		{http.MethodGet, "/mcp-servers/" + uuid.NewString(), ""},
		{http.MethodPatch, "/mcp-servers/" + uuid.NewString(), `{"name":"x"}`},
		{http.MethodDelete, "/mcp-servers/" + uuid.NewString(), ""},
	} {
		rec := do(missing, tc.method, tc.path, tc.body)
		require.Equal(t, http.StatusNotFound, rec.Code, tc.method+" "+tc.path)
		require.Contains(t, rec.Body.String(), `"MCP_SERVER_NOT_FOUND"`)
	}
}

func TestPutSecret_Is204AndEchoesNothing(t *testing.T) {
	svc := &stubService{}
	id := uuid.New()
	rec := do(newRouter(svc), http.MethodPut, "/mcp-servers/"+id.String()+"/secret", `{"value":"sk-abc"}`)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, id, svc.secretFor)
	require.Equal(t, "sk-abc", svc.secretValue)
}

func TestPutSecret_RejectsBadBodiesAndMapsErrors(t *testing.T) {
	id := uuid.New().String()
	router := newRouter(&stubService{})
	for _, body := range []string{`{"value":"x","extra":1}`, `not json`} {
		rec := do(router, http.MethodPut, "/mcp-servers/"+id+"/secret", body)
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
	}
	rec := do(newRouter(&stubService{err: errors.ErrMCPServerNotFound}), http.MethodPut, "/mcp-servers/"+id+"/secret", `{"value":"x"}`)
	require.Equal(t, http.StatusNotFound, rec.Code)
	rec = do(router, http.MethodPut, "/mcp-servers/not-a-uuid/secret", `{"value":"x"}`)
	require.Equal(t, http.StatusNotFound, rec.Code)
	rec = do(newRouter(&stubService{err: errors.ErrMCPAuthRequired}), http.MethodPut, "/mcp-servers/"+id+"/secret", `{"value":"x"}`)
	require.NotContains(t, rec.Body.String(), `"x"`)
}

func TestPutSecret_ControlCharactersAre400WithTheFieldAndNoEcho(t *testing.T) {
	// The real service rejects these before storing; the stub returns what it returns so the HTTP mapping is what is tested.
	id := uuid.New().String()
	secret := "line\r\nX-Evil: 1"
	body, err := json.Marshal(map[string]string{"value": secret})
	require.NoError(t, err)
	svc := &stubService{err: mcpmodel.ValidateSecretValue(secret)}
	rec := do(newRouter(svc), http.MethodPut, "/mcp-servers/"+id+"/secret", string(body))
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "VALIDATION_FAILED")
	require.Contains(t, rec.Body.String(), `"value"`)
	require.NotContains(t, rec.Body.String(), "X-Evil")
}
