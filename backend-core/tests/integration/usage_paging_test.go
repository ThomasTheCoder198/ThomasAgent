package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	usagecontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/controller"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

func TestUsageHTTP_BreakdownPagesAndOrgFilter(t *testing.T) {
	auth, _ := newAuthFixture(t)
	for _, org := range []string{"org-page-a", "org-page-b"} {
		seedReadyOrg(t, auth.pool, org)
	}
	user, issued, err := auth.Login(platformContext(t.Context()), ownerEmail, ownerPassword)
	require.NoError(t, err)
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	repo := usagerepository.NewUsageRepo()
	roles := []string{"chat.default", "chat.fast", "vision", "decision"}
	for index := 0; index < 5; index++ {
		_, err := repo.InsertEntry(t.Context(), auth.pool, usagemodel.Entry{CallKey: fmt.Sprintf("page-%d", index), TenantID: "org-page-a", Provider: "provider", ModelRef: fmt.Sprintf("model-%d", index), Role: roles[index%len(roles)], CostUSD: costPtr(1), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, CreatedAt: base.AddDate(0, 0, index)})
		require.NoError(t, err)
	}
	_, err = repo.InsertEntry(t.Context(), auth.pool, usagemodel.Entry{CallKey: "other-page", TenantID: "org-page-b", Provider: "other", ModelRef: "private-model", Role: "chat.default", CostUSD: costPtr(100), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, CreatedAt: base})
	require.NoError(t, err)
	agent, conversation, run := uuid.New(), uuid.New(), uuid.New()
	_, err = auth.pool.Exec(t.Context(), `INSERT INTO agents(id,tenant_id,name,kb_id) VALUES ($1,'org-page-a','Usage',$2)`, agent, uuid.New())
	require.NoError(t, err)
	_, err = auth.pool.Exec(t.Context(), `INSERT INTO conversations(id,tenant_id,agent_id,user_id) VALUES ($1,'org-page-a',$2,$3)`, conversation, agent, user.ID)
	require.NoError(t, err)
	_, err = auth.pool.Exec(t.Context(), `INSERT INTO runs(id,tenant_id,conversation_id,assistant_message_id,status,deadline_at) VALUES ($1,'org-page-a',$2,'answer','completed',$3)`, run, conversation, base.Add(time.Hour))
	require.NoError(t, err)
	for index := 0; index < 5; index++ {
		_, err = auth.pool.Exec(t.Context(), `INSERT INTO run_steps(run_id,step,tenant_id,kind,name,outcome,duration_ms,started_at) VALUES ($1,$2,'org-page-a','tool',$3,'success',1,$4)`, run, index+1, fmt.Sprintf("tool-%d", index), base)
		require.NoError(t, err)
	}
	svc := usageservice.NewUsageService(auth.pool, repo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return base })
	router := httpx.NewRouter(nil)
	mountUsageCollections(router.Group("", authmiddleware.RequireSession(auth, false)), usagecontroller.NewUsageController(usageservice.NewBreakdownService(svc), testListLimits))
	get := func(path string) *httptest.ResponseRecorder {
		return send(router, http.MethodGet, path, "", sessionHeaders(issued.Token, issued.CSRFToken))
	}
	const query = "?from=2026-11-01T00:00:00Z&to=2026-11-10T00:00:00Z&orgId=org-page-a"
	for group, expected := range map[string]int{"days": 5, "models": 5, "roles": 4, "tools": 5} {
		path := usageAPIPath + "/" + group + query
		rows := walkCollection(t, get, path)
		require.Len(t, rows, expected, group)
		require.NotContains(t, fmt.Sprint(rows), "private-model")
		require.Equal(t, http.StatusBadRequest, get(path+"&cursor=!!!").Code)
		require.Equal(t, http.StatusBadRequest, get(path+"&limit=0").Code)
		require.Equal(t, http.StatusUnauthorized, send(router, http.MethodGet, path, "", nil).Code)
	}
	// The main response keeps complete totals and pages each row array independently through one composite cursor.
	counts := map[string]int{"byDay": 0, "byModel": 0, "byRole": 0, "toolErrorRate": 0}
	cursor, pages := "", 0
	for ; pages < 10; pages++ {
		path := usageAPIPath + query + "&limit=2"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		response := get(path)
		require.Equal(t, http.StatusOK, response.Code)
		page := decodeData[map[string]any](t, response)
		require.Equal(t, float64(5), page["totalCostUsd"])
		for field := range counts {
			rows, _ := page[field].([]any)
			require.LessOrEqual(t, len(rows), 2, field)
			counts[field] += len(rows)
		}
		var envelope struct {
			Meta struct{ Page struct{ Cursor *string } }
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
		if envelope.Meta.Page.Cursor == nil {
			break
		}
		cursor = *envelope.Meta.Page.Cursor
	}
	require.Equal(t, map[string]int{"byDay": 5, "byModel": 5, "byRole": 4, "toolErrorRate": 5}, counts)
	require.Equal(t, 2, pages)
	require.Equal(t, http.StatusBadRequest, get(usageAPIPath+query+"&cursor=!!!").Code)
}
