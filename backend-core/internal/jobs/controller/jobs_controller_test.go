package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

var testLimits = pagination.Limits{Default: 7, Max: 9}

var testActor = uuid.MustParse("3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21")

type replayCall struct {
	actor     uuid.UUID
	source    string
	selection model.ReplaySelection
}

type fakeService struct {
	replays  []replayCall
	discards [][3]string
	err      error
	listed   []listedCall
	next     string
}

type listedCall struct {
	params pagination.Params
	source string
}

func (f *fakeService) List(_ context.Context, params pagination.Params, source string) ([]model.SourceList, error) {
	f.listed = append(f.listed, listedCall{params, source})
	if f.next != "" {
		return []model.SourceList{{Source: source, Status: model.SourceStatusOK, NextCursor: f.next}}, f.err
	}
	return nil, f.err
}

func (f *fakeService) Replay(_ context.Context, actor uuid.UUID, source string, selection model.ReplaySelection) (int, error) {
	f.replays = append(f.replays, replayCall{actor, source, selection})
	return 3, f.err
}

func (f *fakeService) Discard(_ context.Context, actor uuid.UUID, source, entryID string) error {
	f.discards = append(f.discards, [3]string{actor.String(), source, entryID})
	return f.err
}

func (f *fakeService) IngestSummary(context.Context) (model.IngestSummary, error) {
	return model.IngestSummary{}, f.err
}

func newRouter(t *testing.T, service *fakeService, signedIn bool) *gin.Engine {
	t.Helper()
	controller := NewJobsController(service, 1<<10, testLimits)
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(nil))
	router.Use(func(ctx *gin.Context) {
		if signedIn {
			ctx.Request = ctx.Request.WithContext(authmiddleware.WithUser(ctx.Request.Context(), authmodel.User{ID: testActor}))
		}
		ctx.Next()
	})
	router.GET(DeadLettersPath, controller.HandleListDeadLetters)
	router.POST(ReplayDeadLettersPath, controller.HandleReplayDeadLetters)
	router.DELETE(DeadLetterPath, controller.HandleDiscardDeadLetter)
	router.GET(IngestSummaryPath, controller.HandleGetIngestSummary)
	return router
}

func do(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

const jobsPath = "/api/v1/orgs/org-a/jobs/dead-letters"

func TestJobsController_ReplayMapsTheBodyToASelection(t *testing.T) {
	service := &fakeService{}
	router := newRouter(t, service, true)
	for _, body := range []string{
		`{"source":"ragx:thomas.ingest.requested","entryIds":null}`,
		`{"source":"ragx:thomas.ingest.requested","entryIds":[]}`,
		`{"source":"ragx:thomas.ingest.requested","entryIds":["1-0","2-0"]}`,
	} {
		res := do(router, http.MethodPost, jobsPath+"/replay", body)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		require.Contains(t, res.Body.String(), `"replayed":3`)
	}
	require.Equal(t, []replayCall{
		{testActor, "ragx:thomas.ingest.requested", model.ReplaySelection{All: true}},
		{testActor, "ragx:thomas.ingest.requested", model.ReplaySelection{EntryIDs: []string{}}},
		{testActor, "ragx:thomas.ingest.requested", model.ReplaySelection{EntryIDs: []string{"1-0", "2-0"}}},
	}, service.replays, "null is 'all', [] is none, a list is exactly those; the actor is the session user")
}

func TestJobsController_ReplayRejectsABodyThatIsNotComplete(t *testing.T) {
	service := &fakeService{}
	router := newRouter(t, service, true)
	for _, body := range []string{
		`{"source":"ragx:thomas.ingest.requested"}`, `{"entryIds":null}`, `{"source":"","entryIds":null}`,
		`{"source":"ragx:thomas.ingest.requested","entryIds":"all"}`, `{"source":"ragx:thomas.ingest.requested","entryIds":[1]}`,
		`{"source":"ragx:thomas.ingest.requested","entryIds":null,"orgId":"org-b"}`,
	} {
		res := do(router, http.MethodPost, jobsPath+"/replay", body)
		require.Equal(t, http.StatusBadRequest, res.Code, body)
	}
	require.Empty(t, service.replays)
}

func TestJobsController_DiscardTakesTheSourceAndEntryFromThePathAndAnswers204(t *testing.T) {
	service := &fakeService{}
	router := newRouter(t, service, true)

	res := do(router, http.MethodDelete, jobsPath+"/core:chat.runs/1792599932949-0", "")

	require.Equal(t, http.StatusNoContent, res.Code)
	require.Empty(t, res.Body.String())
	require.Equal(t, [][3]string{{testActor.String(), "core:chat.runs", "1792599932949-0"}}, service.discards)

	service.err = errors.ErrDeadLetterNotFound
	res = do(router, http.MethodDelete, jobsPath+"/core:chat.runs/9-9", "")
	require.Equal(t, http.StatusNotFound, res.Code)
	require.Contains(t, res.Body.String(), "DEAD_LETTER_NOT_FOUND")
}

func TestJobsController_WritesNeedASessionUser(t *testing.T) {
	service := &fakeService{}
	router := newRouter(t, service, false)
	require.Equal(t, http.StatusUnauthorized, do(router, http.MethodDelete, jobsPath+"/core:chat.runs/1-0", "").Code)
	require.Equal(t, http.StatusUnauthorized, do(router, http.MethodPost, jobsPath+"/replay", `{"source":"ragx:thomas.ingest.requested","entryIds":null}`).Code)
	require.Empty(t, service.discards)
	require.Empty(t, service.replays)
}

func TestJobsController_ListAndSummaryAnswerTheSharedFormat(t *testing.T) {
	router := newRouter(t, &fakeService{}, true)
	list := do(router, http.MethodGet, jobsPath, "")
	require.Equal(t, http.StatusOK, list.Code)
	require.Contains(t, list.Body.String(), `"data":[]`, "an empty answer is [], never null")
	summary := do(router, http.MethodGet, "/api/v1/orgs/org-a/jobs/ingest-summary", "")
	require.Equal(t, http.StatusOK, summary.Code)
	require.Contains(t, summary.Body.String(), `"byStatus":{}`)
	require.Contains(t, summary.Body.String(), `"oldestPendingAt":null`)
}

func TestJobsController_ListPagesOneSourceAndRefusesBadPaging(t *testing.T) {
	service := &fakeService{next: "cur-2"}
	router := newRouter(t, service, true)

	res := do(router, http.MethodGet, jobsPath+"?source=core:chat.runs&limit=3&cursor=cur-1", "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, listedCall{pagination.Params{Cursor: "cur-1", Limit: 3}, "core:chat.runs"}, service.listed[0])
	require.Contains(t, res.Body.String(), `"page":{"cursor":"cur-2","limit":3}`, "meta.page carries the one source's next cursor")
	require.Contains(t, res.Body.String(), `"nextCursor":"cur-2"`)

	grouped := do(router, http.MethodGet, jobsPath, "")
	require.Equal(t, http.StatusOK, grouped.Code)
	require.Equal(t, listedCall{pagination.Params{Limit: 7}, ""}, service.listed[1], "the default limit applies per source")
	require.Contains(t, grouped.Body.String(), `"page":{"cursor":null,"limit":7}`)

	require.Equal(t, http.StatusBadRequest, do(router, http.MethodGet, jobsPath+"?limit=10", "").Code, "above the configured maximum")
	require.Len(t, service.listed, 2, "a bad limit never reaches the service")
}
