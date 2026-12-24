package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/model"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	orgA          = "org-a"
	orgB          = "org-b"
	testPageLimit = 7
	testRequestID = "req_7d1f2a3b-4c5d-4e6f-8a9b-0c1d2e3f4a5b"
	runID         = "6b1e2a3c-0d4f-4a5b-9c8d-7e6f5a4b3c2d"
	conversation  = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	userID        = "9f8e7d6c-5b4a-4392-8180-7a6b5c4d3e2f"
	sourceCore    = "core:chat.runs"
	sourceIngest  = "ragx:thomas.ingest.requested"
	sourcePurge   = "ragx:thomas.kb.purge.requested"
	entry1        = "1792599932949-0"
	rawCauseText  = "dial tcp 10.0.0.7:5432: password authentication failed for user thomas"
)

var testParams = pagination.Params{Limit: testPageLimit}

var testActor = uuid.MustParse("3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21")

func orgContext(org string) context.Context {
	return requestid.NewContext(tenant.WithID(context.Background(), org), testRequestID)
}

type deleteCall struct{ stream, entryID, tenantID string }

type listCall struct {
	stream, tenantID, after string
	limit                   int
}

type ragxListCall struct {
	stream, cursor string
	limit          int
}

type fakeCore struct {
	entries map[string][]platformjobs.DeadLetter // by tenant
	listErr error
	deleted bool
	lists   []listCall
	deletes []deleteCall
}

// List serves the tenant's entries in the order given (newest first), strictly after `after`, at most limit.
func (f *fakeCore) List(_ context.Context, stream, tenantID, after string, limit int) ([]platformjobs.DeadLetter, error) {
	f.lists = append(f.lists, listCall{stream, tenantID, after, limit})
	entries := f.entries[tenantID]
	if after != "" {
		for i, entry := range entries {
			if entry.EntryID == after {
				entries = entries[i+1:]
				break
			}
		}
	}
	return entries[:min(limit, len(entries))], f.listErr
}

func (f *fakeCore) Delete(_ context.Context, stream, entryID, tenantID string) (bool, error) {
	f.deletes = append(f.deletes, deleteCall{stream, entryID, tenantID})
	return f.deleted, nil
}

type replayCall struct {
	stream string
	ids    []string
}

type fakeRagx struct {
	letters    []ragx.DeadLetter
	listErr    error
	replayed   int
	replayErr  error
	discardErr error
	summary    ragx.IngestSummary
	summaryErr error
	lists      []ragxListCall
	replays    []replayCall
	discards   [][2]string
}

// ListDeadLetters serves the letters of one stream; its cursor is "after:<entry id>" and a next cursor is made the same way.
func (f *fakeRagx) ListDeadLetters(_ context.Context, stream, cursor string, limit int) (ragx.DeadLetterPage, error) {
	f.lists = append(f.lists, ragxListCall{stream, cursor, limit})
	if f.listErr != nil {
		return ragx.DeadLetterPage{}, f.listErr
	}
	var own []ragx.DeadLetter
	for _, letter := range f.letters {
		if string(letter.Stream) == stream {
			own = append(own, letter)
		}
	}
	if after, ok := strings.CutPrefix(cursor, "after:"); ok {
		for i, letter := range own {
			if letter.EntryId == after {
				own = own[i+1:]
				break
			}
		}
	}
	page := ragx.DeadLetterPage{Items: own[:min(limit, len(own))]}
	if len(own) > limit {
		page.NextCursor = "after:" + page.Items[len(page.Items)-1].EntryId
	}
	return page, nil
}

func (f *fakeRagx) ReplayDeadLetters(_ context.Context, stream string, ids []string) (int, error) {
	f.replays = append(f.replays, replayCall{stream, ids})
	return f.replayed, f.replayErr
}

func (f *fakeRagx) DiscardDeadLetter(_ context.Context, stream, entryID string) error {
	f.discards = append(f.discards, [2]string{stream, entryID})
	return f.discardErr
}

