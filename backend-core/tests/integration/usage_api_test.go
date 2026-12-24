package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/util"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagecontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/controller"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const usageAPIPath = "/api/v1/usage"

type usageTimezonePool struct{ *pgxpool.Pool }

func (p usageTimezonePool) BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error) {
	tx, err := p.Pool.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SET LOCAL TIME ZONE 'Asia/Ho_Chi_Minh'`); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

var _ interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
} = usageTimezonePool{}

func TestUsageAPI_Aggregates(t *testing.T) {
	auth, _ := newAuthFixture(t)
	seedReadyOrg(t, auth.pool, "org-a")
	seedReadyOrg(t, auth.pool, "org-b")
	userID := seedUser(t, auth.pool, "usage-owner@example.test")
	usageRepo := usagerepository.NewUsageRepo()
	day1 := time.Date(2026, 10, 20, 2, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 10, 21, 3, 0, 0, 0, time.UTC)
	entries := []usagemodel.Entry{
		{CallKey: "usage-a1", TenantID: "org-a", Provider: "p1", ModelRef: "m1", Role: "chat", CostUSD: costPtr(1.25), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, InputTokens: 10, OutputTokens: 20, DurationMS: 100, CreatedAt: day1},
		{CallKey: "usage-a2", TenantID: "org-a", Provider: "p1", ModelRef: "m1", Role: "router", CostUSD: costPtr(0.75), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeError, InputTokens: 30, OutputTokens: 40, DurationMS: 300, CreatedAt: day1.Add(time.Hour)},
		{CallKey: "usage-b1", TenantID: "org-b", Provider: "p2", ModelRef: "m2", Role: "chat", CostUSD: costPtr(2), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, InputTokens: 50, OutputTokens: 60, DurationMS: 200, CreatedAt: day2},
		{CallKey: "usage-b2", TenantID: "org-b", Provider: "p2", ModelRef: "m2", Role: "title", CostSource: usagemodel.CostSourceUnknown, Outcome: usagemodel.OutcomeSuccess, InputTokens: 5, OutputTokens: 6, DurationMS: 400, CreatedAt: day2.Add(time.Hour)},
	}
	for _, entry := range entries {
		_, err := usageRepo.InsertEntry(t.Context(), auth.pool, entry)
		require.NoError(t, err)
	}
	runID := uuid.New()
	agentID, conversationID := uuid.New(), uuid.New()
	_, err := auth.pool.Exec(t.Context(), `INSERT INTO agents (id, tenant_id, name, kb_id) VALUES ($1,'org-a','usage-agent',$2)`, agentID, uuid.NewString())
	require.NoError(t, err)
	_, err = auth.pool.Exec(t.Context(), `INSERT INTO conversations (id,tenant_id,agent_id,user_id) VALUES ($1,'org-a',$2,$3)`, conversationID, agentID, userID)
	require.NoError(t, err)
	_, err = auth.pool.Exec(t.Context(), `INSERT INTO runs (id,tenant_id,conversation_id,assistant_message_id,status,deadline_at) VALUES ($1,'org-a',$2,'assistant','completed',$3)`, runID, conversationID, day2.Add(time.Hour))
	require.NoError(t, err)
	for i, outcome := range []string{"success", "success", "error"} {
		_, err = auth.pool.Exec(t.Context(), `INSERT INTO run_steps (run_id,step,tenant_id,kind,name,outcome,duration_ms,started_at) VALUES ($1,$2,'org-a','tool','kb_search',$3,1,$4)`, runID, i+1, outcome, day2.Add(time.Duration(i)*time.Minute))
		require.NoError(t, err)
	}
	svc := usageservice.NewUsageService(auth.pool, usageRepo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return day2 })
	ctrl := usagecontroller.NewUsageController(usageservice.NewBreakdownService(svc), testListLimits)
	router := httpx.NewRouter(nil)
	session := router.Group("", authmiddleware.RequireSession(auth, false))
	mountUsageCollections(session, ctrl)
	_, issued, err := auth.Login(orgContext(tenant.PlatformID), ownerEmail, ownerPassword)
	require.NoError(t, err)
	headers := map[string]string{"Cookie": authutil.SessionCookie + "=" + issued.Token}
	request := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return usageViewResponse(t, router, req, rec)
	}
	from, to := "2026-10-20T00:00:00Z", "2026-10-22T00:00:00Z"
	response := request(fmt.Sprintf("%s?from=%s&to=%s", usageAPIPath, from, to))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct {
		Data struct {
			TotalCostUSD  float64 `json:"totalCostUsd"`
			UnpricedCalls int64   `json:"unpricedCalls"`
			ByDay         []struct {
				Day          string  `json:"day"`
				CostUSD      float64 `json:"costUsd"`
				InputTokens  int64   `json:"inputTokens"`
				OutputTokens int64   `json:"outputTokens"`
				Calls        int64   `json:"calls"`
			} `json:"byDay"`
			ByModel []struct {
				Provider   string  `json:"provider"`
				ModelRef   string  `json:"modelRef"`
				CostUSD    float64 `json:"costUsd"`
				Calls      int64   `json:"calls"`
				ErrorCalls int64   `json:"errorCalls"`
				P95        int64   `json:"p95DurationMs"`
			} `json:"byModel"`
			ByRole []struct {
				Role    string  `json:"role"`
				CostUSD float64 `json:"costUsd"`
				Calls   int64   `json:"calls"`
			} `json:"byRole"`
			Tools []struct {
				Tool   string `json:"tool"`
				Calls  int64  `json:"calls"`
				Errors int64  `json:"errors"`
			} `json:"toolErrorRate"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, 4.0, body.Data.TotalCostUSD)
	require.EqualValues(t, 1, body.Data.UnpricedCalls)
	require.Len(t, body.Data.ByDay, 2)
	require.Equal(t, "2026-10-20T00:00:00Z", body.Data.ByDay[0].Day)
	require.Equal(t, 2.0, body.Data.ByDay[0].CostUSD)
	require.EqualValues(t, 40, body.Data.ByDay[0].InputTokens)
	require.EqualValues(t, 60, body.Data.ByDay[0].OutputTokens)
	require.EqualValues(t, 2, body.Data.ByDay[0].Calls)
	require.Equal(t, "2026-10-21T00:00:00Z", body.Data.ByDay[1].Day)
	require.Equal(t, 2.0, body.Data.ByDay[1].CostUSD)
	require.EqualValues(t, 55, body.Data.ByDay[1].InputTokens)
	require.EqualValues(t, 66, body.Data.ByDay[1].OutputTokens)
	require.EqualValues(t, 2, body.Data.ByDay[1].Calls)
	require.Len(t, body.Data.ByModel, 2)
	require.Equal(t, 2.0, body.Data.ByModel[0].CostUSD)
	require.EqualValues(t, 2, body.Data.ByModel[0].Calls)
	require.EqualValues(t, 1, body.Data.ByModel[0].ErrorCalls)
	require.Equal(t, int64(290), body.Data.ByModel[0].P95, "P95 of [100,300] is 290 ms")
	require.Equal(t, 2.0, body.Data.ByModel[1].CostUSD)
	require.EqualValues(t, 2, body.Data.ByModel[1].Calls)
	require.Zero(t, body.Data.ByModel[1].ErrorCalls)
	require.Equal(t, int64(390), body.Data.ByModel[1].P95)
	require.Equal(t, []struct {
		Role    string  `json:"role"`
		CostUSD float64 `json:"costUsd"`
		Calls   int64   `json:"calls"`
	}{{"chat", 3.25, 2}, {"router", .75, 1}, {"title", 0, 1}}, body.Data.ByRole)
	require.Equal(t, []struct {
		Tool   string `json:"tool"`
		Calls  int64  `json:"calls"`
		Errors int64  `json:"errors"`
	}{{"kb_search", 3, 1}}, body.Data.Tools)
	orgResponse := request(fmt.Sprintf("%s?from=%s&to=%s&orgId=org-a", usageAPIPath, from, to))
	require.Equal(t, http.StatusOK, orgResponse.Code, orgResponse.Body.String())
	require.NoError(t, json.Unmarshal(orgResponse.Body.Bytes(), &body))
	require.Equal(t, 2.0, body.Data.TotalCostUSD)
	require.Zero(t, body.Data.UnpricedCalls)
	require.Len(t, body.Data.ByModel, 1)
	orgBResponse := request(fmt.Sprintf("%s?from=%s&to=%s&orgId=org-b", usageAPIPath, from, to))
	require.Equal(t, http.StatusOK, orgBResponse.Code, orgBResponse.Body.String())
	require.NoError(t, json.Unmarshal(orgBResponse.Body.Bytes(), &body))
	require.Empty(t, body.Data.Tools)
}

