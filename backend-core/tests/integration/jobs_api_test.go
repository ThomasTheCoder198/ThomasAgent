package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	jobscontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/controller"
	jobsservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	jobsBase         = "/api/v1/orgs/%s/jobs/"
	jobsPageLimit    = 5
	jobsCoreSource   = "core:chat.runs"
	jobsCoreStream   = "chat.runs"
	jobsIngestSource = "ragx:thomas.ingest.requested"
	jobsPurgeSource  = "ragx:thomas.kb.purge.requested"
	jobsOrgA         = "org-a"
	jobsOrgB         = "org-b"
	jobsRagxEntry    = "1792599932949-0"
	jobsSecretCause  = "dial tcp 10.9.8.7:5432: password authentication failed for user thomas"
	jobsSecretText   = "nội dung tài liệu bí mật"
	jobsRunID        = "6b1e2a3c-0d4f-4a5b-9c8d-7e6f5a4b3c2d"
	jobsConvID       = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	jobsUserIDInJob  = "9f8e7d6c-5b4a-4392-8180-7a6b5c4d3e2f"
)

// jobsFixture is the Jobs API as cmd/core mounts it behind RequireOrg (a header-free stub sets the tenant from the
// path and the session user), over a real Redis for core's dead letters, a real Postgres for the audit rows and a fake
// ragx that verifies the App token.
type jobsFixture struct {
	router *gin.Engine
	redis  *redis.Client
	pool   *pgxpool.Pool
	ragx   *fakeRagx
	logs   *bytes.Buffer
	user   uuid.UUID
}

func newJobsFixture(t *testing.T) *jobsFixture {
	t.Helper()
	f := &jobsFixture{redis: redistest.Start(t), pool: pgtest.Start(t), ragx: newFakeRagx(t), logs: &bytes.Buffer{}}
	f.user = seedUser(t, f.pool, "owner@test.local")
	log := logger(t, f.logs)
	service := jobsservice.NewDeadLetterService(f.pool, platformjobs.NewDeadLetters(f.redis, jobsPageLimit), f.ragx.caller(t, f.logs))
	controller := jobscontroller.NewJobsController(service, testMaxBodyBytes, pagination.Limits{Default: jobsPageLimit, Max: jobsPageLimit})
	f.router = httpx.NewRouter(httpx.NewSlogErrorLogger(log), httpx.LogAccess(log))
	f.router.Use(func(ctx *gin.Context) { // stands in for RequireSession and RequireOrg
		ctx.Request = ctx.Request.WithContext(authmiddleware.WithUser(tenant.WithID(ctx.Request.Context(), ctx.Param("orgId")), authmodel.User{ID: f.user}))
		ctx.Next()
	})
	f.router.GET(jobscontroller.DeadLettersPath, controller.HandleListDeadLetters)
	f.router.POST(jobscontroller.ReplayDeadLettersPath, controller.HandleReplayDeadLetters)
	f.router.DELETE(jobscontroller.DeadLetterPath, controller.HandleDiscardDeadLetter)
	f.router.GET(jobscontroller.IngestSummaryPath, controller.HandleGetIngestSummary)
	f.ragx.setResponder(jobsRagxOK)
	return f
}

func jobsPath(org, rest string) string { return strings.Replace(jobsBase, "%s", org, 1) + rest }

// seedCore writes a chat.runs dead letter of org the way Consumer.deadLetter does and returns its entry id.
func (f *jobsFixture) seedCore(t *testing.T, org, cause string) string {
	t.Helper()
	payload := `{"runId":"` + jobsRunID + `","conversationId":"` + jobsConvID + `","userId":"` + jobsUserIDInJob + `","note":"` + jobsSecretText + `"}`
	id, err := f.redis.XAdd(context.Background(), &redis.XAddArgs{Stream: jobsCoreStream + platformjobs.DeadLetterSuffix, Values: map[string]any{
		platformjobs.StreamFieldPayload: payload, platformjobs.StreamFieldRequestID: "req_core_job", platformjobs.StreamFieldError: cause,
		platformjobs.StreamFieldDeliveries: int64(4), platformjobs.StreamFieldOriginalID: "1-0", platformjobs.StreamFieldOutboxID: "outbox-1",
		platformjobs.StreamFieldTenantID: org,
	}}).Result()
	require.NoError(t, err)
	return id
}

