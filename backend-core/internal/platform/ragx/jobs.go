package ragx

import (
	"context"
	"net/http"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
)

// The ragx streams whose dead letters core may list, replay or discard (ragx KNOWN_STREAMS).
const (
	StreamIngestRequested  = "thomas.ingest.requested"
	StreamKBPurgeRequested = "thomas.kb.purge.requested"
)

const (
	opListDeadLetters   = "list_dead_letters"
	opReplayDeadLetters = "replay_dead_letters"
	opDiscardDeadLetter = "discard_dead_letter"
	opIngestSummary     = "ingest_summary"
)

type deadLettersReplayed struct {
	Replayed int `json:"replayed"`
}

// DeadLetterPage is one page of a ragx stream's dead letters; NextCursor is ragx's own cursor, "" on the last page.
type DeadLetterPage struct {
	Items      []DeadLetter
	NextCursor string
}

type deadLettersBody struct {
	Data []DeadLetter `json:"data"`
	Meta struct {
		Page struct {
			Cursor *string `json:"cursor"`
		} `json:"page"`
	} `json:"meta"`
}

// ListDeadLetters lists one page of the org's dead letters of one ragx stream, newest first. An empty cursor is the
// first page; a non-empty one is ragx's own next cursor, passed through untouched.
func (c *Caller) ListDeadLetters(ctx context.Context, stream, cursor string, limit int) (DeadLetterPage, error) {
	params := &ListDeadLettersParams{Limit: &limit}
	if stream != "" {
		selected := ListDeadLettersParamsStream(stream)
		params.Stream = &selected
	}
	if cursor != "" {
		params.Cursor = &cursor
	}
	body, err := doJSON[deadLettersBody](c, ctx, opListDeadLetters, apptoken.ScopeJobsAdmin, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.ListDeadLetters(ctx, params, editors...)
	})
	page := DeadLetterPage{Items: body.Data}
	if body.Meta.Page.Cursor != nil {
		page.NextCursor = *body.Meta.Page.Cursor
	}
	return page, err
}

// ReplayDeadLetters replays entries of one stream and returns how many moved. A nil entryIDs replays all of the org's
// entries (wire `null`); a non-nil slice, even an empty one, names exactly those.
func (c *Caller) ReplayDeadLetters(ctx context.Context, stream string, entryIDs []string) (int, error) {
	body := ReplayDeadLettersJSONRequestBody{Stream: DeadLetterReplayStream(stream)}
	if entryIDs != nil {
		body.EntryIds = &entryIDs
	}
	replayed, err := doData[deadLettersReplayed](c, ctx, opReplayDeadLetters, apptoken.ScopeJobsAdmin, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.ReplayDeadLetters(ctx, &ReplayDeadLettersParams{}, body, editors...)
	})
	return replayed.Replayed, err
}

// DiscardDeadLetter removes one entry of the org; ragx answers DEAD_LETTER_NOT_FOUND for another org's or a missing one.
func (c *Caller) DiscardDeadLetter(ctx context.Context, stream, entryID string) error {
	cl, err := c.begin(ctx, opDiscardDeadLetter, apptoken.ScopeJobsAdmin, "", c.cfg.RequestTimeout)
	if err != nil {
		return err
	}
	defer cl.cancel()
	res, err := c.api.DiscardDeadLetter(cl.ctx, DiscardDeadLetterParamsStream(stream), entryID, &DiscardDeadLetterParams{}, cl.editors...)
	if err := c.check(cl, res, err); err != nil {
		return err
	}
	return res.Body.Close()
}

// IngestSummary reads the org's file ingest counts and its oldest pending file.
func (c *Caller) IngestSummary(ctx context.Context) (IngestSummary, error) {
	return doData[IngestSummary](c, ctx, opIngestSummary, apptoken.ScopeJobsAdmin, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.GetIngestSummary(ctx, &GetIngestSummaryParams{}, editors...)
	})
}
