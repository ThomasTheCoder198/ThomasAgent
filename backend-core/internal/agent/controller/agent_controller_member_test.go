package controller_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	testBodyLimit = 1 << 20
	pinnedRole    = "chat.default"
)

// agentStub answers every call with one Agent that pins a model, and counts the writes that reached it.
type agentStub struct {
	pinned uuid.UUID
	writes int
}

func (a *agentStub) agent() model.Agent {
	return model.Agent{ID: uuid.New(), Name: "A", KBID: uuid.New(), EffectiveChatModel: "GPT Test",
		ModelOverrides: map[llmmodel.Role]uuid.UUID{llmmodel.RoleChatDefault: a.pinned}}
}

func (a *agentStub) List(context.Context, pagination.Params, string) (pagination.Page[model.Agent], error) {
	return pagination.Page[model.Agent]{Items: []model.Agent{a.agent()}}, nil
}
func (a *agentStub) ListAll(context.Context) ([]model.Agent, error)      { return nil, nil }
func (a *agentStub) Get(context.Context, uuid.UUID) (model.Agent, error) { return a.agent(), nil }
func (a *agentStub) Delete(context.Context, uuid.UUID) error             { return nil }
func (a *agentStub) Create(context.Context, model.AgentInput) (model.Agent, error) {
	a.writes++
	return a.agent(), nil
}
func (a *agentStub) Update(context.Context, uuid.UUID, model.AgentPatch) (model.Agent, error) {
	a.writes++
	return a.agent(), nil
}

func serveAgents(t *testing.T, kind authmodel.Kind, stub *agentStub, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	ctl := controller.NewAgentController(stub, testBodyLimit, pagination.Limits{Default: 10, Max: 50})
	engine.Use(func(c *gin.Context) {
		principal := membermodel.Principal{UserID: uuid.New(), Kind: kind}
		c.Request = c.Request.WithContext(membermiddleware.WithPrincipal(c.Request.Context(), principal))
	})
	engine.GET("/agents", ctl.HandleListAgents)
	engine.POST("/agents", ctl.HandleCreateAgent)
	engine.GET("/agents/:agentId", ctl.HandleGetAgent)
	engine.PATCH("/agents/:agentId", ctl.HandleUpdateAgent)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func TestAgents_MemberModelOverridesForbidden(t *testing.T) {
	pin := uuid.New().String()
	create := `{"name":"A","kbId":"` + uuid.New().String() + `","modelOverrides":{"` + pinnedRole + `":"` + pin + `"}}`
	patch := `{"modelOverrides":{"` + pinnedRole + `":"` + pin + `"}}`
	clear := `{"modelOverrides":{"` + pinnedRole + `":null}}`
	agentPath := "/agents/" + uuid.New().String()

	for name, tc := range map[string]struct{ method, path, body string }{
		"create with a pin":    {http.MethodPost, "/agents", create},
		"patch with a pin":     {http.MethodPatch, agentPath, patch},
		"patch removing a pin": {http.MethodPatch, agentPath, clear},
	} {
		t.Run("member "+name, func(t *testing.T) {
			stub := &agentStub{pinned: uuid.New()}
			rec := serveAgents(t, authmodel.KindMember, stub, tc.method, tc.path, tc.body)

			require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), `"FORBIDDEN"`)
			require.Contains(t, rec.Body.String(), `"modelOverrides"`, "the refused field is named")
			require.Zero(t, stub.writes, "nothing reached the service")
		})
	}

	t.Run("an empty map is allowed for a member", func(t *testing.T) {
		stub := &agentStub{pinned: uuid.New()}
		rec := serveAgents(t, authmodel.KindMember, stub, http.MethodPatch, agentPath, `{"name":"B","modelOverrides":{}}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, 1, stub.writes)

		rec = serveAgents(t, authmodel.KindMember, stub, http.MethodPost, "/agents", `{"name":"A","kbId":"`+uuid.New().String()+`","modelOverrides":{}}`)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	})

	t.Run("the admin may pin a model", func(t *testing.T) {
		stub := &agentStub{pinned: uuid.New()}
		rec := serveAgents(t, authmodel.KindPlatformAdmin, stub, http.MethodPatch, agentPath, patch)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, 1, stub.writes)
	})
}

// A member never sees which model id an Agent pins per role; the admin does. Everyone sees the effective model's name.
func TestAgents_EffectiveChatModelReturned(t *testing.T) {
	stub := &agentStub{pinned: uuid.New()}
	for name, kind := range map[string]authmodel.Kind{"member": authmodel.KindMember, "admin": authmodel.KindPlatformAdmin} {
		t.Run(name, func(t *testing.T) {
			for _, path := range []string{"/agents/" + uuid.New().String(), "/agents"} {
				rec := serveAgents(t, kind, stub, http.MethodGet, path, "")
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.Contains(t, rec.Body.String(), `"effectiveChatModel":{"displayName":"GPT Test"}`)
				if kind == authmodel.KindMember {
					require.NotContains(t, rec.Body.String(), stub.pinned.String(), "a member never receives the pinned model id")
					require.Contains(t, rec.Body.String(), `"modelOverrides":{}`)
				} else {
					require.Contains(t, rec.Body.String(), stub.pinned.String())
				}
			}
		})
	}
}