func (f *jobsFixture) coreLen(t *testing.T) int64 {
	t.Helper()
	n, err := f.redis.XLen(context.Background(), jobsCoreStream+platformjobs.DeadLetterSuffix).Result()
	require.NoError(t, err)
	return n
}

func (f *jobsFixture) get(org, rest string) *httptest.ResponseRecorder {
	return send(f.router, http.MethodGet, jobsPath(org, rest), "", nil)
}

func (f *jobsFixture) discard(org, source, entryID string) *httptest.ResponseRecorder {
	return send(f.router, http.MethodDelete, jobsPath(org, "dead-letters/"+source+"/"+entryID), "", nil)
}

func (f *jobsFixture) replay(org, body string) *httptest.ResponseRecorder {
	return send(f.router, http.MethodPost, jobsPath(org, "dead-letters/replay"), body, nil)
}

type jobsEntry struct {
	Source     string         `json:"source"`
	Stream     string         `json:"stream"`
	EntryID    string         `json:"entryId"`
	FailedAt   string         `json:"failedAt"`
	ErrorCode  string         `json:"errorCode"`
	Deliveries int            `json:"deliveries"`
	RequestID  string         `json:"requestId"`
	IDs        map[string]any `json:"ids"`
	Replayable bool           `json:"replayable"`
}

type jobsSource struct {
	Source     string      `json:"source"`
	Status     string      `json:"status"`
	RequestID  string      `json:"requestId"`
	Entries    []jobsEntry `json:"entries"`
	NextCursor string      `json:"nextCursor"`
}

