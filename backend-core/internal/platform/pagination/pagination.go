package pagination

import (
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	QueryCursor = "cursor"
	QueryLimit  = "limit"
	// QueryText is the optional case-insensitive "name contains" filter of the lists that offer one.
	QueryText = "q"

	cursorSeparator = "|"
)

// Limits are the bounds one list endpoint applies to the client's limit.
type Limits struct {
	Default int
	Max     int
}

// Params is the parsed paging query of one list request; an empty Cursor is the first page.
type Params struct {
	Cursor string
	Limit  int
}

// Parse reads the raw cursor and limit query values. An empty limit is the default; anything else must be 1..Max.
// The cursor is not decoded here: each list knows its own sort key.
func Parse(rawCursor, rawLimit string, limits Limits) (Params, error) {
	limit := limits.Default
	if rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > limits.Max {
			return Params{}, errors.FieldError(QueryLimit, errors.FieldCodeInvalid)
		}
		limit = parsed
	}
	return Params{Cursor: rawCursor, Limit: limit}, nil
}

// FromQuery is Parse over a request's query, the one call every list controller makes.
func FromQuery(c *gin.Context, limits Limits) (Params, error) {
	return Parse(c.Query(QueryCursor), c.Query(QueryLimit), limits)
}

// Fetch is how many rows a repository must read to know whether a next page exists.
func (p Params) Fetch() int { return p.Limit + 1 }

// Position is where a page ends: the next page holds the rows strictly after (Key, ID) in the list's sort order.
type Position struct {
	Key string
	ID  string
}

// After decodes the cursor into the position the page starts after; nil is the first page.
func (p Params) After() (*Position, error) {
	if p.Cursor == "" {
		return nil, nil
	}
	position, err := Decode(p.Cursor)
	if err != nil {
		return nil, err
	}
	return &position, nil
}

// Encode is opaque to clients: base64url("<key>|<id>"). Time keys use RFC3339Nano UTC (see EncodeTime).
func Encode(key, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(key + cursorSeparator + id))
}

// Decode reverses Encode. Keys may hold the separator (a name can), ids never do, so it splits on the last one.
func Decode(cursor string) (Position, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return Position{}, errors.FieldError(QueryCursor, errors.FieldCodeInvalid)
	}
	cut := strings.LastIndex(string(raw), cursorSeparator)
	if cut < 0 || cut == len(raw)-1 {
		return Position{}, errors.FieldError(QueryCursor, errors.FieldCodeInvalid)
	}
	return Position{Key: string(raw[:cut]), ID: string(raw[cut+1:])}, nil
}

// EncodeTime is Encode for a list sorted by a timestamp.
func EncodeTime(at time.Time, id string) string {
	return Encode(at.UTC().Format(time.RFC3339Nano), id)
}

// DecodeTime is Decode for a list sorted by a timestamp.
func DecodeTime(cursor string) (time.Time, string, error) {
	pos, err := Decode(cursor)
	if err != nil {
		return time.Time{}, "", err
	}
	at, err := time.Parse(time.RFC3339Nano, pos.Key)
	if err != nil {
		return time.Time{}, "", errors.FieldError(QueryCursor, errors.FieldCodeInvalid)
	}
	return at, pos.ID, nil
}

// DecodeTimeID is DecodeTime for a list whose ids are uuids. A forged id is refused here: it would otherwise reach a
// uuid cast and answer as a database error.
func DecodeTimeID(cursor string) (time.Time, uuid.UUID, error) {
	at, raw, err := DecodeTime(cursor)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return time.Time{}, uuid.Nil, errors.FieldError(QueryCursor, errors.FieldCodeInvalid)
	}
	return at, id, nil
}

// Page is one page of a list; NextCursor is empty on the last page.
type Page[T any] struct {
	Items      []T
	NextCursor string
}

// Trim turns the rows read with Fetch (limit+1) into a Page: an extra row means a next page, whose cursor is built
// from the last kept row by cursorOf. Items is never nil so it serializes as [].
func Trim[T any](rows []T, p Params, cursorOf func(T) string) Page[T] {
	if len(rows) <= p.Limit {
		if rows == nil {
			rows = []T{}
		}
		return Page[T]{Items: rows}
	}
	kept := rows[:p.Limit]
	return Page[T]{Items: kept, NextCursor: cursorOf(kept[len(kept)-1])}
}

// Info is meta.page of the response; a nil Cursor marks the last page.
func (p Page[T]) Info(params Params) httpx.PageInfo {
	info := httpx.PageInfo{Limit: params.Limit}
	if p.NextCursor != "" {
		next := p.NextCursor
		info.Cursor = &next
	}
	return info
}

// SearchPattern is the ILIKE argument of a "name contains" filter, nil (no filter) for a blank q.
func SearchPattern(q string) *string {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	pattern := "%" + EscapeLike(q) + "%"
	return &pattern
}

// EscapeLike makes s safe to embed in an ILIKE pattern as literal text (escape character is backslash).
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
