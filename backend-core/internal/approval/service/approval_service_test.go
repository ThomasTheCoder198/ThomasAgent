package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	approvalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/service"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// batchSize is the service's batch limit as the fake sees it (the limit argument of ExpiryCandidates).
const batchSize = 100

// fakeReader answers ExpiryCandidates from a queue of batches (the last batch repeats, like a repository whose rows were
// never closed) and records the limit it was asked for.
type fakeReader struct {
	mu      sync.Mutex
	batches [][]approvalmodel.ExpiryCandidate
	calls   int
	limits  []int
	err     error
}

func (f *fakeReader) ExpiryCandidates(_ context.Context, _ postgres.DBTX, limit int) ([]approvalmodel.ExpiryCandidate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limits = append(f.limits, limit)
	if f.err != nil {
		return nil, f.err
	}
	batch := f.batches[min(f.calls, len(f.batches)-1)]
	f.calls++
	return batch, nil
}

// expireCall is what the expirer saw: the ids and the tenant and user its ctx carried.
type expireCall struct {
	conversationID, runID uuid.UUID
	tenantID              string
	userID                uuid.UUID
}

type fakeExpirer struct {
	mu     sync.Mutex
	calls  []expireCall
	counts map[uuid.UUID]int
	errs   map[uuid.UUID]error
}

func (f *fakeExpirer) ExpireParkedRun(ctx context.Context, conversationID, runID uuid.UUID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tenantID, _ := tenant.ID(ctx)
	user, _ := authmiddleware.UserFromContext(ctx)
	f.calls = append(f.calls, expireCall{conversationID: conversationID, runID: runID, tenantID: tenantID, userID: user.ID})
	return f.counts[runID], f.errs[runID]
}

func candidate(tenantID string) approvalmodel.ExpiryCandidate {
	return approvalmodel.ExpiryCandidate{TenantID: tenantID, UserID: uuid.New(), ConversationID: uuid.New(), RunID: uuid.New()}
}

func newService(reader *fakeReader, expirer *fakeExpirer, logs io.Writer) approvalservice.ApprovalService {
	return approvalservice.NewApprovalService(reader, nil, expirer, slog.New(slog.NewJSONHandler(logs, nil)))
}

func TestExpireDue_CallsExpirerPerRunWithItsTenant(t *testing.T) {
	a, b := candidate("org-a"), candidate("org-b")
	reader := &fakeReader{batches: [][]approvalmodel.ExpiryCandidate{{a, b}}}
	expirer := &fakeExpirer{counts: map[uuid.UUID]int{a.RunID: 2, b.RunID: 1}}
	var logs bytes.Buffer

	total, err := newService(reader, expirer, &logs).ExpireDue(context.Background())

	require.NoError(t, err)
	require.EqualValues(t, 3, total, "the sum of the counts the expirer returned")
	require.Equal(t, []expireCall{
		{conversationID: a.ConversationID, runID: a.RunID, tenantID: "org-a", userID: a.UserID},
		{conversationID: b.ConversationID, runID: b.RunID, tenantID: "org-b", userID: b.UserID},
	}, expirer.calls, "each ctx carries its row's tenant and its row's conversation owner")
	require.Equal(t, []int{batchSize}, reader.limits, "a short batch ends the tick")
	require.Contains(t, logs.String(), `"msg":"tool approvals expired"`)
	require.Contains(t, logs.String(), `"count":3`)
}

// A full batch whose runs all return 0 (a consume got there first) must end the tick: the same candidates would come
// back forever.
func TestExpireDue_StopsWhenABatchMakesNoProgress(t *testing.T) {
	full := make([]approvalmodel.ExpiryCandidate, batchSize)
	for i := range full {
		full[i] = candidate("org-a")
	}
	reader := &fakeReader{batches: [][]approvalmodel.ExpiryCandidate{full}}
	expirer := &fakeExpirer{counts: map[uuid.UUID]int{}}

	total, err := newService(reader, expirer, io.Discard).ExpireDue(context.Background())

	require.NoError(t, err)
	require.Zero(t, total)
	require.Equal(t, 1, reader.calls, "one read: nothing expired, so no second batch")
	require.Len(t, expirer.calls, batchSize)
}

func TestExpireDue_ReadsTheNextBatchWhileBatchesAreFullAndProgress(t *testing.T) {
	first := make([]approvalmodel.ExpiryCandidate, batchSize)
	counts := map[uuid.UUID]int{}
	for i := range first {
		first[i] = candidate("org-a")
		counts[first[i].RunID] = 1
	}
	last := candidate("org-b")
	counts[last.RunID] = 1
	reader := &fakeReader{batches: [][]approvalmodel.ExpiryCandidate{first, {last}}}
	expirer := &fakeExpirer{counts: counts}

	total, err := newService(reader, expirer, io.Discard).ExpireDue(context.Background())

	require.NoError(t, err)
	require.EqualValues(t, batchSize+1, total)
	require.Equal(t, 2, reader.calls)
}

// One run that fails must not stop the others, and is logged once with its run id and code (rule 4).
func TestExpireDue_ARunThatFailsIsLoggedOnceAndTheLoopGoesOn(t *testing.T) {
	bad, good := candidate("org-a"), candidate("org-a")
	reader := &fakeReader{batches: [][]approvalmodel.ExpiryCandidate{{bad, good}}}
	expirer := &fakeExpirer{counts: map[uuid.UUID]int{good.RunID: 1}, errs: map[uuid.UUID]error{bad.RunID: errors.ErrInternalError}}
	var logs bytes.Buffer

	total, err := newService(reader, expirer, &logs).ExpireDue(context.Background())

	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, expirer.calls, 2)
	var failures []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(logs.Bytes()), []byte("\n")) {
		var record map[string]any
		require.NoError(t, json.Unmarshal(line, &record))
		if record["msg"] == "tool approval expiry failed" {
			failures = append(failures, record)
		}
	}
	require.Len(t, failures, 1)
	require.Equal(t, bad.RunID.String(), failures[0]["run_id"])
	require.Equal(t, "INTERNAL_ERROR", failures[0]["error_code"])
}

func TestExpireDue_ARunThatFailsEveryTimeEndsTheTick(t *testing.T) {
	full := make([]approvalmodel.ExpiryCandidate, batchSize)
	errs := map[uuid.UUID]error{}
	for i := range full {
		full[i] = candidate("org-a")
		errs[full[i].RunID] = errors.ErrInternalError
	}
	reader := &fakeReader{batches: [][]approvalmodel.ExpiryCandidate{full}}

	total, err := newService(reader, &fakeExpirer{errs: errs}, io.Discard).ExpireDue(context.Background())

	require.NoError(t, err)
	require.Zero(t, total)
	require.Equal(t, 1, reader.calls, "a batch that expired nothing is not read again")
}

func TestExpireDue_AnUnreadableCandidateListIsReturned(t *testing.T) {
	reader := &fakeReader{err: errors.ErrInternalError, batches: [][]approvalmodel.ExpiryCandidate{nil}}

	_, err := newService(reader, &fakeExpirer{}, io.Discard).ExpireDue(context.Background())

	require.ErrorIs(t, err, errors.ErrInternalError)
}

func TestExpiryContext_CarriesTheTenantAndTheConversationOwner(t *testing.T) {
	c := candidate("org-a")

	ctx := approvalservice.ExpiryContext(context.Background(), c)

	tenantID, err := tenant.ID(ctx)
	require.NoError(t, err)
	require.Equal(t, "org-a", tenantID)
	user, ok := authmiddleware.UserFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, c.UserID, user.ID, "the conversation lock is user-scoped (R4)")
}