func jobsList(t *testing.T, res *httptest.ResponseRecorder) map[string]jobsSource {
	t.Helper()
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var body struct {
		Data []jobsSource `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body), res.Body.String())
	require.Len(t, body.Data, 3)
	require.Equal(t, []string{jobsCoreSource, jobsIngestSource, jobsPurgeSource}, []string{body.Data[0].Source, body.Data[1].Source, body.Data[2].Source})
	out := map[string]jobsSource{}
	for _, source := range body.Data {
		require.NotNil(t, source.Entries, "an empty source is [], never null")
		out[source.Source] = source
	}
	return out
}

func errorCodeOf(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	code, _ := errorOf(t, res)["code"].(string)
	return code
}

const (
	jobsRagxIngestLetter = `{"stream":"thomas.ingest.requested","entryId":"1792599932949-0","failedAt":"2026-10-21T16:25:32.949Z","errorCode":"KB_FILE_NOT_FOUND","deliveries":4,"requestId":"req_ragx_job","ids":{"fileId":"f1","kbId":"k1"}}`
	jobsRagxPurgeLetter  = `{"stream":"thomas.kb.purge.requested","entryId":"1792599932950-0","failedAt":"2026-10-21T16:25:32.950Z","errorCode":"INTERNAL_ERROR","deliveries":4,"requestId":"req_ragx_purge","ids":{"kbId":"k2"}}`
)

// jobsRagxLetters answers like ragx's stream filter: one stream's letters, and the cursor ragx made for its next page.
func jobsRagxLetters(stream string) string {
	letter := map[string]string{"thomas.ingest.requested": jobsRagxIngestLetter, "thomas.kb.purge.requested": jobsRagxPurgeLetter}[stream]
	return `{"data":[` + letter + `],"meta":{"requestId":"x","page":{"cursor":"ragx-next-` + stream + `","limit":5}}}`
}

// jobsRagxOK answers the jobs routes like ragx: the lists above, a replay count, 204 on discard, an empty summary.
func jobsRagxOK(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/jobs/dead-letters":
		ragxJSON(http.StatusOK, jobsRagxLetters(r.URL.Query().Get("stream")))(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/jobs/dead-letters/replay":
		ragxJSON(http.StatusOK, `{"data":{"replayed":2},"meta":{"requestId":"x"}}`)(w, r)
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/v1/jobs/ingest-summary":
		ragxJSON(http.StatusOK, `{"data":{"byStatus":{"ready":3,"failed":1},"oldestPendingAt":"2026-10-21T16:00:00Z"},"meta":{"requestId":"x"}}`)(w, r)
	default:
		w.WriteHeader(http.StatusTeapot)
	}
}

func TestJobs_ListShowsTheOrgsCoreEntriesAndRagxs(t *testing.T) {
	f := newJobsFixture(t)
	a1 := f.seedCore(t, jobsOrgA, "RUN_INTERRUPTED: lease lost")
	f.seedCore(t, jobsOrgB, "RUN_INTERRUPTED: other org")
	a2 := f.seedCore(t, jobsOrgA, jobsSecretCause)

	res := f.get(jobsOrgA, "dead-letters")

	lists := jobsList(t, res)
	core := lists[jobsCoreSource]
	require.Equal(t, "ok", core.Status)
	require.Len(t, core.Entries, 2, "org-a sees its own two entries, never org-b's")
	require.Equal(t, []string{a2, a1}, []string{core.Entries[0].EntryID, core.Entries[1].EntryID}, "newest first")
	require.Equal(t, "INTERNAL_ERROR", core.Entries[0].ErrorCode, "a cause that is no catalog code is INTERNAL_ERROR")
	require.Equal(t, "RUN_INTERRUPTED", core.Entries[1].ErrorCode)
	first := core.Entries[1]
	require.Equal(t, jobsCoreStream, first.Stream)
	require.False(t, first.Replayable, "a chat run can only be discarded (R9)")
	require.EqualValues(t, 4, first.Deliveries)
	require.Equal(t, "req_core_job", first.RequestID)
	require.Equal(t, map[string]any{"runId": jobsRunID, "conversationId": jobsConvID}, first.IDs, "ids only: no user id, no payload")
	require.NotEmpty(t, first.FailedAt)
	require.Equal(t, "ok", lists[jobsIngestSource].Status)
	require.Len(t, lists[jobsIngestSource].Entries, 1)
	require.Equal(t, jobsRagxEntry, lists[jobsIngestSource].Entries[0].EntryID)
	require.True(t, lists[jobsIngestSource].Entries[0].Replayable)
	require.Len(t, lists[jobsPurgeSource].Entries, 1)
	for _, secret := range []string{jobsSecretCause, jobsSecretText, jobsUserIDInJob, "10.9.8.7"} {
		require.NotContains(t, res.Body.String(), secret, "stored cause text and payload content never reach the response")
	}

	calls := f.ragx.calls()
	require.Len(t, calls, 2, "one ragx call per ragx source, so each has its own cursor")
	require.Equal(t, "/v1/jobs/dead-letters", calls[0].path)
	require.Equal(t, "stream=thomas.ingest.requested&limit=5", calls[0].rawQuery, "the page limit is the configured one")
	require.Equal(t, "stream=thomas.kb.purge.requested&limit=5", calls[1].rawQuery)
	require.Equal(t, "ragx-next-thomas.ingest.requested", lists[jobsIngestSource].NextCursor, "ragx's cursor passes through")
	require.Equal(t, "jobs:admin", calls[0].claims["scp"])
	require.Equal(t, jobsOrgA, calls[0].claims["oid"], "the org of the path's context, signed into the token")
	require.NotContains(t, calls[0].claims, "kb")
	require.Equal(t, calls[0].claims["rid"], calls[0].header.Get("X-Request-Id"))

	own := jobsList(t, f.get(jobsOrgB, "dead-letters"))[jobsCoreSource]
	require.Len(t, own.Entries, 1, "positive control: org-b sees its own entry")
	require.Equal(t, jobsOrgB, f.ragx.calls()[2].claims["oid"])
}

func TestJobs_ListLimitIsPerSource(t *testing.T) {
	f := newJobsFixture(t)
	for range jobsPageLimit + 3 {
		f.seedCore(t, jobsOrgA, "RUN_INTERRUPTED: x")
	}
	core := jobsList(t, f.get(jobsOrgA, "dead-letters"))[jobsCoreSource]
	require.Len(t, core.Entries, jobsPageLimit, "CORE_JOBS_DEAD_LETTER_PAGE_LIMIT bounds a source")
}

func TestJobs_RagxDownStillListsCore(t *testing.T) {
	f := newJobsFixture(t)
	f.ragx.setResponder(ragxStatus(http.StatusServiceUnavailable))
	f.seedCore(t, jobsOrgA, "RUN_INTERRUPTED: lease lost")

	res := f.get(jobsOrgA, "dead-letters")

	require.Equal(t, http.StatusOK, res.Code, "a ragx outage never fails the listing")
	lists := jobsList(t, res)
	require.Equal(t, "ok", lists[jobsCoreSource].Status)
	require.Len(t, lists[jobsCoreSource].Entries, 1)
	calls := f.ragx.calls()
	require.Len(t, calls, 1)
	sent := calls[0].header.Get("X-Request-Id")
	require.NotEmpty(t, sent)
	for _, name := range []string{jobsIngestSource, jobsPurgeSource} {
		require.Equal(t, "unavailable", lists[name].Status, name)
		require.Empty(t, lists[name].Entries, name)
		require.Equal(t, sent, lists[name].RequestID, "the id ragx was called with, so its logs can be found")
	}
	require.Equal(t, sent, res.Header().Get("X-Request-Id"), "the same id the caller got")
}

func TestJobs_RagxRefusingTheTokenIsAnOutageNotAFailure(t *testing.T) {
	f := newJobsFixture(t)
	f.ragx.setResponder(ragxError(http.StatusForbidden, "APP_TOKEN_SCOPE_DENIED"))
	lists := jobsList(t, f.get(jobsOrgA, "dead-letters"))
	require.Equal(t, "unavailable", lists[jobsIngestSource].Status)
}

func TestJobs_OtherOrgEntryIsNotFound(t *testing.T) {
	f := newJobsFixture(t)
	entryA := f.seedCore(t, jobsOrgA, "RUN_INTERRUPTED: lease lost")
	entryB := f.seedCore(t, jobsOrgB, "RUN_INTERRUPTED: other org")

	res := f.discard(jobsOrgB, jobsCoreSource, entryA)

	require.Equal(t, http.StatusNotFound, res.Code, "never 403: another org's entry reads as missing")
	require.Equal(t, "DEAD_LETTER_NOT_FOUND", errorCodeOf(t, res), "the named route answered, not an unknown-route 404")
	require.EqualValues(t, 2, f.coreLen(t), "and nothing was deleted")
	for _, entry := range jobsList(t, f.get(jobsOrgB, "dead-letters"))[jobsCoreSource].Entries {
		require.NotEqual(t, entryA, entry.EntryID, "org-b never sees org-a's entry")
	}
	var audits int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events`).Scan(&audits))
	require.Zero(t, audits, "a refused delete is not audited as done")

	ragxCalls := len(f.ragx.calls()) // the list above is the only ragx traffic so far
	require.Equal(t, http.StatusNoContent, f.discard(jobsOrgB, jobsCoreSource, entryB).Code, "positive control: org-b deletes its own")
	require.Equal(t, http.StatusNoContent, f.discard(jobsOrgA, jobsCoreSource, entryA).Code, "positive control: the owner deletes it")
	require.Zero(t, f.coreLen(t))
	require.Equal(t, http.StatusNotFound, f.discard(jobsOrgA, jobsCoreSource, entryA).Code, "a second delete finds nothing")
	require.Len(t, f.ragx.calls(), ragxCalls, "core entries are never forwarded to ragx")
}