func (f *fakeRagx) IngestSummary(context.Context) (ragx.IngestSummary, error) {
	return f.summary, f.summaryErr
}

func (f *fakeRagx) calls() int {
	return len(f.lists) + len(f.replays) + len(f.discards)
}

type auditRow struct {
	tenant, actor, action, targetType, targetID string
	metadata                                    map[string]any
}

// fakeDB records the audit INSERTs (args: tenant, actor, action, target type, target id, metadata, request id).
type fakeDB struct {
	postgres.DBTX
	audits  []auditRow
	failing bool
}

func (f *fakeDB) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	if f.failing {
		return pgconn.CommandTag{}, stderrors.New("audit store down")
	}
	var metadata map[string]any
	if err := json.Unmarshal(args[5].([]byte), &metadata); err != nil {
		return pgconn.CommandTag{}, err
	}
	f.audits = append(f.audits, auditRow{tenant: args[0].(string), actor: args[1].(string), action: args[2].(string),
		targetType: args[3].(string), targetID: args[4].(string), metadata: metadata})
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

type fixture struct {
	svc  DeadLetterService
	core *fakeCore
	ragx *fakeRagx
	db   *fakeDB
}

func newFixture() *fixture {
	f := &fixture{core: &fakeCore{entries: map[string][]platformjobs.DeadLetter{}, deleted: true}, ragx: &fakeRagx{}, db: &fakeDB{}}
	f.svc = NewDeadLetterService(f.db, f.core, f.ragx)
	return f
}

func coreEntry(id, cause, payload string) platformjobs.DeadLetter {
	return platformjobs.DeadLetter{EntryID: id, TenantID: orgA, RequestID: "req_core", Cause: cause, Deliveries: 4, Payload: payload}
}

func ragxLetter(stream, id string) ragx.DeadLetter {
	return ragx.DeadLetter{Stream: ragx.DeadLetterStream(stream), EntryId: id, ErrorCode: "KB_FILE_NOT_FOUND", Deliveries: 4, RequestId: "req_ragx",
		FailedAt: time.UnixMilli(1792599932949).UTC(), Ids: ragx.DeadLetterIds{FileId: ptr("f1"), KbId: ptr("k1")}}
}

func ptr[T any](v T) *T { return &v }

func bySource(lists []model.SourceList) map[string]model.SourceList {
	out := map[string]model.SourceList{}
	for _, list := range lists {
		out[list.Source] = list
	}
	return out
}

func TestJobs_ListReadsTheThreeSourcesInOrder(t *testing.T) {
	f := newFixture()
	f.core.entries[orgA] = []platformjobs.DeadLetter{coreEntry("1792599932949-0", "RUN_INTERRUPTED: lease lost", `{"runId":"`+runID+`","conversationId":"`+conversation+`","userId":"`+userID+`"}`)}
	f.ragx.letters = []ragx.DeadLetter{ragxLetter("thomas.kb.purge.requested", "1-0"), ragxLetter("thomas.ingest.requested", "2-0"), ragxLetter("thomas.ingest.requested", "3-0")}

	lists, err := f.svc.List(orgContext(orgA), testParams, "")

	require.NoError(t, err)
	require.Len(t, lists, 3)
	require.Equal(t, []string{sourceCore, sourceIngest, sourcePurge}, []string{lists[0].Source, lists[1].Source, lists[2].Source})
	for _, list := range lists {
		require.Equal(t, model.SourceStatusOK, list.Status, list.Source)
		require.NotNil(t, list.Entries, "an empty source lists as [], never null")
	}
	require.Len(t, lists[1].Entries, 2)
	require.Equal(t, "2-0", lists[1].Entries[0].EntryID, "ragx order is kept")
	require.Len(t, lists[2].Entries, 1)
	first := lists[1].Entries[0]
	require.Equal(t, model.DeadLetter{Source: sourceIngest, Stream: "thomas.ingest.requested", EntryID: "2-0", FailedAt: time.UnixMilli(1792599932949).UTC(),
		ErrorCode: "KB_FILE_NOT_FOUND", Deliveries: 4, RequestID: "req_ragx", IDs: model.IDs{FileID: "f1", KBID: "k1"}, Replayable: true}, first)
	require.Equal(t, []ragxListCall{{"thomas.ingest.requested", "", testPageLimit}, {"thomas.kb.purge.requested", "", testPageLimit}}, f.ragx.lists,
		"one ragx call per ragx source, so each source has its own cursor")
	require.Equal(t, []listCall{{"chat.runs", orgA, "", testPageLimit + 1}}, f.core.lists, "core is read for the context's tenant only, one row past the page")
}

