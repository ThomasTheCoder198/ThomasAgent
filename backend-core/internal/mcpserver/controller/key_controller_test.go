package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const testSecret = "mcp_ABCDEFGHIJKLMNOPQRSTUVWXYZabcdef"

type stubKeys struct {
	view      model.KeyView
	page      pagination.Page[model.KeyView]
	err       error
	gotAgent  uuid.UUID
	gotKey    uuid.UUID
	gotInput  model.KeyInput
	gotPatch  model.KeyPatch
	gotParams pagination.Params
}

func (s *stubKeys) List(_ context.Context, agent uuid.UUID, p pagination.Params) (pagination.Page[model.KeyView], error) {
	s.gotAgent, s.gotParams = agent, p
	return s.page, s.err
}

func (s *stubKeys) Create(_ context.Context, agent uuid.UUID, in model.KeyInput) (model.KeyView, string, error) {
	s.gotAgent, s.gotInput = agent, in
	return s.view, testSecret, s.err
}

func (s *stubKeys) Update(_ context.Context, agent, key uuid.UUID, p model.KeyPatch) (model.KeyView, error) {
	s.gotAgent, s.gotKey, s.gotPatch = agent, key, p
	return s.view, s.err
}

func (s *stubKeys) Revoke(_ context.Context, agent, key uuid.UUID) (model.KeyView, error) {
	s.gotAgent, s.gotKey = agent, key
	return s.view, s.err
}

func newRouter(svc *stubKeys, enabled bool) *gin.Engine {
	router := httpx.NewRouter(nil)
	c := NewMCPKeyController(svc, KeyControllerParams{MaxBodyBytes: 1 << 10, Limits: pagination.Limits{Default: 10, Max: 20},
		PublicOrigin: "http://localhost:8086/", Enabled: enabled})
	base := "/api/v1/orgs/:orgId/agents/:agentId/mcp-keys"
	router.GET(base, c.HandleListKeys)
	router.POST(base, c.HandleCreateKey)
	router.PATCH(base+"/:keyId", c.HandleUpdateKey)
	router.POST(base+"/:keyId/revoke", c.HandleRevokeKey)
	return router
}

func do(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func sampleView() model.KeyView {
	rate := 30
	at := time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)
	return model.KeyView{Status: model.KeyActive, CallsToday: 3, SpendTodayUSD: 0.12, Key: model.Key{
		ID: uuid.New(), AgentID: uuid.New(), TenantID: "org-a", Name: "Claude Code", Prefix: "mcp_ABCD", RatePerMinute: &rate, CreatedAt: at}}
}

func keyPath(agent uuid.UUID) string {
	return "/api/v1/orgs/org-a/agents/" + agent.String() + "/mcp-keys"
}

func TestKeyController_CreateIs201WithSecret(t *testing.T) {
	svc := &stubKeys{view: sampleView()}
	agent := uuid.New()
	rec := do(newRouter(svc, true), http.MethodPost, keyPath(agent), `{"name":"Claude Code","ratePerMinute":30,"dailyCapUsd":5}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var body struct {
		Data struct {
			Key         map[string]any `json:"key"`
			Secret      string         `json:"secret"`
			EndpointURL string         `json:"endpointUrl"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, testSecret, body.Data.Secret)
	require.Equal(t, "http://localhost:8086/mcp/v1/agents/"+agent.String(), body.Data.EndpointURL)
	require.Equal(t, "mcp_ABCD", body.Data.Key["keyPrefix"])
	require.NotContains(t, body.Data.Key, "secret")
	require.Equal(t, agent, svc.gotAgent)
	require.Equal(t, "Claude Code", svc.gotInput.Name)
	require.Equal(t, 30, *svc.gotInput.RatePerMinute)
	require.Equal(t, 5.0, *svc.gotInput.DailyCapUSD)
}

