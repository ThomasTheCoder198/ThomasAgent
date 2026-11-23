package service_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	attachmentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

const evidenceBound = 400

// longPage is a text page the way a real PDF extraction gives one: many paragraphs, one of which states the claim.
func longPage(number int, fact string) string {
	var paragraphs []string
	for i := 0; i < 30; i++ {
		paragraphs = append(paragraphs, fmt.Sprintf("Đoạn đệm %d của trang %d nói về lịch họp, địa điểm và các thủ tục hành chính khác của công ty.", i, number))
		if i == 17 {
			paragraphs = append(paragraphs, fact)
		}
	}
	return fmt.Sprintf("[trang %d]\n\n%s", number, strings.Join(paragraphs, "\n\n"))
}

// pairEvidence returns the evidence strings of the pairs the decision model was asked about, in order.
func pairEvidence(t *testing.T, decisions *genkitxtest.DecisionsServer) []string {
	t.Helper()
	require.NotEmpty(t, decisions.Requests())
	raw, err := json.Marshal(decisions.Requests()[0].Body["state"])
	require.NoError(t, err)
	var state struct {
		Pairs []struct{ Claim, Evidence string } `json:"pairs"`
	}
	require.NoError(t, json.Unmarshal(raw, &state))
	var out []string
	for _, pair := range state.Pairs {
		out = append(out, pair.Evidence)
	}
	return out
}

// E2E 5.2 row 1g: a correct citation of an inline multi-page PDF was flagged. The judge was given the cited page whole,
// however long (a KB block is a paragraph); it now gets the cited page's paragraphs that carry the claim, bounded like
// KB evidence, while a short .txt page and a KB block are sent unchanged.
func TestCitationCheck_AttachmentPageEvidenceIsTheClaimsParagraphsBounded(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9, 0.9, 0.9))
	h := newHarness(t, withCitationCheck(decisions))
	h.deps.Config.CitationEvidenceMaxRunes = evidenceBound
	const revenue = "Doanh thu năm 2025 đạt $482,000, tăng so với năm trước."
	pdf := attachmentmodel.ResolvedAttachment{ID: reportID, Name: "bc.pdf", MediaType: "application/pdf", Mode: attachmentmodel.ModeInline, PageCount: 2,
		Markdown: longPage(1, revenue) + "\n\n" + longPage(2, "Chi phí vận hành là $120,000.")}
	txt := attachmentmodel.ResolvedAttachment{ID: sheetID, Name: "ghi-chu.txt", MediaType: "text/plain", Mode: attachmentmodel.ModeInline, Markdown: "Khách hàng chính là Acme."}
	h.withAttachments(newFakeResolver(pdf, txt), &fakeSearcher{})
	h.server.Push(genkitxtest.Turn{Text: "Doanh thu là $482,000 [1]. Chi phí vận hành là $120,000 [2]. Khách hàng chính là Acme [3]."})

	h.runWithFiles(t, "Tóm tắt", pdf, txt)

	evidence := pairEvidence(t, decisions)
	require.Len(t, evidence, 3)
	require.Contains(t, evidence[0], revenue, "the page's paragraph that states the claim reaches the judge")
	require.LessOrEqual(t, utf8.RuneCountInString(evidence[0]), evidenceBound, "bounded like KB evidence")
	require.NotContains(t, evidence[0], "Đoạn đệm 29", "not the whole page")
	require.NotContains(t, evidence[0], "[trang", "no page marker leaks into the evidence")
	require.Contains(t, evidence[1], "Chi phí vận hành là $120,000.")
	require.Equal(t, "Khách hàng chính là Acme.", evidence[2], "a short page is sent as it is")
}

func TestCitationCheck_AttachmentWithoutABoundSendsTheWholePage(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9))
	h := newHarness(t, withCitationCheck(decisions))
	pdf := attachmentmodel.ResolvedAttachment{ID: reportID, Name: "bc.pdf", MediaType: "application/pdf", Mode: attachmentmodel.ModeInline, PageCount: 1,
		Markdown: longPage(1, "Doanh thu năm 2025 đạt $482,000.")}
	h.withAttachments(newFakeResolver(pdf), &fakeSearcher{})
	h.server.Push(genkitxtest.Turn{Text: "Doanh thu là $482,000 [1]."})

	h.runWithFiles(t, "Tóm tắt", pdf)

	require.Contains(t, pairEvidence(t, decisions)[0], "Đoạn đệm 29", "0 means no bound")
}