func TestJobs_ListMapsACoreEntryWithoutLeakingIt(t *testing.T) {
	f := newFixture()
	f.core.entries[orgA] = []platformjobs.DeadLetter{
		coreEntry("1792599932949-3", "RUN_INTERRUPTED: lease lost", `{"runId":"`+runID+`","conversationId":"`+conversation+`","userId":"`+userID+`"}`),
		coreEntry("1792599932950-0", rawCauseText, `not json`),
		coreEntry("1792599932951-0", "RAGX_UNAVAILABLE", `{"runId":"`+runID+`"}`),
		coreEntry("garbage", "INTERNAL_ERROR: boom", `{}`),
	}

	lists, err := f.svc.List(orgContext(orgA), testParams, "")

	require.NoError(t, err)
	entries := bySource(lists)[sourceCore].Entries
	require.Len(t, entries, 4)
	require.Equal(t, model.DeadLetter{Source: sourceCore, Stream: "chat.runs", EntryID: "1792599932949-3", FailedAt: time.UnixMilli(1792599932949).UTC(),
		ErrorCode: "RUN_INTERRUPTED", Deliveries: 4, RequestID: "req_core", IDs: model.IDs{RunID: runID, ConversationID: conversation}, Replayable: false}, entries[0],
		"failedAt is the millisecond part of the entry id; ids carry the run and conversation only")
	require.Equal(t, "INTERNAL_ERROR", entries[1].ErrorCode, "text that is no catalog code is INTERNAL_ERROR")
	require.Equal(t, model.IDs{}, entries[1].IDs, "an unparsable payload loses its ids, not the list")
	require.Equal(t, "RAGX_UNAVAILABLE", entries[2].ErrorCode)
	require.Equal(t, model.IDs{RunID: runID}, entries[2].IDs)
	require.True(t, entries[3].FailedAt.IsZero(), "an id without a time has no failedAt")
	encoded, err := json.Marshal(lists)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), rawCauseText, "the stored cause text never reaches the result")
	require.NotContains(t, string(encoded), userID, "the payload's user id never leaves the service")
}

func TestJobs_RagxDownStillListsCore(t *testing.T) {
	f := newFixture()
	f.core.entries[orgA] = []platformjobs.DeadLetter{coreEntry(entry1, "RUN_INTERRUPTED: x", `{}`)}
	f.ragx.listErr = errors.ErrRagxUnavailable.WithCause(stderrors.New("ragx answered 503"))

	lists, err := f.svc.List(orgContext(orgA), testParams, "")

	require.NoError(t, err, "a ragx outage is a per-source state, not a failure")
	require.Len(t, lists, 3)
	core := bySource(lists)[sourceCore]
	require.Equal(t, model.SourceStatusOK, core.Status)
	require.Len(t, core.Entries, 1)
	require.Empty(t, core.RequestID, "an ok source carries no request id")
	for _, name := range []string{sourceIngest, sourcePurge} {
		list := bySource(lists)[name]
		require.Equal(t, model.SourceStatusUnavailable, list.Status, name)
		require.Equal(t, testRequestID, list.RequestID, "the id core sent ragx, which ragx logs under")
		require.NotNil(t, list.Entries)
		require.Empty(t, list.Entries)
	}
}