func TestKeyController_ListHidesSecret(t *testing.T) {
	view := sampleView()
	svc := &stubKeys{page: pagination.Page[model.KeyView]{Items: []model.KeyView{view}, NextCursor: "next"}}
	agent := uuid.New()
	rec := do(newRouter(svc, false), http.MethodGet, keyPath(agent)+"?limit=5&cursor=abc", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "secret")
	require.NotContains(t, rec.Body.String(), "keyHash")
	var body struct {
		Data struct {
			Items         []map[string]any `json:"items"`
			EndpointURL   string           `json:"endpointUrl"`
			ServerEnabled bool             `json:"serverEnabled"`
		} `json:"data"`
		Meta struct {
			Page struct {
				Limit  int     `json:"limit"`
				Cursor *string `json:"cursor"`
			} `json:"page"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Data.Items, 1)
	require.False(t, body.Data.ServerEnabled)
	require.Equal(t, "http://localhost:8086/mcp/v1/agents/"+agent.String(), body.Data.EndpointURL)
	require.Equal(t, "next", *body.Meta.Page.Cursor)
	require.Equal(t, pagination.Params{Cursor: "abc", Limit: 5}, svc.gotParams)
	require.Equal(t, "active", body.Data.Items[0]["status"])
	require.EqualValues(t, 3, body.Data.Items[0]["callsToday"])
}

func TestKeyController_EmptyListIsArray(t *testing.T) {
	rec := do(newRouter(&stubKeys{page: pagination.Page[model.KeyView]{}}, true), http.MethodGet, keyPath(uuid.New()), "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"items":[]`)
}

func TestKeyController_PatchTellsNullFromAbsent(t *testing.T) {
	svc := &stubKeys{view: sampleView()}
	agent, key := uuid.New(), uuid.New()
	rec := do(newRouter(svc, true), http.MethodPatch, keyPath(agent)+"/"+key.String(), `{"ratePerMinute":null,"dailyCapUsd":2.5}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, key, svc.gotKey)
	require.Nil(t, svc.gotPatch.Name)
	require.True(t, svc.gotPatch.RatePerMinute.Present)
	require.Nil(t, svc.gotPatch.RatePerMinute.Value)
	require.True(t, svc.gotPatch.DailyCapUSD.Present)
	require.Equal(t, 2.5, *svc.gotPatch.DailyCapUSD.Value)
	require.False(t, svc.gotPatch.ExpiresAt.Present)

	rec = do(newRouter(svc, true), http.MethodPatch, keyPath(agent)+"/"+key.String(), `{}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, "an empty patch changes nothing and is refused")
}

func TestKeyController_RevokeAndErrors(t *testing.T) {
	svc := &stubKeys{view: sampleView()}
	agent, key := uuid.New(), uuid.New()
	rec := do(newRouter(svc, true), http.MethodPost, keyPath(agent)+"/"+key.String()+"/revoke", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, key, svc.gotKey)

	svc.err = errors.ErrMCPKeyNotFound
	require.Equal(t, http.StatusNotFound, do(newRouter(svc, true), http.MethodPost, keyPath(agent)+"/"+key.String()+"/revoke", "").Code)

	svc.err = errors.ErrMCPKeyLimitReached
	require.Equal(t, http.StatusConflict, do(newRouter(svc, true), http.MethodPost, keyPath(agent), `{"name":"x"}`).Code)

	// A malformed id is "not found" like a missing one.
	require.Equal(t, http.StatusNotFound, do(newRouter(svc, true), http.MethodPost, "/api/v1/orgs/org-a/agents/nope/mcp-keys/"+key.String()+"/revoke", "").Code)
	require.Equal(t, http.StatusNotFound, do(newRouter(svc, true), http.MethodPatch, keyPath(agent)+"/nope", `{"name":"x"}`).Code)

	// Unknown JSON fields (a client trying to send a secret or hash) are refused.
	svc.err = nil
	require.Equal(t, http.StatusBadRequest, do(newRouter(svc, true), http.MethodPost, keyPath(agent), `{"name":"x","secret":"mcp_x"}`).Code)
}
