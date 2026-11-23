package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	attachmentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

var (
	reportID = uuid.MustParse("7a1d5c0e-0000-4000-8000-0000000000a1")
	sheetID  = uuid.MustParse("7a1d5c0e-0000-4000-8000-0000000000a2")
	bigID    = uuid.MustParse("7a1d5c0e-0000-4000-8000-0000000000a3")
)

const reportMarkdown = "[trang 1]\n\nDoanh thu quý một tăng mười phần trăm.\n\n[trang 2]\n\nChi phí giảm năm phần trăm.\n\n[trang 3]\n\nLợi nhuận đạt mục tiêu."

// fakeResolver answers ResolveForRun from a fixed set, in the order of the parts, and records what it was asked.
type fakeResolver struct {
	mu       sync.Mutex
	known    map[uuid.UUID]attachmentmodel.ResolvedAttachment
	calls    [][]model.FilePart
	conv     []uuid.UUID
	resolveF func() error
	// images are the bytes LoadImage answers; imageErr fails it; imageReads counts the reads.
	images     map[uuid.UUID][]byte
	imageErr   error
	imageReads int
}

func (f *fakeResolver) LoadImage(_ context.Context, _, id uuid.UUID) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.imageReads++
	if f.imageErr != nil {
		return nil, f.imageErr
	}
	return f.images[id], nil
}

func newFakeResolver(items ...attachmentmodel.ResolvedAttachment) *fakeResolver {
	r := &fakeResolver{known: map[uuid.UUID]attachmentmodel.ResolvedAttachment{}}
	for _, item := range items {
		r.known[item.ID] = item
	}
	return r
}

func (f *fakeResolver) ResolveForRun(_ context.Context, conversationID uuid.UUID, parts []model.FilePart) ([]attachmentmodel.ResolvedAttachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, parts)
	f.conv = append(f.conv, conversationID)
	if f.resolveF != nil {
		if err := f.resolveF(); err != nil {
			return nil, err
		}
	}
	var out []attachmentmodel.ResolvedAttachment
	for _, part := range parts {
		if item, ok := f.known[part.AttachmentID]; ok {
			out = append(out, item)
		}
	}
	return out, nil
}

func inlineReport() attachmentmodel.ResolvedAttachment {
	return attachmentmodel.ResolvedAttachment{ID: reportID, Name: "Báo cáo.pdf", MediaType: "application/pdf", Mode: attachmentmodel.ModeInline, PageCount: 3, Markdown: reportMarkdown}
}

// fakeSearcher is attachment_search: it records the conversation and the input and answers like ragx.
type fakeSearcher struct {
	mu     sync.Mutex
	convs  []uuid.UUID
	inputs []map[string]any
}

func (f *fakeSearcher) CallAttachmentSearch(_ context.Context, conversationID uuid.UUID, input json.RawMessage) (ragx.ToolResult, error) {
	var decoded map[string]any
	if err := json.Unmarshal(input, &decoded); err != nil {
		return ragx.ToolResult{}, err
	}
	f.mu.Lock()
	f.convs, f.inputs = append(f.convs, conversationID), append(f.inputs, decoded)
	f.mu.Unlock()
	raw, _ := json.Marshal(map[string]any{"insufficientEvidence": false, "results": []map[string]any{{
		"source": 1, "chunkId": "att-c-1", "fileId": bigID.String(), "fileName": "Hợp đồng.pdf", "fileVersion": 1,
		"nodeId": "9b2f0c1e-0000-4000-8000-000000000001", "section": []string{}, "pageStart": 7, "pageEnd": 7, "score": 0.8,
		"blocks": []map[string]any{{"label": "[1.1]", "blockId": "b-att", "text": "Điều khoản bảo hành 24 tháng.", "locator": map[string]any{"kind": "pdf_bbox", "page": 7}}},
	}}})
	return ragx.ToolResult{Data: raw}, nil
}

