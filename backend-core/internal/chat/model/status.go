package model

import (
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// StatusKey names a data-status label; labels are localized here because run-view renders them verbatim (B2-9).
type StatusKey string

const (
	StatusSearchingKB       StatusKey = "searching_kb"
	StatusReadingKB         StatusKey = "reading_kb"
	StatusRetryingSearch    StatusKey = "retrying_search"
	StatusKBDeleted         StatusKey = "kb_deleted"
	StatusCheckingCitations StatusKey = "checking_citations"
	StatusCompacting        StatusKey = "compacting"
	StatusSteered           StatusKey = "steered"
	// StatusCallingApp is a template: StatusLabelFor fills statusAppPlaceholder with the App's display name.
	StatusCallingApp StatusKey = "calling_app"
	// StatusMCPUnavailable and StatusComposioUnavailable name the server or toolkit the run lost (R8); the UI finds
	// them by the key and keeps them in the settled answer. MCP is emitted once per dropped server.
	StatusMCPUnavailable      StatusKey = "mcp_unavailable"
	StatusComposioUnavailable StatusKey = "composio_unavailable"

	statusAppPlaceholder    = "{app}"
	statusServerPlaceholder = "{server}"
)

var statusLabels = map[StatusKey][2]string{ // [vi, en]
	StatusSearchingKB:         {"Đang tìm trong KB…", "Searching the KB…"},
	StatusReadingKB:           {"Đang đọc tài liệu…", "Reading the document…"},
	StatusRetryingSearch:      {"Đang tìm lại với câu hỏi khác…", "Searching again with another query…"},
	StatusKBDeleted:           {"KB đã bị xoá", "The KB was deleted"},
	StatusCheckingCitations:   {"Đang kiểm tra trích dẫn…", "Checking citations…"},
	StatusCompacting:          {"Đang tóm tắt hội thoại cũ…", "Summarizing earlier messages…"},
	StatusSteered:             {"Đã nhận chỉ dẫn mới", "New instruction received"},
	StatusCallingApp:          {"Đang gọi {app}…", "Calling {app}…"},
	StatusMCPUnavailable:      {"Không kết nối được {server}", "Could not reach {server}"},
	StatusComposioUnavailable: {"Không kết nối được {server}", "Could not reach {server}"},
}

func StatusLabel(key StatusKey, lang errors.Lang) string {
	labels := statusLabels[key]
	if lang == errors.LangEN {
		return labels[1]
	}
	return labels[0]
}

// StatusLabelFor is StatusLabel with the App or server name filled in, for the keys that name one.
func StatusLabelFor(key StatusKey, lang errors.Lang, app string) string {
	label := strings.ReplaceAll(StatusLabel(key, lang), statusAppPlaceholder, app)
	return strings.ReplaceAll(label, statusServerPlaceholder, app)
}
