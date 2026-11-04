package jobs

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
)

const (
	orgA                    = "org-a"
	orgB                    = "org-b"
	testDeadLetterScanLimit = 2000
)

type xRevRangeCountHook struct {
	requested int
}

func (h *xRevRangeCountHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (h *xRevRangeCountHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "xrevrange" {
			args := cmd.Args()
			for index, arg := range args {
				if strings.EqualFold(fmt.Sprint(arg), "count") && index+1 < len(args) {
					count, _ := strconv.Atoi(fmt.Sprint(args[index+1]))
					h.requested += count
				}
			}
		}
		return next(ctx, cmd)
	}
}

func (h *xRevRangeCountHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

// seedDeadLetter writes an entry the way Consumer.deadLetter does and returns its DLQ entry id.
func seedDeadLetter(t *testing.T, client *redis.Client, tenantID, payload string) string {
	t.Helper()
	id, err := client.XAdd(context.Background(), &redis.XAddArgs{Stream: testStream + DeadLetterSuffix, Values: map[string]any{
		StreamFieldPayload: payload, StreamFieldRequestID: "req_x", StreamFieldError: "RUN_INTERRUPTED: lease lost",
		StreamFieldDeliveries: int64(4), StreamFieldOriginalID: "1-0", StreamFieldOutboxID: "outbox-1", StreamFieldTenantID: tenantID,
	}}).Result()
	require.NoError(t, err)
	return id
}

func dlqLen(t *testing.T, client *redis.Client) int64 {
	t.Helper()
	n, err := client.XLen(context.Background(), testStream+DeadLetterSuffix).Result()
	require.NoError(t, err)
	return n
}

func TestDeadLetters_ListFiltersByTenant(t *testing.T) {
	client := redistest.Start(t)
	dead := NewDeadLetters(client, testDeadLetterScanLimit)
	a1 := seedDeadLetter(t, client, orgA, `{"runId":"r1"}`)
	b1 := seedDeadLetter(t, client, orgB, `{"runId":"r2"}`)
	a2 := seedDeadLetter(t, client, orgA, `{"runId":"r3"}`)

	got, err := dead.List(context.Background(), testStream, orgA, "", 10)

	require.NoError(t, err)
	require.Len(t, got, 2, "org-a sees its own entries only")
	require.Equal(t, []string{a2, a1}, []string{got[0].EntryID, got[1].EntryID}, "newest first")
	for _, entry := range got {
		require.Equal(t, orgA, entry.TenantID)
		require.NotEqual(t, b1, entry.EntryID)
	}
	require.Equal(t, DeadLetter{EntryID: a2, TenantID: orgA, RequestID: "req_x", Cause: "RUN_INTERRUPTED: lease lost", Deliveries: 4, Payload: `{"runId":"r3"}`}, got[0])

	own, err := dead.List(context.Background(), testStream, orgB, "", 10)
	require.NoError(t, err)
	require.Len(t, own, 1, "positive control: org-b sees its own entry")
	require.Equal(t, b1, own[0].EntryID)
}

// A page limit applies to what the org may see: newer entries of another org must not crowd the org's own out of it.
func TestDeadLetters_ListLimitCountsOnlyTheTenantsEntries(t *testing.T) {
	client := redistest.Start(t)
	dead := NewDeadLetters(client, testDeadLetterScanLimit)
	var wanted []string
	for i := range 3 {
		wanted = append([]string{seedDeadLetter(t, client, orgA, `{"n":`+strconv.Itoa(i)+`}`)}, wanted...)
	}
	for range deadLetterScanPage + 5 { // more foreign entries than one scan page, all newer
		seedDeadLetter(t, client, orgB, `{}`)
	}

	got, err := dead.List(context.Background(), testStream, orgA, "", 2)

	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, wanted[:2], []string{got[0].EntryID, got[1].EntryID})

	all, err := dead.List(context.Background(), testStream, orgA, "", 10)
	require.NoError(t, err)
	require.Len(t, all, 3, "the scan walks past a full page of foreign entries")
}

func TestDeadLetters_ListStopsAtScanBudget(t *testing.T) {
	client := redistest.Start(t)
	scanBudget := 10
	dead := NewDeadLetters(client, scanBudget)
	seedDeadLetter(t, client, orgA, `{"runId":"older"}`)
	for range scanBudget + 5 {
		seedDeadLetter(t, client, orgB, `{}`)
	}
	hook := &xRevRangeCountHook{}
	client.AddHook(hook)

	got, err := dead.List(context.Background(), testStream, orgA, "", 5)

	require.NoError(t, err)
	require.LessOrEqual(t, hook.requested, scanBudget, "sum of Redis XREVRANGE COUNT arguments is bounded")
	require.Empty(t, got, "the org entry lies beyond the scan window")
}