// seedFiles stores a user message that carries these files, like BeginRun would have.
func (h *harness) seedFiles(text string, files ...attachmentmodel.ResolvedAttachment) {
	parts := []map[string]any{{"type": "text", "text": text}}
	for _, f := range files {
		parts = append(parts, map[string]any{"type": "file", "mediaType": f.MediaType, "filename": f.Name, "url": attachmentmodel.URLScheme + f.ID.String()})
	}
	raw, _ := json.Marshal(parts)
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.messages = append(h.store.messages, convmodel.Message{ID: "u-" + uuid.NewString(), Role: "user", Seq: int64(len(h.store.messages) + 1), Parts: raw})
}

func (h *harness) withAttachments(resolver *fakeResolver, searcher *fakeSearcher) {
	h.deps.Attachments = resolver
	h.deps.AttachmentTools = searcher
}

func (h *harness) runWithFiles(t *testing.T, text string, files ...attachmentmodel.ResolvedAttachment) []model.Event {
	t.Helper()
	h.seedFiles(text, files...)
	terminal, err := h.service(t).Execute(tenant.WithID(context.Background(), testOrgID), h.input())
	require.NoError(t, err)
	require.NotNil(t, terminal)
	return append(h.sink.all(), terminal)
}

func TestPrompt_InlineAttachmentBecomesATextBlock(t *testing.T) {
	h := newHarness(t)
	resolver := newFakeResolver(inlineReport())
	h.withAttachments(resolver, &fakeSearcher{})
	h.server.Push(genkitxtest.Turn{Text: "Doanh thu tăng 10%.[1]", InputTokens: 10, OutputTokens: 3})

	h.runWithFiles(t, "Doanh thu quý một?", inlineReport())

	texts := userTexts(h.server.Requests()[0])
	require.Len(t, texts, 2, "one block for the file, then the question")
	require.True(t, strings.HasPrefix(texts[0], "Tệp đính kèm \"Báo cáo.pdf\" (3 trang):\n"), texts[0])
	require.Contains(t, texts[0], "[trang 1 · nguồn 1]\n\nDoanh thu quý một tăng mười phần trăm.")
	require.Contains(t, texts[0], "[trang 3 · nguồn 3]\n\nLợi nhuận đạt mục tiêu.")
	require.Equal(t, "Doanh thu quý một?", texts[1], "the question stays the last user message")
	require.Equal(t, [][]model.FilePart{{{AttachmentID: reportID, Name: "Báo cáo.pdf", MediaType: "application/pdf"}}}, resolver.calls)
	require.Equal(t, []uuid.UUID{testConversationID}, resolver.conv)
	require.NotContains(t, h.offeredToolNames(0), "attachment_search", "an inline file needs no search tool")
	system := h.server.Requests()[0].Body["messages"].([]any)[0].(map[string]any)["content"].(string)
	require.Contains(t, system, "[trang N · nguồn k]", "the system prompt explains the page labels")
}