func TestUsageAPI_RequiresSession(t *testing.T) {
	router := httpx.NewRouter(nil)
	auth, _ := newAuthFixture(t)
	ctrl := usagecontroller.NewUsageController(usageservice.NewBreakdownService(usageservice.NewUsageService(auth.pool, usagerepository.NewUsageRepo(), config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, time.Now)), testListLimits)
	mountUsageCollections(router.Group("", authmiddleware.RequireSession(auth, false)), ctrl)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, usageAPIPath, nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
}

func TestUsageAPI_DayBucketsIgnoreSessionTimeZone(t *testing.T) {
	auth, _ := newAuthFixture(t)
	seedReadyOrg(t, auth.pool, "org-zone")
	seedUser(t, auth.pool, "usage-zone@example.test")
	repo := usagerepository.NewUsageRepo()
	dayN := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	for _, entry := range []usagemodel.Entry{
		{CallKey: "usage-zone-n", TenantID: "org-zone", Provider: "p", ModelRef: "m", Role: "chat", CostUSD: costPtr(1.25), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, CreatedAt: dayN.Add(23*time.Hour + 30*time.Minute)},
		{CallKey: "usage-zone-n1", TenantID: "org-zone", Provider: "p", ModelRef: "m", Role: "chat", CostUSD: costPtr(2.5), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, CreatedAt: dayN.AddDate(0, 0, 1).Add(30 * time.Minute)},
	} {
		_, err := repo.InsertEntry(t.Context(), auth.pool, entry)
		require.NoError(t, err)
	}
	svc := usageservice.NewUsageService(usageTimezonePool{auth.pool}, repo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return dayN })
	router := httpx.NewRouter(nil)
	mountUsageCollections(router.Group("", authmiddleware.RequireSession(auth, false)), usagecontroller.NewUsageController(usageservice.NewBreakdownService(svc), testListLimits))
	_, issued, err := auth.Login(orgContext(tenant.PlatformID), ownerEmail, ownerPassword)
	require.NoError(t, err)
	request := func(from, to time.Time) *httptest.ResponseRecorder {
		path := fmt.Sprintf("%s?from=%s&to=%s&orgId=org-zone", usageAPIPath, from.Format(time.RFC3339), to.Format(time.RFC3339))
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: authutil.SessionCookie, Value: issued.Token})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return usageViewResponse(t, router, req, rec)
	}
	decode := func(rec *httptest.ResponseRecorder) []struct {
		Day   string  `json:"day"`
		Cost  float64 `json:"costUsd"`
		Calls int64   `json:"calls"`
	} {
		var result struct {
			Data struct {
				ByDay []struct {
					Day   string  `json:"day"`
					Cost  float64 `json:"costUsd"`
					Calls int64   `json:"calls"`
				} `json:"byDay"`
			} `json:"data"`
		}
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		return result.Data.ByDay
	}
	full := decode(request(dayN, dayN.AddDate(0, 0, 2)))
	require.Equal(t, []struct {
		Day   string  `json:"day"`
		Cost  float64 `json:"costUsd"`
		Calls int64   `json:"calls"`
	}{{"2026-10-20T00:00:00Z", 1.25, 1}, {"2026-10-21T00:00:00Z", 2.5, 1}}, full)
	firstDay := decode(request(dayN, dayN.AddDate(0, 0, 1)))
	require.Equal(t, []struct {
		Day   string  `json:"day"`
		Cost  float64 `json:"costUsd"`
		Calls int64   `json:"calls"`
	}{{"2026-10-20T00:00:00Z", 1.25, 1}}, firstDay)
}