func TestJobs_DiscardOfUnknownThingsIsNotFoundNeverAServerError(t *testing.T) {
	f := newJobsFixture(t)
	f.seedCore(t, jobsOrgA, "RUN_INTERRUPTED: x")
	for _, target := range []struct{ source, entry string }{
		{jobsCoreSource, "nope"}, {jobsCoreSource, "1-"}, {jobsCoreSource, "99999999999999999999-0"}, {jobsCoreSource, "1-0"},
		{"core:other", "1-0"}, {"nope", "1-0"}, {"ragx:other", "1-0"},
	} {
		res := f.discard(jobsOrgA, target.source, target.entry)
		require.Equal(t, http.StatusNotFound, res.Code, "%+v", target)
		require.Equal(t, "DEAD_LETTER_NOT_FOUND", errorCodeOf(t, res), "%+v", target)
	}
	require.EqualValues(t, 1, f.coreLen(t))
	require.Empty(t, f.ragx.calls())
}

func TestJobs_CoreSourceIsNotReplayable(t *testing.T) {
	f := newJobsFixture(t)
	f.seedCore(t, jobsOrgA, "RUN_INTERRUPTED: x")
	for _, body := range []string{`{"source":"core:chat.runs","entryIds":null}`, `{"source":"core:chat.runs","entryIds":["1-0"]}`} {
		res := f.replay(jobsOrgA, body)
		require.Equal(t, http.StatusConflict, res.Code, body)
		require.Equal(t, "DEAD_LETTER_NOT_REPLAYABLE", errorCodeOf(t, res), body)
	}
	require.Empty(t, f.ragx.calls(), "no ragx call for a core source")
	require.EqualValues(t, 1, f.coreLen(t))
}