func TestPrompt_InlineAttachmentPagesAreNumberedSources(t *testing.T) {
	h := newHarness(t)
	sheet := attachmentmodel.ResolvedAttachment{ID: sheetID, Name: "Doanh số.xlsx", MediaType: "x", Mode: attachmentmodel.ModeInline, Markdown: "[sheet Q1]\n\nA | B\n1 | 2"}
	h.withAttachments(newFakeResolver(inlineReport(), sheet), &fakeSearcher{})
	h.deps.SnippetMaxRunes = 20
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền")}, InputTokens: 100, OutputTokens: 10},
		genkitxtest.Turn{Text: "Xong.", InputTokens: 300, OutputTokens: 20},
	)
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return searchData(false, chunkSpec{"c-1", 1, "Hoàn tiền trong 7 ngày."}), nil
	}

	events := h.runWithFiles(t, "Tổng hợp giúp", inlineReport(), sheet)

	sources := eventsOf[model.SourceDocument](events)
	require.Len(t, sources, 5, "three pages, one sheet, then the KB result")
	for i, want := range []string{"S1", "S2", "S3", "S4", "S5"} {
		require.Equal(t, want, sources[i].SourceID)
	}
	second := sources[1].Locator
	require.NotNil(t, second.AttachmentID)
	require.Equal(t, reportID, *second.AttachmentID)
	require.Equal(t, reportID, second.FileID)
	require.Equal(t, uuid.Nil, second.KBID, "an attachment source has no KB")
	require.Empty(t, second.KBName)
	require.NotNil(t, second.PageStart)
	require.Equal(t, 2, *second.PageStart)
	require.Equal(t, 2, *second.PageEnd)
	require.True(t, strings.HasPrefix(second.Snippet, "Chi phí giảm năm"), "the snippet is the page text, cut at the widget snippet bound: "+second.Snippet)
	require.True(t, strings.HasSuffix(second.Snippet, "…"), "cut with the same ellipsis KB sources use")
	require.Equal(t, "Báo cáo.pdf › trang 2", sources[1].Title)
	require.Equal(t, "Doanh số.xlsx", sources[3].Locator.FileName)
	require.Nil(t, sources[3].Locator.PageStart, "a sheet has no page")
	require.Nil(t, sources[3].Locator.PageEnd)
	require.NotEmpty(t, sources[3].Locator.Snippet)
	require.Nil(t, sources[4].Locator.AttachmentID, "the KB source is a KB source")
	require.Equal(t, testKBID, sources[4].Locator.KBID)
	raw, err := json.Marshal(second)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"kbId":""`)
}

func TestPrompt_IndexedAttachmentOffersAttachmentSearch(t *testing.T) {
	h := newHarness(t)
	big := attachmentmodel.ResolvedAttachment{ID: bigID, Name: "Hợp đồng.pdf", MediaType: "application/pdf", Mode: attachmentmodel.ModeIndexed, PageCount: 90}
	searcher := &fakeSearcher{}
	h.withAttachments(newFakeResolver(big), searcher)
	args, _ := json.Marshal(map[string]string{"query": "bảo hành", "conversationId": uuid.NewString()})
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: "attachment_search", Arguments: string(args)}}, InputTokens: 100, OutputTokens: 10},
		genkitxtest.Turn{Text: "Bảo hành 24 tháng.[1]", InputTokens: 300, OutputTokens: 20},
	)

	events := h.runWithFiles(t, "Bảo hành bao lâu?", big)

	require.Contains(t, h.offeredToolNames(0), "attachment_search")
	require.Contains(t, h.offeredToolNames(0), "kb_search", "the KB tools stay")
	texts := userTexts(h.server.Requests()[0])
	require.Equal(t, "Tệp đính kèm \"Hợp đồng.pdf\" lớn, dùng tool attachment_search để tra.", texts[0])
	require.Equal(t, []uuid.UUID{testConversationID}, searcher.convs, "the signed conversation is the run's, never the model's")
	require.Equal(t, "bảo hành", searcher.inputs[0]["query"])
	require.Empty(t, h.tools.seen(), "attachment_search never goes through the KB caller")
	sources := eventsOf[model.SourceDocument](events)
	require.Len(t, sources, 1)
	locator := sources[0].Locator
	require.NotNil(t, locator.AttachmentID)
	require.Equal(t, bigID, *locator.AttachmentID)
	require.Equal(t, uuid.Nil, locator.KBID)
	require.Equal(t, 7, *locator.PageStart)
	require.Equal(t, "Điều khoản bảo hành 24 tháng.", locator.Snippet)
}

func TestPrompt_ExpiredAttachmentNotice(t *testing.T) {
	h := newHarness(t)
	gone := attachmentmodel.ResolvedAttachment{ID: reportID, Name: "Báo cáo.pdf", MediaType: "application/pdf", Expired: true}
	h.withAttachments(newFakeResolver(gone), &fakeSearcher{})
	h.server.Push(genkitxtest.Turn{Text: "Tệp đã hết hạn.", InputTokens: 10, OutputTokens: 3})

	events := h.runWithFiles(t, "Đọc lại giúp", gone)

	require.Equal(t, "Tệp \"Báo cáo.pdf\" đã hết hạn.", userTexts(h.server.Requests()[0])[0])
	require.Empty(t, eventsOf[model.SourceDocument](events))
}

func TestPrompt_ImageAttachmentIsAPlaceholderUntilVision(t *testing.T) {
	h := newHarness(t)
	image := attachmentmodel.ResolvedAttachment{ID: reportID, Name: "ảnh.png", MediaType: "image/png", Mode: attachmentmodel.ModeImage}
	h.withAttachments(newFakeResolver(image), &fakeSearcher{})
	h.server.Push(genkitxtest.Turn{Text: "Chưa xem được ảnh.", InputTokens: 10, OutputTokens: 3})
	h.runWithFiles(t, "Ảnh này là gì?", image)
	require.Equal(t, "Ảnh \"ảnh.png\" chưa đọc được.", userTexts(h.server.Requests()[0])[0])
}

func TestHistory_KeepsFilePartsAcrossTurns(t *testing.T) {
	h := newHarness(t)
	h.withAttachments(newFakeResolver(inlineReport()), &fakeSearcher{})
	h.seedFiles("Doanh thu quý một?", inlineReport())
	h.store.mu.Lock()
	h.store.messages = append(h.store.messages, convmodel.Message{ID: "a-1", Role: "assistant", Seq: 2, Parts: json.RawMessage(`[{"type":"text","text":"Tăng 10%."}]`)})
	h.store.mu.Unlock()
	h.server.Push(genkitxtest.Turn{Text: "Chi phí giảm 5%.", InputTokens: 10, OutputTokens: 3})

	events := h.runWithFiles(t, "Còn chi phí?")

	texts := userTexts(h.server.Requests()[0])
	require.Len(t, texts, 3, "the first turn's file block, its question, the new question")
	require.Contains(t, texts[0], "Doanh thu quý một tăng mười phần trăm.")
	require.Equal(t, "Doanh thu quý một?", texts[1])
	require.Equal(t, "Còn chi phí?", texts[2])
	require.Len(t, eventsOf[model.SourceDocument](events), 3, "the earlier file's pages stay citable")
}

func TestPrompt_NoResolverReadsAFileAsExpired(t *testing.T) {
	h := newHarness(t)
	h.server.Push(genkitxtest.Turn{Text: "ok", InputTokens: 10, OutputTokens: 3})
	h.runWithFiles(t, "hi", inlineReport())
	require.Contains(t, userTexts(h.server.Requests()[0])[0], "đã hết hạn")
}

func TestPrompt_AResolverFailureFailsTheRun(t *testing.T) {
	h := newHarness(t)
	resolver := newFakeResolver(inlineReport())
	resolver.resolveF = func() error { return errors.ErrRagxUnavailable }
	h.withAttachments(resolver, &fakeSearcher{})
	h.seedFiles("hi", inlineReport())
	_, err := h.service(t).Execute(tenant.WithID(context.Background(), testOrgID), h.input())
	if err == nil {
		events := h.sink.all()
		require.NotEmpty(t, eventsOf[model.Start](events))
	}
	require.Empty(t, h.server.Requests(), "no model call is made without the file the user attached")
}

func TestAttachmentSearch_SignsTheRunConversation(t *testing.T) {
	h := newHarness(t)
	big := attachmentmodel.ResolvedAttachment{ID: bigID, Name: "Hợp đồng.pdf", MediaType: "application/pdf", Mode: attachmentmodel.ModeIndexed}
	searcher := &fakeSearcher{}
	h.withAttachments(newFakeResolver(big), searcher)
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "c", Name: "attachment_search", Arguments: `{"query":"x","conversationId":"` + uuid.NewString() + `","kbId":"y"}`}}, InputTokens: 1, OutputTokens: 1},
		genkitxtest.Turn{Text: "ok", InputTokens: 1, OutputTokens: 1},
	)
	h.runWithFiles(t, "tìm", big)
	require.Equal(t, []uuid.UUID{testConversationID}, searcher.convs)
	require.NotContains(t, searcher.inputs[0], "kbId", "scope keys never reach the caller")
}

func TestValidate_FileLimitPerMessage(t *testing.T) {
	h := newHarness(t)
	h.deps.AttachmentMaxPerMessage = 20
	svc := h.service(t)
	request := func(n int) model.ChatRequest {
		files := make([]model.FilePart, n)
		for i := range files {
			files[i] = model.FilePart{AttachmentID: uuid.New(), Name: "f.txt", MediaType: "text/plain"}
		}
		return model.ChatRequest{ConversationID: testConversationID, Trigger: model.TriggerSubmit,
			Message: model.UserMessage{ID: "u1", Text: "đọc", Files: files}}
	}
	require.NoError(t, svc.Validate(request(20)))
	err := svc.Validate(request(21))
	require.ErrorIs(t, err, errors.ErrAttachmentLimitReached)
	require.Equal(t, attachmentmodel.ScopeMessage, errors.ToAppError(err).Details[attachmentmodel.DetailScope])
}

func TestBegin_WidgetAndMCPRejectFileParts(t *testing.T) {
	h := newHarness(t)
	svc := h.service(t)
	for _, channel := range []model.Channel{model.ChannelWidget, model.ChannelMCP} {
		request := widgetRequest(uuid.Nil)
		request.Channel = channel
		request.Message.Files = []model.FilePart{{AttachmentID: uuid.New(), Name: "f.txt", MediaType: "text/plain"}}
		err := svc.Validate(request)
		require.ErrorIs(t, err, errors.ErrValidationFailed, string(channel))
		require.Contains(t, fmt.Sprint(errors.ToAppError(err).Details), "message.parts", string(channel))
	}
}

type fakeGate struct {
	err   error
	calls int
	parts []model.FilePart
	// stored is what core's row says about an attachment (name, media type); a part without an entry is echoed.
	stored map[uuid.UUID]model.FilePart
}

func (g *fakeGate) CheckForSend(_ context.Context, _ uuid.UUID, parts []model.FilePart) ([]model.FilePart, error) {
	g.calls++
	g.parts = parts
	if g.err != nil {
		return nil, g.err
	}
	out := make([]model.FilePart, len(parts))
	for i, part := range parts {
		out[i] = part
		if row, ok := g.stored[part.AttachmentID]; ok {
			out[i] = row
		}
	}
	return out, nil
}

func TestBegin_ProcessingAttachmentIsRefused(t *testing.T) {
	f := &chatFakes{}
	gate := &fakeGate{err: errors.ErrAttachmentNotReady}
	svc := service.NewChatService(service.ChatDeps{Attachments: gate, Checks: f, Store: f, Jobs: f, Stream: f, Control: f, Config: testChatConfig(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return testNow }})
	request := submitRequest(nil)
	request.Message.Files = []model.FilePart{{AttachmentID: reportID, Name: "Báo cáo.pdf", MediaType: "application/pdf"}}

	_, err := svc.Begin(context.Background(), request)

	require.ErrorIs(t, err, errors.ErrAttachmentNotReady)
	require.NotContains(t, f.steps(), stepBegin, "no run row is written")
	require.NotContains(t, f.steps(), stepPublish)
	require.Equal(t, request.Message.Files, gate.parts)

	// A message without files never asks the gate; a gate that agrees lets the run begin.
	gate.err, gate.calls = nil, 0
	plain := submitRequest(nil)
	_, err = svc.Begin(context.Background(), plain)
	require.NoError(t, err)
	require.Zero(t, gate.calls)
	_, err = svc.Begin(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, 1, gate.calls)
}

func TestBegin_FilesWithoutAGateAreRefused(t *testing.T) {
	f := &chatFakes{}
	svc := service.NewChatService(service.ChatDeps{Checks: f, Store: f, Jobs: f, Stream: f, Control: f, Config: testChatConfig(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return testNow }})
	request := submitRequest(nil)
	request.Message.Files = []model.FilePart{{AttachmentID: reportID}}
	_, err := svc.Begin(context.Background(), request)
	require.ErrorIs(t, err, errors.ErrAttachmentNotFound)
}
