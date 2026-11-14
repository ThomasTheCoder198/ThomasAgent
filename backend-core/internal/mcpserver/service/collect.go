package service

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/dto"
)

const (
	langEN = string(errors.LangEN)
	// sourceListSeparator splits the answer from the source list in the text block.
	sourceListSeparator = "\n\n"
	pageLabelVI         = "trang"
	pageLabelEN         = "page"
)

// citationMark finds the [n] marks the model writes; only the sources it cites are returned to the caller.
var citationMark = regexp.MustCompile(`\[(\d+)\]`)

// collector folds the events of one run into the caller's result. It is not safe for concurrent use: Follow emits from
// one goroutine.
type collector struct {
	sources     []chatmodel.SourceDocument
	text        strings.Builder
	regenerated *string
	flagged     int
	failure     error
	finished    bool
	interrupted bool
}

func (c *collector) add(e chatmodel.Event) {
	switch e := e.(type) {
	case chatmodel.SourceDocument:
		c.sources = append(c.sources, e)
	case chatmodel.TextStart:
		// Only the last text block is the answer: earlier ones are the model thinking aloud between tool calls.
		c.text.Reset()
	case chatmodel.TextDelta:
		c.text.WriteString(e.Delta)
	case chatmodel.CitationFlags:
		c.flagged = len(e.Flags)
	case chatmodel.CitationRegenerated:
		c.regenerated = &e.Text
		c.flagged = e.FlagsAfter
	case chatmodel.Error:
		// The catalog message stands in for the event's own text, which may carry a cause the caller must not see.
		c.failure = errors.New(errors.Code(e.Code))
	case chatmodel.Finish:
		c.finished = true
		c.interrupted = e.Cancelled || e.Parked
	}
}

// result is the run's outcome as the caller sees it: a cited answer, or the catalog error that ended the run. A run that
// ends without a failure but also without an answer is an error too, never an empty success.
func (c *collector) result(requestID, conversationID string) (dto.AskOutput, error) {
	switch {
	case c.failure != nil:
		return dto.AskOutput{}, c.failure
	case c.interrupted:
		return dto.AskOutput{}, errors.ErrRunInterrupted
	case !c.finished:
		return dto.AskOutput{}, errors.ErrRunStreamIncomplete
	}
	answer := c.text.String()
	if c.regenerated != nil {
		answer = *c.regenerated
	}
	if strings.TrimSpace(answer) == "" {
		return dto.AskOutput{}, errors.ErrRunStreamIncomplete
	}
	return dto.AskOutput{
		Answer: answer, Sources: c.citedSources(answer), ConversationID: conversationID,
		FlaggedClaims: c.flagged, RequestID: requestID,
	}, nil
}

// citedSources keeps the sources the answer cites, in number order, and only the three fields a caller may see.
func (c *collector) citedSources(answer string) []dto.AskSource {
	cited := map[int]bool{}
	for _, m := range citationMark.FindAllStringSubmatch(answer, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			cited[n] = true
		}
	}
	out := []dto.AskSource{} // never null on the wire
	seen := map[int]bool{}
	for _, s := range c.sources {
		n, ok := sourceNumber(s.SourceID)
		if !ok || !cited[n] || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, dto.AskSource{N: n, Title: sourceDocumentName(s), Page: s.Locator.PageStart})
	}
	slices.SortFunc(out, func(a, b dto.AskSource) int { return a.N - b.N })
	return out
}

// sourceDocumentName is the document's own name. The event's Title is the section path when the document has one,
// which names a part of the document, not the document.
func sourceDocumentName(s chatmodel.SourceDocument) string {
	if s.FileName != "" {
		return s.FileName
	}
	return s.Title
}

// sourceNumber reads n from a source id of the form "S<n>".
func sourceNumber(sourceID string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimLeft(sourceID, "S"))
	return n, err == nil && n > 0
}

// FormatText is the text block of a result, for clients that read nothing else: the answer, then one line per source.
// A source without a page has no trailing dash.
func FormatText(out dto.AskOutput, lang string) string {
	if len(out.Sources) == 0 {
		return out.Answer
	}
	label := pageLabelVI
	if lang == langEN {
		label = pageLabelEN
	}
	lines := make([]string, 0, len(out.Sources))
	for _, s := range out.Sources {
		line := fmt.Sprintf("[%d] %s", s.N, s.Title)
		if s.Page != nil {
			line += fmt.Sprintf(" — %s %d", label, *s.Page)
		}
		lines = append(lines, line)
	}
	return out.Answer + sourceListSeparator + strings.Join(lines, "\n")
}

// runOutcomeCodes are the run endings whose catalog text is safe to show a caller although they are 5xx; any other 5xx
// is masked as INTERNAL_ERROR (rule 4).
var runOutcomeCodes = []errors.Code{
	errors.CodeRunToolAborted, errors.CodeRunDeadlineExceeded, errors.CodeRunInterrupted, errors.CodeRunStreamIncomplete,
	errors.CodeRunBudgetExceeded, errors.CodeRunStepLimit, errors.CodeRunOutputTooLarge,
}

// FormatToolError is the text of an isError result: "CODE: message (requestId)". It never carries a cause, and a 5xx
// that is not a run outcome shows as INTERNAL_ERROR, like an HTTP 5xx body.
func FormatToolError(err error, lang, requestID string) string {
	appErr := errors.ToAppError(err)
	if appErr.HTTPStatus() >= http.StatusInternalServerError && !slices.Contains(runOutcomeCodes, appErr.Code) {
		appErr = errors.ToAppError(errors.ErrInternalError)
	}
	return fmt.Sprintf("%s: %s (%s)", appErr.Code, appErr.LocalizedMessage(errors.Lang(lang)), requestID)
}
