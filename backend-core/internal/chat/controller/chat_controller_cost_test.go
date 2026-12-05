package controller_test

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// chatAs serves the chat route with the given principal in ctx, as RequireMember leaves it.
func chatAs(t *testing.T, chat *fakeChat, principal membermodel.Principal) *httptest.Server {
	t.Helper()
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	router.Use(func(c *gin.Context) {
		ctx := authmiddleware.WithUser(c.Request.Context(), authmodel.User{ID: principal.UserID, Kind: principal.Kind})
		c.Request = c.Request.WithContext(membermiddleware.WithPrincipal(ctx, principal))
		c.Next()
	})
	cfg := testHTTPConfig()
	router.POST("/orgs/:orgId/chat", controller.NewChatController(chat, cfg, cfg.MaxBodyBytes).HandleChat)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

// D12 for the live stream: the data-usage chunk loses costUsd for a member without usage.read and keeps it for the
// admin and a holder of usage.read. The text chunks pass through untouched.
func TestHandleChat_MemberStreamCarriesNoCost(t *testing.T) {
	cost := 0.0125
	events := func() []model.Event {
		return []model.Event{model.Usage{RunUsage: model.RunUsage{RunID: testRunID.String(), InputTokens: 12, OutputTokens: 3, CostUSD: &cost, ContextWindow: 8000}}, model.Finish{}}
	}
	withUsage, err := permission.Normalize([]string{string(permission.ChatUse), string(permission.UsageRead)})
	require.NoError(t, err)
	chatOnly, err := permission.Normalize([]string{string(permission.ChatUse)})
	require.NoError(t, err)
	user := uuid.New()

	for name, tc := range map[string]struct {
		principal membermodel.Principal
		wantCost  bool
	}{
		"member without usage.read": {membermodel.Principal{UserID: user, Kind: authmodel.KindMember, Permissions: chatOnly}, false},
		"member with usage.read":    {membermodel.Principal{UserID: user, Kind: authmodel.KindMember, Permissions: withUsage}, true},
		"platform admin":            {membermodel.Principal{UserID: user, Kind: authmodel.KindPlatformAdmin}, true},
	} {
		t.Run(name, func(t *testing.T) {
			server := chatAs(t, &fakeChat{events: events()}, tc.principal)

			res := post(t, server.URL+"/orgs/o/chat", submitBody, "")
			defer res.Body.Close()
			body := readAll(t, res)

			require.Contains(t, body, `"data-usage"`)
			require.Contains(t, body, `"inputTokens":12`, "tokens stay")
			if tc.wantCost {
				require.Contains(t, body, `"costUsd":0.0125`)
			} else {
				require.NotContains(t, body, "costUsd")
			}
		})
	}
}