func TestJobs_ReplayIsForwardedAsTheOrgsOwn(t *testing.T) {
	f := newJobsFixture(t)

	all := f.replay(jobsOrgA, `{"source":"ragx:thomas.ingest.requested","entryIds":null}`)
	require.Equal(t, http.StatusOK, all.Code, all.Body.String())
	require.EqualValues(t, 2, dataOf(t, all)["replayed"])
	some := f.replay(jobsOrgA, `{"source":"ragx:thomas.kb.purge.requested","entryIds":["1792599932950-0"]}`)
	require.Equal(t, http.StatusOK, some.Code, some.Body.String())
	none := f.replay(jobsOrgA, `{"source":"ragx:thomas.ingest.requested","entryIds":[]}`)
	require.Equal(t, http.StatusOK, none.Code, none.Body.String())

	calls := f.ragx.calls()
	require.Len(t, calls, 3)
	require.JSONEq(t, `{"stream":"thomas.ingest.requested","entryIds":null}`, string(calls[0].body))
	require.JSONEq(t, `{"stream":"thomas.kb.purge.requested","entryIds":["1792599932950-0"]}`, string(calls[1].body))
	require.JSONEq(t, `{"stream":"thomas.ingest.requested","entryIds":[]}`, string(calls[2].body), "an empty selection replays none, it is not 'all'")
	for _, call := range calls {
		require.Equal(t, "jobs:admin", call.claims["scp"])
		require.Equal(t, jobsOrgA, call.claims["oid"])
		require.NotContains(t, call.claims, "kb")
	}

	// An org named in the body is refused before anything reaches ragx.
	forged := f.replay(jobsOrgA, `{"source":"ragx:thomas.ingest.requested","entryIds":null,"orgId":"org-b"}`)
	require.Equal(t, http.StatusBadRequest, forged.Code)
	require.Len(t, f.ragx.calls(), 3)
}

