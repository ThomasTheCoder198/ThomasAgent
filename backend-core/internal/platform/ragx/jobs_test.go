package ragx

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	deadLettersJSON = `{"data":[{"stream":"thomas.ingest.requested","entryId":"1792599932949-0","failedAt":"2026-10-21T16:25:32.949Z","errorCode":"KB_FILE_NOT_FOUND","deliveries":4,"requestId":"req_a","ids":{"fileId":"f1","kbId":"k1"}}],"meta":{"requestId":"x"}}`
	ingestJSON      = `{"data":{"byStatus":{"ready":3,"failed":1},"oldestPendingAt":null},"meta":{"requestId":"x"}}`
	entryID         = "1792599932949-0"
)

// jobsRoutes answers the four jobs routes like ragx.
func jobsRoutes(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/jobs/dead-letters":
		writeJSON(w, http.StatusOK, deadLettersJSON)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/jobs/dead-letters/replay":
		writeJSON(w, http.StatusOK, `{"data":{"replayed":2},"meta":{"requestId":"x"}}`)
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/v1/jobs/ingest-summary":
		writeJSON(w, http.StatusOK, ingestJSON)
	default:
		w.WriteHeader(http.StatusTeapot)
	}
}

func TestCaller_JobsCallsSignJobsAdminWithOrgAndNoKB(t *testing.T) {
	caller, requests, recorder, logs := newCaller(t, jobsRoutes)
	ctx := orgContext()

	page, err := caller.ListDeadLetters(ctx, StreamIngestRequested, "", 50)
	require.NoError(t, err)
	letters := page.Items
	require.Empty(t, page.NextCursor)
	require.Len(t, letters, 1)
	require.Equal(t, DeadLetter{Stream: StreamIngestRequested, EntryId: entryID, ErrorCode: "KB_FILE_NOT_FOUND", Deliveries: 4, RequestId: "req_a",
		Ids: DeadLetterIds{FileId: ptr("f1"), KbId: ptr("k1")}, FailedAt: letters[0].FailedAt}, letters[0])
	replayed, err := caller.ReplayDeadLetters(ctx, StreamIngestRequested, nil)
	require.NoError(t, err)
	require.Equal(t, 2, replayed)
	require.NoError(t, caller.DiscardDeadLetter(ctx, StreamKBPurgeRequested, entryID))
	summary, err := caller.IngestSummary(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"ready": 3, "failed": 1}, summary.ByStatus)
	require.Nil(t, summary.OldestPendingAt)

	require.Len(t, *requests, 4)
	for _, got := range *requests {
		require.Equal(t, "jobs:admin", got.claims["scp"], got.path)
		require.Equal(t, testOrg, got.claims["oid"], "the org is the tenant of the context")
		require.NotContains(t, got.claims, "kb", "a jobs token carries no KB claim: %s", got.path)
		require.Equal(t, testRequestID, got.claims["rid"])
		require.Equal(t, testRequestID, got.header.Get("X-Request-Id"), "the request id travels to ragx")
	}
	require.Equal(t, "/v1/jobs/dead-letters", (*requests)[0].path)
	require.Equal(t, "stream=thomas.ingest.requested&limit=50", (*requests)[0].rawQuery, "one stream per call, so each has its own cursor")
	require.Equal(t, http.MethodDelete, (*requests)[2].method)
	require.Equal(t, "/v1/jobs/dead-letters/"+StreamKBPurgeRequested+"/"+entryID, (*requests)[2].path)
	require.Equal(t, "/v1/jobs/ingest-summary", (*requests)[3].path)
	require.Len(t, recorder.calls, 4, "each call goes through the one instrumented transport")
	require.Equal(t, 4, strings.Count(logs.String(), `"msg":"ragx call"`), "and writes its one log line")
}

func TestCaller_ReplayBodyTellsAllFromNoneFromSome(t *testing.T) {
	caller, requests, _, _ := newCaller(t, jobsRoutes)
	ctx := orgContext()
	for _, ids := range [][]string{nil, {}, {entryID, "1-1"}} {
		_, err := caller.ReplayDeadLetters(ctx, StreamIngestRequested, ids)
		require.NoError(t, err)
	}
	require.JSONEq(t, `{"stream":"thomas.ingest.requested","entryIds":null}`, string((*requests)[0].body), "nil replays all")
	require.JSONEq(t, `{"stream":"thomas.ingest.requested","entryIds":[]}`, string((*requests)[1].body), "an empty list replays none")
	require.JSONEq(t, `{"stream":"thomas.ingest.requested","entryIds":["1792599932949-0","1-1"]}`, string((*requests)[2].body))
}

func TestCaller_JobsErrorsFollowTheCatalog(t *testing.T) {
	notFound := func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, `{"error":{"code":"DEAD_LETTER_NOT_FOUND","message":"","requestId":"x"}}`)
	}
	caller, _, _, _ := newCaller(t, notFound)
	require.Equal(t, errors.CodeDeadLetterNotFound, errors.CodeOf(caller.DiscardDeadLetter(orgContext(), StreamIngestRequested, entryID)))
	_, err := caller.ReplayDeadLetters(orgContext(), StreamIngestRequested, []string{entryID})
	require.Equal(t, errors.CodeDeadLetterNotFound, errors.CodeOf(err))

	down, _, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	_, err = down.ListDeadLetters(orgContext(), "", "", 10)
	require.Equal(t, errors.CodeRagxUnavailable, errors.CodeOf(err))
	require.Equal(t, errors.CodeRagxUnavailable, errors.CodeOf(down.DiscardDeadLetter(orgContext(), StreamIngestRequested, entryID)))
	_, err = down.IngestSummary(orgContext())
	require.Equal(t, errors.CodeRagxUnavailable, errors.CodeOf(err))
}

func TestCaller_JobsCallsNeedATenant(t *testing.T) {
	caller, requests, _, _ := newCaller(t, jobsRoutes)
	_, err := caller.ListDeadLetters(t.Context(), "", "", 10)
	require.Error(t, err)
	require.Empty(t, *requests, "no org in the context means no call and no token")
}

func TestCaller_ListDeadLettersPassesThroughCursorAndReadsNextCursor(t *testing.T) {
	const cursor = "WyIxLTAiLCJ0aG9tYXMuaW5nZXN0LnJlcXVlc3RlZCJd"
	const next = "WyIwLTEiLCJ0aG9tYXMuaW5nZXN0LnJlcXVlc3RlZCJd"
	caller, _, _, _ := newCaller(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, StreamIngestRequested, r.URL.Query().Get("stream"))
		require.Equal(t, cursor, r.URL.Query().Get("cursor"))
		require.Equal(t, "5", r.URL.Query().Get("limit"))
		writeJSON(w, http.StatusOK, `{"data":[],"meta":{"page":{"cursor":"`+next+`","limit":5}}}`)
	})
	page, err := caller.ListDeadLetters(orgContext(), StreamIngestRequested, cursor, 5)
	require.NoError(t, err)
	require.Empty(t, page.Items)
	require.Equal(t, next, page.NextCursor)
}

func ptr[T any](v T) *T { return &v }