func TestJobs_ListFailuresThatAreNotAnOutageStillFail(t *testing.T) {
	f := newFixture()
	f.core.listErr = stderrors.New("redis down")
	_, err := f.svc.List(orgContext(orgA), testParams, "")
	require.Error(t, err, "core's own Redis failing is a real failure")

	f = newFixture()
	f.ragx.listErr = errors.ErrInternalError.WithCause(stderrors.New("could not sign"))
	_, err = f.svc.List(orgContext(orgA), testParams, "")
	require.Equal(t, errors.CodeInternalError, errors.CodeOf(err), "a core-side fault is not hidden as 'ragx unavailable'")

	f = newFixture()
	_, err = f.svc.List(context.Background(), testParams, "")
	require.Error(t, err, "no tenant in the context, no listing")
	require.Empty(t, f.core.lists)
	require.Zero(t, f.ragx.calls())
}

func TestJobs_CoreSourceIsNotReplayable(t *testing.T) {
	f := newFixture()

	replayed, err := f.svc.Replay(orgContext(orgA), testActor, sourceCore, model.ReplaySelection{All: true})

	require.Equal(t, errors.CodeDeadLetterNotReplayable, errors.CodeOf(err))
	require.Zero(t, replayed)
	require.Zero(t, f.ragx.calls(), "no ragx call for a core source")
	require.Empty(t, f.db.audits, "nothing replayed, nothing audited")
	_, err = f.svc.Replay(orgContext(orgA), testActor, sourceCore, model.ReplaySelection{EntryIDs: []string{entry1}})
	require.Equal(t, errors.CodeDeadLetterNotReplayable, errors.CodeOf(err))
	require.Zero(t, f.ragx.calls())
}

func TestJobs_ReplayForwardsTheSelectionToRagx(t *testing.T) {
	f := newFixture()
	f.ragx.replayed = 2

	count, err := f.svc.Replay(orgContext(orgA), testActor, sourceIngest, model.ReplaySelection{All: true})
	require.NoError(t, err)
	require.Equal(t, 2, count)
	_, err = f.svc.Replay(orgContext(orgA), testActor, sourcePurge, model.ReplaySelection{EntryIDs: []string{entry1, "1-1"}})
	require.NoError(t, err)
	_, err = f.svc.Replay(orgContext(orgA), testActor, sourceIngest, model.ReplaySelection{EntryIDs: []string{}})
	require.NoError(t, err)

	require.Equal(t, []replayCall{{"thomas.ingest.requested", nil}, {"thomas.kb.purge.requested", []string{entry1, "1-1"}}, {"thomas.ingest.requested", []string{}}}, f.ragx.replays)
	require.NotNil(t, f.ragx.replays[2].ids, "an empty selection stays an empty list (replay none), not 'all'")
}

func TestJobs_ReplayOfAnUnknownSourceIsInvalid(t *testing.T) {
	f := newFixture()
	for _, source := range []string{"", "nope", "ragx:other", "ragx:", "core", "ragx:thomas.ingest.requested.dlq"} {
		_, err := f.svc.Replay(orgContext(orgA), testActor, source, model.ReplaySelection{All: true})
		require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err), source)
	}
	require.Zero(t, f.ragx.calls())
}

func TestJobs_ReplayErrorFromRagxPassesThroughWithoutAudit(t *testing.T) {
	f := newFixture()
	f.ragx.replayErr = errors.New(errors.CodeDeadLetterNotFound)
	_, err := f.svc.Replay(orgContext(orgA), testActor, sourceIngest, model.ReplaySelection{EntryIDs: []string{entry1}})
	require.Equal(t, errors.CodeDeadLetterNotFound, errors.CodeOf(err))
	require.Empty(t, f.db.audits, "a failed mutation is not audited as done")
}