func TestUsageAPI_RangeIsHalfOpenAtBothBounds(t *testing.T) {
	auth, _ := newAuthFixture(t)
	seedReadyOrg(t, auth.pool, "org-bounds")
	repo := usagerepository.NewUsageRepo()
	from := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	for _, entry := range []usagemodel.Entry{
		{CallKey: "usage-bound-from", TenantID: "org-bounds", Provider: "p", ModelRef: "m", Role: "chat", CostUSD: costPtr(3), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, CreatedAt: from},
		{CallKey: "usage-bound-to", TenantID: "org-bounds", Provider: "p", ModelRef: "m", Role: "chat", CostUSD: costPtr(7), CostSource: usagemodel.CostSourceProvider, Outcome: usagemodel.OutcomeSuccess, CreatedAt: to},
	} {
		_, err := repo.InsertEntry(t.Context(), auth.pool, entry)
		require.NoError(t, err)
	}
	svc := usageservice.NewUsageService(auth.pool, repo, config.UsageConfig{DefaultRangeDays: 30, MaxRangeDays: 92}, func() time.Time { return from })
	router := httpx.NewRouter(nil)
	mountUsageCollections(router.Group("", authmiddleware.RequireSession(auth, false)), usagecontroller.NewUsageController(usageservice.NewBreakdownService(svc), testListLimits))
	_, issued, err := auth.Login(orgContext(tenant.PlatformID), ownerEmail, ownerPassword)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("%s?from=%s&to=%s&orgId=org-bounds", usageAPIPath, from.Format(time.RFC3339), to.Format(time.RFC3339)), nil)
	req.AddCookie(&http.Cookie{Name: authutil.SessionCookie, Value: issued.Token})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	rec = usageViewResponse(t, router, req, rec)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result struct {
		Data struct {
			Total float64 `json:"totalCostUsd"`
			ByDay []struct {
				Calls int64 `json:"calls"`
			} `json:"byDay"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Equal(t, 3.0, result.Data.Total)
	require.Len(t, result.Data.ByDay, 1)
	require.EqualValues(t, 1, result.Data.ByDay[0].Calls)
}