func TestDeadLetters_ListReturnsNewestTenantEntriesWithinScanBudget(t *testing.T) {
	client := redistest.Start(t)
	scanBudget := 10
	dead := NewDeadLetters(client, scanBudget)
	seedDeadLetter(t, client, orgA, `{"runId":"outside"}`)
	wantedOlder := seedDeadLetter(t, client, orgA, `{"runId":"older"}`)
	for range 7 {
		seedDeadLetter(t, client, orgB, `{}`)
	}
	wantedNewest := seedDeadLetter(t, client, orgA, `{"runId":"newest"}`)
	hook := &xRevRangeCountHook{}
	client.AddHook(hook)

	got, err := dead.List(context.Background(), testStream, orgA, "", 2)

	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, []string{wantedNewest, wantedOlder}, []string{got[0].EntryID, got[1].EntryID})
	require.LessOrEqual(t, hook.requested, scanBudget)
}

func TestDeadLetters_ListWithoutATenantReturnsNothing(t *testing.T) {
	client := redistest.Start(t)
	seedDeadLetter(t, client, "", `{}`) // a legacy entry without scope
	got, err := NewDeadLetters(client, testDeadLetterScanLimit).List(context.Background(), testStream, "", "", 10)
	require.NoError(t, err)
	require.Empty(t, got, "an empty tenant never matches an unscoped entry")
}

func TestDeadLetters_ListOfAMissingStreamIsEmpty(t *testing.T) {
	got, err := NewDeadLetters(redistest.Start(t), testDeadLetterScanLimit).List(context.Background(), testStream, orgA, "", 10)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestDeadLetters_DeleteOtherTenantIsNotFound(t *testing.T) {
	client := redistest.Start(t)
	dead := NewDeadLetters(client, testDeadLetterScanLimit)
	id := seedDeadLetter(t, client, orgA, `{}`)

	deleted, err := dead.Delete(context.Background(), testStream, id, orgB)

	require.NoError(t, err)
	require.False(t, deleted, "another org's entry reads as not found")
	require.EqualValues(t, 1, dlqLen(t, client), "and is left untouched")

	deleted, err = dead.Delete(context.Background(), testStream, id, orgA)
	require.NoError(t, err)
	require.True(t, deleted, "positive control: the owner deletes it")
	require.EqualValues(t, 0, dlqLen(t, client))

	deleted, err = dead.Delete(context.Background(), testStream, id, orgA)
	require.NoError(t, err)
	require.False(t, deleted, "a second delete finds nothing")
}

func TestDeadLetters_DeleteMalformedIDIsNotFound(t *testing.T) {
	client := redistest.Start(t)
	dead := NewDeadLetters(client, testDeadLetterScanLimit)
	seedDeadLetter(t, client, orgA, `{}`)
	for _, id := range []string{"", "nope", "1", "1-", "-1", "1-2-3", "01-0", "0-01", "99999999999999999999-0", "18446744073709551616-0", "+", "$", "(1-0", " 1-0"} {
		deleted, err := dead.Delete(context.Background(), testStream, id, orgA)
		require.NoError(t, err, "id %q", id)
		require.False(t, deleted, "id %q", id)
	}
	require.EqualValues(t, 1, dlqLen(t, client))
}

func TestDeadLetters_ConcurrentDeletesRemoveTheEntryOnce(t *testing.T) {
	client := redistest.Start(t)
	dead := NewDeadLetters(client, testDeadLetterScanLimit)
	id := seedDeadLetter(t, client, orgA, `{}`)
	const callers = 8
	results := make([]bool, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			deleted, err := dead.Delete(context.Background(), testStream, id, orgA)
			require.NoError(t, err)
			results[i] = deleted
		}()
	}
	wg.Wait()
	wins := 0
	for _, deleted := range results {
		if deleted {
			wins++
		}
	}
	require.Equal(t, 1, wins)
}

// The cursor is the entry id of the last row shown: the next page starts strictly older, and still skips foreign entries.
func TestDeadLetters_ListContinuesAfterAnEntry(t *testing.T) {
	client := redistest.Start(t)
	dead := NewDeadLetters(client, testDeadLetterScanLimit)
	var mine []string
	for i := range 5 {
		mine = append([]string{seedDeadLetter(t, client, orgA, `{"n":`+strconv.Itoa(i)+`}`)}, mine...)
		seedDeadLetter(t, client, orgB, `{}`)
	}

	first, err := dead.List(context.Background(), testStream, orgA, "", 3)
	require.NoError(t, err)
	require.Equal(t, mine[:3], []string{first[0].EntryID, first[1].EntryID, first[2].EntryID})

	rest, err := dead.List(context.Background(), testStream, orgA, first[2].EntryID, 3)
	require.NoError(t, err)
	require.Equal(t, mine[3:], []string{rest[0].EntryID, rest[1].EntryID}, "no repeat, no skip")

	none, err := dead.List(context.Background(), testStream, orgA, rest[1].EntryID, 3)
	require.NoError(t, err)
	require.Empty(t, none)

	_, err = dead.List(context.Background(), testStream, orgA, "not-an-id", 3)
	require.Error(t, err, "a cursor that is no stream id would make Redis answer a 500")
}