func TestJobs_DiscardCoreChecksTheTenantFromTheContext(t *testing.T) {
	f := newFixture()
	f.core.deleted = false

	err := f.svc.Discard(orgContext(orgB), testActor, sourceCore, entry1)

	require.Equal(t, errors.CodeDeadLetterNotFound, errors.CodeOf(err), "another org's entry (or none) is not found, never forbidden")
	require.Equal(t, []deleteCall{{"chat.runs", entry1, orgB}}, f.core.deletes, "the delete is scoped by the context's tenant")
	require.Empty(t, f.db.audits)
	require.Zero(t, f.ragx.calls())

	f.core.deleted = true
	require.NoError(t, f.svc.Discard(orgContext(orgA), testActor, sourceCore, entry1))
	require.Equal(t, deleteCall{"chat.runs", entry1, orgA}, f.core.deletes[1])
	require.Zero(t, f.ragx.calls(), "core entries are never forwarded to ragx")
}

func TestJobs_DiscardForwardsRagxEntriesAndSurfacesItsErrors(t *testing.T) {
	f := newFixture()
	require.NoError(t, f.svc.Discard(orgContext(orgA), testActor, sourcePurge, entry1))
	require.Equal(t, [][2]string{{"thomas.kb.purge.requested", entry1}}, f.ragx.discards)
	require.Empty(t, f.core.deletes)

	f.ragx.discardErr = errors.New(errors.CodeDeadLetterNotFound)
	err := f.svc.Discard(orgContext(orgA), testActor, sourceIngest, entry1)
	require.Equal(t, errors.CodeDeadLetterNotFound, errors.CodeOf(err))
	require.Len(t, f.db.audits, 1, "only the discard that succeeded is audited")
}

func TestJobs_DiscardOfAnUnknownSourceIsNotFound(t *testing.T) {
	f := newFixture()
	for _, source := range []string{"", "nope", "core:other", "ragx:other"} {
		err := f.svc.Discard(orgContext(orgA), testActor, source, entry1)
		require.Equal(t, errors.CodeDeadLetterNotFound, errors.CodeOf(err), source)
	}
	require.Empty(t, f.core.deletes)
	require.Zero(t, f.ragx.calls())
}

func TestJobs_MutationsAreAudited(t *testing.T) {
	f := newFixture()
	f.ragx.replayed = 2

	_, err := f.svc.Replay(orgContext(orgA), testActor, sourceIngest, model.ReplaySelection{EntryIDs: []string{entry1, "1-1"}})
	require.NoError(t, err)
	_, err = f.svc.Replay(orgContext(orgA), testActor, sourcePurge, model.ReplaySelection{All: true})
	require.NoError(t, err)
	require.NoError(t, f.svc.Discard(orgContext(orgA), testActor, sourceCore, entry1))
	require.NoError(t, f.svc.Discard(orgContext(orgA), testActor, sourceIngest, "9-9"))

	require.Equal(t, []auditRow{
		{orgA, testActor.String(), "jobs.dead_letter_replayed", "dead_letter", sourceIngest, map[string]any{"source": sourceIngest, "entryIds": []any{entry1, "1-1"}, "count": float64(2)}},
		{orgA, testActor.String(), "jobs.dead_letter_replayed", "dead_letter", sourcePurge, map[string]any{"source": sourcePurge, "entryIds": nil, "count": float64(2)}},
		{orgA, testActor.String(), "jobs.dead_letter_discarded", "dead_letter", sourceCore, map[string]any{"source": sourceCore, "entryIds": []any{entry1}, "count": float64(1)}},
		{orgA, testActor.String(), "jobs.dead_letter_discarded", "dead_letter", sourceIngest, map[string]any{"source": sourceIngest, "entryIds": []any{"9-9"}, "count": float64(1)}},
	}, f.db.audits, "tenant is the org, actor the session user; the metadata holds ids and counts only")
}

func TestJobs_AFailedAuditIsReported(t *testing.T) {
	f := newFixture()
	f.db.failing = true
	err := f.svc.Discard(orgContext(orgA), testActor, sourceIngest, entry1)
	require.Error(t, err, "the mutation happened but its audit row did not: the caller must hear about it")
	require.Equal(t, errors.CodeInternalError, errors.CodeOf(err))
}

