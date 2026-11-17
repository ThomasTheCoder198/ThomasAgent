package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func intp(n int) *int { return &n }

func source(id, title, file string, page *int) chatmodel.SourceDocument {
	return chatmodel.SourceDocument{SourceID: id, Title: title, FileName: file, Locator: chatmodel.CitationLocator{PageStart: page}}
}

func feed(c *collector, events ...chatmodel.Event) {
	for _, e := range events {
		c.add(e)
	}
}

func TestCollect_AnswerAndCitedSourcesOnly(t *testing.T) {
	c := &collector{}
	feed(c,
		source("S1", "Sec A", "a.pdf", intp(3)), source("S2", "Sec B", "b.pdf", intp(9)), source("S3", "Sec C", "c.pdf", intp(12)),
		chatmodel.TextStart{ID: "t1"}, chatmodel.TextDelta{ID: "t1", Delta: "Yes [1]"}, chatmodel.TextDelta{ID: "t1", Delta: " and [3]."},
		chatmodel.TextEnd{ID: "t1"}, chatmodel.Finish{},
	)
	out, err := c.result("req-1", "conv-1")
	require.NoError(t, err)
	require.Equal(t, "Yes [1] and [3].", out.Answer)
	require.Len(t, out.Sources, 2)
	require.Equal(t, 1, out.Sources[0].N)
	require.Equal(t, "a.pdf", out.Sources[0].Title)
	require.Equal(t, 3, *out.Sources[0].Page)
	require.Equal(t, 3, out.Sources[1].N)
	require.Equal(t, 12, *out.Sources[1].Page)
	require.Equal(t, "req-1", out.RequestID)
	require.Equal(t, "conv-1", out.ConversationID)
}

func collectAnswer(t *testing.T, answer string) []int {
	t.Helper()
	c := &collector{}
	feed(c, source("S1", "", "a.md", nil), source("S2", "", "b.md", nil), source("S3", "", "c.md", nil),
		chatmodel.TextStart{ID: "t"}, chatmodel.TextDelta{ID: "t", Delta: answer}, chatmodel.TextEnd{ID: "t"}, chatmodel.Finish{})
	out, err := c.result("r", "c")
	require.NoError(t, err)
	ns := []int{}
	for _, s := range out.Sources {
		ns = append(ns, s.N)
	}
	return ns
}

func TestCollect_BlockCitationsCountTheirSource(t *testing.T) {
	require.Equal(t, []int{1, 3}, collectAnswer(t, "Yes [1.1][1.2] and [3.2]."))
}

func TestCollect_SourceCitedAsWholeAndAsBlockAppearsOnce(t *testing.T) {
	require.Equal(t, []int{2}, collectAnswer(t, "A [2] and B [2.4]."))
}

func TestCollect_SourceWithoutPage(t *testing.T) {
	c := &collector{}
	feed(c, source("S1", "", "guide.docx", nil),
		chatmodel.TextStart{ID: "t"}, chatmodel.TextDelta{ID: "t", Delta: "See [1]"}, chatmodel.TextEnd{ID: "t"}, chatmodel.Finish{})
	out, err := c.result("r", "c")
	require.NoError(t, err)
	require.Nil(t, out.Sources[0].Page)
	require.Equal(t, "See [1]\n\n[1] guide.docx", FormatText(out, "vi"))
}

func TestFormatText_PageLabelFollowsLang(t *testing.T) {
	c := &collector{}
	feed(c, source("S2", "", "a.pdf", intp(4)),
		chatmodel.TextStart{ID: "t"}, chatmodel.TextDelta{ID: "t", Delta: "x [2]"}, chatmodel.TextEnd{ID: "t"}, chatmodel.Finish{})
	out, err := c.result("r", "c")
	require.NoError(t, err)
	require.Equal(t, "x [2]\n\n[2] a.pdf — trang 4", FormatText(out, ""))
	require.Equal(t, "x [2]\n\n[2] a.pdf — page 4", FormatText(out, "en"))
}

func TestCollect_RegeneratedAnswerWins(t *testing.T) {
	c := &collector{}
	feed(c, source("S1", "", "a.pdf", intp(1)), source("S2", "", "b.pdf", intp(2)),
		chatmodel.TextStart{ID: "t"}, chatmodel.TextDelta{ID: "t", Delta: "first [1]"}, chatmodel.TextEnd{ID: "t"},
		chatmodel.CitationFlags{Flags: []chatmodel.CitationFlag{{SourceID: "S1"}, {SourceID: "S2"}}},
		chatmodel.CitationRegenerated{Text: "second [2]", FlagsBefore: 2, FlagsAfter: 0},
		chatmodel.Finish{})
	out, err := c.result("r", "c")
	require.NoError(t, err)
	require.Equal(t, "second [2]", out.Answer)
	require.Len(t, out.Sources, 1)
	require.Equal(t, 2, out.Sources[0].N)
	require.Equal(t, 0, out.FlaggedClaims) // the regenerated text is what is returned, so its flag count is the one that counts
}

func TestCollect_OnlyTheLastTextBlockIsTheAnswer(t *testing.T) {
	c := &collector{}
	feed(c, chatmodel.TextStart{ID: "a"}, chatmodel.TextDelta{ID: "a", Delta: "let me look"}, chatmodel.TextEnd{ID: "a"},
		chatmodel.TextStart{ID: "b"}, chatmodel.TextDelta{ID: "b", Delta: "the answer"}, chatmodel.TextEnd{ID: "b"}, chatmodel.Finish{})
	out, err := c.result("r", "c")
	require.NoError(t, err)
	require.Equal(t, "the answer", out.Answer)
	require.NotNil(t, out.Sources)
}

func TestCollect_FailureCancelAndEmptyAreErrors(t *testing.T) {
	for name, events := range map[string][]chatmodel.Event{
		"error":     {chatmodel.TextStart{ID: "t"}, chatmodel.TextDelta{ID: "t", Delta: "half"}, chatmodel.Error{Code: string(errors.CodeRunToolAborted), Message: "secret cause"}},
		"cancelled": {chatmodel.Finish{Cancelled: true}},
		"no answer": {chatmodel.Finish{}},
		"no end":    {chatmodel.TextStart{ID: "t"}, chatmodel.TextDelta{ID: "t", Delta: "half"}},
	} {
		c := &collector{}
		feed(c, events...)
		_, err := c.result("r", "c")
		require.Error(t, err, name)
	}
	c := &collector{}
	feed(c, chatmodel.Error{Code: string(errors.CodeRunToolAborted), Message: "secret cause"})
	_, err := c.result("r", "c")
	require.ErrorIs(t, err, errors.ErrRunToolAborted)
	require.NotContains(t, err.Error(), "secret cause")
}

func TestFormatToolError_CodeMessageRequestID(t *testing.T) {
	require.Equal(t, "RUN_TOOL_ABORTED: "+errors.ToAppError(errors.ErrRunToolAborted).LocalizedMessage(errors.LangEN)+" (req-9)",
		FormatToolError(errors.ErrRunToolAborted, "en", "req-9"))
	got := FormatToolError(errors.ErrInternalError.WithCause(errors.ErrRateLimited), "vi", "req-9")
	require.Contains(t, got, "INTERNAL_ERROR:")
	require.NotContains(t, got, "RATE_LIMITED")
}