func TestJobs_ReplayBodyIsValidated(t *testing.T) {
	f := newJobsFixture(t)
	for body, want := range map[string]string{
		`{"source":"ragx:thomas.ingest.requested"}`:                  "VALIDATION_FAILED",
		`{"entryIds":null}`:                                          "VALIDATION_FAILED",
		`{"source":"ragx:nope","entryIds":null}`:                     "VALIDATION_FAILED",
		`{"source":"ragx:thomas.ingest.requested","entryIds":"all"}`: "VALIDATION_FAILED",
		`not json`: "VALIDATION_FAILED",
	} {
		res := f.replay(jobsOrgA, body)
		require.Equal(t, http.StatusBadRequest, res.Code, body)
		require.Equal(t, want, errorCodeOf(t, res), body)
	}
	require.Empty(t, f.ragx.calls())
}

func TestJobs_RagxCatalogErrorsOnMutationsSurface(t *testing.T) {
	f := newJobsFixture(t)
	f.ragx.setResponder(ragxError(http.StatusNotFound, "DEAD_LETTER_NOT_FOUND"))

	discard := f.discard(jobsOrgA, jobsIngestSource, jobsRagxEntry)
	require.Equal(t, http.StatusNotFound, discard.Code)
	require.Equal(t, "DEAD_LETTER_NOT_FOUND", errorCodeOf(t, discard))
	replay := f.replay(jobsOrgA, `{"source":"ragx:thomas.ingest.requested","entryIds":["1-0"]}`)
	require.Equal(t, http.StatusNotFound, replay.Code)
	require.Equal(t, "DEAD_LETTER_NOT_FOUND", errorCodeOf(t, replay))

	f.ragx.setResponder(ragxStatus(http.StatusInternalServerError))
	down := f.discard(jobsOrgA, jobsIngestSource, jobsRagxEntry)
	require.Equal(t, http.StatusServiceUnavailable, down.Code)
	require.Equal(t, "INTERNAL_ERROR", errorCodeOf(t, down), "rule 4: a 5xx body exposes only INTERNAL_ERROR and the request id")
	require.NotEmpty(t, errorOf(t, down)["requestId"])
	require.NotContains(t, down.Body.String(), "ragx", "nothing about the upstream reaches the body")
	var audits int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events`).Scan(&audits))
	require.Zero(t, audits, "mutations that failed are not audited")
}

func TestJobs_IngestSummaryIsForwarded(t *testing.T) {
	f := newJobsFixture(t)

	res := f.get(jobsOrgA, "ingest-summary")

	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	data := dataOf(t, res)
	require.Equal(t, map[string]any{"ready": float64(3), "failed": float64(1)}, data["byStatus"])
	require.Equal(t, "2026-10-21T16:00:00Z", data["oldestPendingAt"])
	calls := f.ragx.calls()
	require.Len(t, calls, 1)
	require.Equal(t, "/v1/jobs/ingest-summary", calls[0].path)
	require.Equal(t, "jobs:admin", calls[0].claims["scp"])
	require.Equal(t, jobsOrgA, calls[0].claims["oid"])
}

func TestJobs_MutationsAreAudited(t *testing.T) {
	f := newJobsFixture(t)
	entry := f.seedCore(t, jobsOrgA, "RUN_INTERRUPTED: x")
	require.Equal(t, http.StatusOK, f.replay(jobsOrgA, `{"source":"ragx:thomas.ingest.requested","entryIds":["`+jobsRagxEntry+`","1-1"]}`).Code)
	require.Equal(t, http.StatusOK, f.replay(jobsOrgA, `{"source":"ragx:thomas.kb.purge.requested","entryIds":null}`).Code)
	require.Equal(t, http.StatusNoContent, f.discard(jobsOrgA, jobsCoreSource, entry).Code)
	require.Equal(t, http.StatusNoContent, f.discard(jobsOrgA, jobsIngestSource, jobsRagxEntry).Code)

	rows, err := f.pool.Query(context.Background(), `SELECT tenant_id, actor, action, target_type, target_id, metadata::text, request_id FROM audit_events ORDER BY created_at, id`)
	require.NoError(t, err)
	defer rows.Close()
	type row struct{ tenantID, actor, action, targetType, targetID, metadata, requestID string }
	var got []row
	for rows.Next() {
		var r row
		require.NoError(t, rows.Scan(&r.tenantID, &r.actor, &r.action, &r.targetType, &r.targetID, &r.metadata, &r.requestID))
		got = append(got, r)
	}
	require.NoError(t, rows.Err())
	require.Len(t, got, 4)
	wantMeta := []string{
		`{"count": 2, "source": "ragx:thomas.ingest.requested", "entryIds": ["1792599932949-0", "1-1"]}`,
		`{"count": 2, "source": "ragx:thomas.kb.purge.requested", "entryIds": null}`,
		`{"count": 1, "source": "core:chat.runs", "entryIds": ["` + entry + `"]}`,
		`{"count": 1, "source": "ragx:thomas.ingest.requested", "entryIds": ["1792599932949-0"]}`,
	}
	wantAction := []string{"jobs.dead_letter_replayed", "jobs.dead_letter_replayed", "jobs.dead_letter_discarded", "jobs.dead_letter_discarded"}
	wantTarget := []string{jobsIngestSource, jobsPurgeSource, jobsCoreSource, jobsIngestSource}
	for i, r := range got {
		require.Equal(t, jobsOrgA, r.tenantID, "the audit row belongs to the org")
		require.Equal(t, f.user.String(), r.actor)
		require.Equal(t, wantAction[i], r.action)
		require.Equal(t, "dead_letter", r.targetType)
		require.Equal(t, wantTarget[i], r.targetID)
		require.JSONEq(t, wantMeta[i], r.metadata)
		require.NotEmpty(t, r.requestID)
		require.NotContains(t, r.metadata, jobsSecretText, "no job content in the audit details")
	}
}

func TestJobs_ListPagesOneCoreSourceThroughTheCursor(t *testing.T) {
	f := newJobsFixture(t)
	var ids []string
	for range jobsPageLimit + 2 {
		ids = append([]string{f.seedCore(t, jobsOrgA, "RUN_INTERRUPTED: x")}, ids...)
	}
	f.seedCore(t, jobsOrgB, "RUN_INTERRUPTED: other org")

	res := f.get(jobsOrgA, "dead-letters?source="+jobsCoreSource+"&limit=3")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var body struct {
		Data []jobsSource `json:"data"`
		Meta struct {
			Page struct {
				Cursor *string `json:"cursor"`
				Limit  int     `json:"limit"`
			} `json:"page"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
	require.Len(t, body.Data, 1, "only the asked source")
	require.Equal(t, 3, body.Meta.Page.Limit)
	require.NotNil(t, body.Meta.Page.Cursor)
	require.Equal(t, body.Data[0].NextCursor, *body.Meta.Page.Cursor)

	seen := []string{}
	cursor := *body.Meta.Page.Cursor
	for _, entry := range body.Data[0].Entries {
		seen = append(seen, entry.EntryID)
	}
	for cursor != "" {
		page := f.get(jobsOrgA, "dead-letters?source="+jobsCoreSource+"&limit=3&cursor="+cursor)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		var next struct {
			Data []jobsSource `json:"data"`
		}
		require.NoError(t, json.Unmarshal(page.Body.Bytes(), &next))
		for _, entry := range next.Data[0].Entries {
			seen = append(seen, entry.EntryID)
		}
		cursor = next.Data[0].NextCursor
	}
	require.Equal(t, ids, seen, "every own entry once, newest first, none of org-b's")
	require.Empty(t, f.ragx.calls(), "a core source never calls ragx")

	require.Equal(t, http.StatusBadRequest, f.get(jobsOrgA, "dead-letters?cursor=abc").Code, "a cursor needs a source")
	require.Equal(t, http.StatusBadRequest, f.get(jobsOrgA, "dead-letters?source=nope").Code)
}