func TestJobs_IngestSummaryIsForwarded(t *testing.T) {
	f := newFixture()
	oldest := time.UnixMilli(1792599932949).UTC()
	f.ragx.summary = ragx.IngestSummary{ByStatus: map[string]int{"ready": 3}, OldestPendingAt: &oldest}

	summary, err := f.svc.IngestSummary(orgContext(orgA))

	require.NoError(t, err)
	require.Equal(t, model.IngestSummary{ByStatus: map[string]int{"ready": 3}, OldestPendingAt: &oldest}, summary)

	f.ragx.summaryErr = errors.ErrRagxUnavailable
	_, err = f.svc.IngestSummary(orgContext(orgA))
	require.Equal(t, errors.CodeRagxUnavailable, errors.CodeOf(err))
}

func TestJobs_ListPagesOneCoreSourceByCursor(t *testing.T) {
	f := newFixture()
	f.core.entries[orgA] = []platformjobs.DeadLetter{coreEntry("30-0", "RUN_INTERRUPTED: x", `{}`), coreEntry("20-0", "RUN_INTERRUPTED: x", `{}`), coreEntry("10-0", "RUN_INTERRUPTED: x", `{}`)}

	first, err := f.svc.List(orgContext(orgA), pagination.Params{Limit: 2}, sourceCore)
	require.NoError(t, err)
	require.Len(t, first, 1, "only the asked source")
	require.Equal(t, []string{"30-0", "20-0"}, []string{first[0].Entries[0].EntryID, first[0].Entries[1].EntryID})
	require.NotEmpty(t, first[0].NextCursor)
	require.Empty(t, f.ragx.lists, "ragx is not called for a core source")

	second, err := f.svc.List(orgContext(orgA), pagination.Params{Limit: 2, Cursor: first[0].NextCursor}, sourceCore)
	require.NoError(t, err)
	require.Len(t, second[0].Entries, 1)
	require.Equal(t, "10-0", second[0].Entries[0].EntryID)
	require.Empty(t, second[0].NextCursor, "the last page has no cursor")
	require.Equal(t, "20-0", f.core.lists[1].after, "the cursor carries the last entry id")
}

func TestJobs_ListPagesARagxSourceWithRagxsOwnCursor(t *testing.T) {
	f := newFixture()
	f.ragx.letters = []ragx.DeadLetter{ragxLetter("thomas.ingest.requested", "3-0"), ragxLetter("thomas.ingest.requested", "2-0"), ragxLetter("thomas.ingest.requested", "1-0")}

	first, err := f.svc.List(orgContext(orgA), pagination.Params{Limit: 2}, sourceIngest)
	require.NoError(t, err)
	require.Len(t, first[0].Entries, 2)
	require.Equal(t, "after:2-0", first[0].NextCursor)

	second, err := f.svc.List(orgContext(orgA), pagination.Params{Limit: 2, Cursor: first[0].NextCursor}, sourceIngest)
	require.NoError(t, err)
	require.Equal(t, "1-0", second[0].Entries[0].EntryID)
	require.Empty(t, second[0].NextCursor)
	require.Equal(t, []ragxListCall{{"thomas.ingest.requested", "", 2}, {"thomas.ingest.requested", "after:2-0", 2}}, f.ragx.lists)
	require.Empty(t, f.core.lists)
}

func TestJobs_ListRefusesABadSourceOrACursorWithoutOne(t *testing.T) {
	f := newFixture()
	_, err := f.svc.List(orgContext(orgA), testParams, "core:nope")
	require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err))
	_, err = f.svc.List(orgContext(orgA), pagination.Params{Limit: 2, Cursor: pagination.Encode("1-0", "chat.runs")}, "")
	require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err), "a cursor belongs to one source")
	_, err = f.svc.List(orgContext(orgA), pagination.Params{Limit: 2, Cursor: pagination.Encode("1-0", "other.stream")}, sourceCore)
	require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err), "a cursor of another source is refused")
	require.Zero(t, f.ragx.calls())
}
