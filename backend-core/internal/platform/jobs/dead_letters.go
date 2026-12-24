package jobs

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/redis/go-redis/v9"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	// deadLetterScanPage is how many entries one XREVRANGE reads while List looks for the tenant's own.
	deadLetterScanPage = 256
	// exclusiveStartPrefix makes XREVRANGE skip the id that follows it (Redis 6.2+).
	exclusiveStartPrefix = "("
	newestEntry          = "+"
	oldestEntry          = "-"
	entryIDSeparator     = "-"
	entryIDParts         = 2
	decimalBase          = 10
	bitSize64            = 64
)

// entryIDPattern is a canonical stream id: each part is 0 or a decimal without leading zeros. Anything else is not an
// id Redis would have produced, and Redis would answer "Invalid stream ID" (a 500) instead of "not there".
var entryIDPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)-(0|[1-9][0-9]*)$`)

// deleteIfTenant removes the entry only when its tenant_id field is the caller's, in one step, so the check and the
// XDEL cannot be separated by another delete. It returns what XDEL returned.
var deleteIfTenant = redis.NewScript(`
local entries = redis.call('XRANGE', KEYS[1], ARGV[1], ARGV[1])
if #entries == 0 then return 0 end
local fields = entries[1][2]
for i = 1, #fields, 2 do
  if fields[i] == ARGV[2] and fields[i + 1] == ARGV[3] then
    return redis.call('XDEL', KEYS[1], ARGV[1])
  end
end
return 0
`)

// DeadLetter is one DLQ entry as Redis holds it. Cause and Payload are raw: the caller decides what may leave the process.
type DeadLetter struct {
	EntryID    string
	TenantID   string
	RequestID  string
	Cause      string
	Deliveries int64
	Payload    string
}

// DeadLetters reads and deletes core's own dead letters (`<stream>.dlq`). The stream arguments name the source stream.
type DeadLetters struct {
	redis     *redis.Client
	scanLimit int
}

func NewDeadLetters(client *redis.Client, scanLimit int) *DeadLetters {
	return &DeadLetters{redis: client, scanLimit: scanLimit}
}

// List returns the tenant's newest dead letters of stream, at most limit, strictly older than the entry id `after`
// ("" starts at the newest). The scan filters by tenant first and counts after, so another tenant's newer entries never
// take the page. It reads at most scanLimit entries across all tenants per call; older entries outside that scan window
// are not listed. An empty tenant matches nothing; an `after` that is not a stream id is a VALIDATION_FAILED cursor.
func (d *DeadLetters) List(ctx context.Context, stream, tenantID, after string, limit int) ([]DeadLetter, error) {
	start, err := deadLetterPageStart(after)
	if err != nil {
		return nil, err
	}
	if tenantID == "" || limit < 1 || d.scanLimit < 1 {
		return nil, nil
	}
	key := stream + DeadLetterSuffix
	var found []DeadLetter
	remainingScan := d.scanLimit
	for len(found) < limit && remainingScan > 0 {
		readLimit := min(deadLetterScanPage, remainingScan)
		page, err := d.readPage(ctx, key, start, readLimit)
		if err != nil {
			return nil, err
		}
		remainingScan -= len(page)
		found = appendTenantEntries(page, tenantID, limit, found)
		if len(page) < readLimit {
			break
		}
		start = exclusiveStartPrefix + page[len(page)-1].ID
	}
	return found, nil
}

func deadLetterPageStart(after string) (string, error) {
	if after == "" {
		return newestEntry, nil
	}
	if !isEntryID(after) {
		return "", errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
	}
	return exclusiveStartPrefix + after, nil
}

func (d *DeadLetters) readPage(ctx context.Context, key, start string, count int) ([]redis.XMessage, error) {
	page, err := d.redis.XRevRangeN(ctx, key, start, oldestEntry, int64(count)).Result()
	if err != nil {
		return nil, errors.ToAppError(fmt.Errorf("xrevrange %s: %w", key, err))
	}
	return page, nil
}

func appendTenantEntries(page []redis.XMessage, tenantID string, limit int, found []DeadLetter) []DeadLetter {
	for _, raw := range page {
		if owner, _ := raw.Values[StreamFieldTenantID].(string); owner == tenantID {
			found = append(found, toDeadLetter(raw))
			if len(found) == limit {
				break
			}
		}
	}
	return found
}

// Delete removes the entry only when it belongs to tenantID. It reports false for an entry that is missing, malformed
// or another tenant's, which callers answer alike.
func (d *DeadLetters) Delete(ctx context.Context, stream, entryID, tenantID string) (bool, error) {
	if tenantID == "" || !isEntryID(entryID) {
		return false, nil
	}
	deleted, err := deleteIfTenant.Run(ctx, d.redis, []string{stream + DeadLetterSuffix}, entryID, StreamFieldTenantID, tenantID).Int64()
	if err != nil {
		return false, errors.ToAppError(fmt.Errorf("delete dead letter %s: %w", stream+DeadLetterSuffix, err))
	}
	return deleted == 1, nil
}

func isEntryID(id string) bool {
	if !entryIDPattern.MatchString(id) {
		return false
	}
	for _, part := range strings.SplitN(id, entryIDSeparator, entryIDParts) {
		if _, err := strconv.ParseUint(part, decimalBase, bitSize64); err != nil {
			return false
		}
	}
	return true
}

func toDeadLetter(raw redis.XMessage) DeadLetter {
	text := func(field string) string {
		value, _ := raw.Values[field].(string)
		return value
	}
	deliveries, _ := strconv.ParseInt(text(StreamFieldDeliveries), decimalBase, bitSize64)
	return DeadLetter{
		EntryID: raw.ID, TenantID: text(StreamFieldTenantID), RequestID: text(StreamFieldRequestID), Cause: text(StreamFieldError),
		Deliveries: deliveries, Payload: text(StreamFieldPayload),
	}
}
