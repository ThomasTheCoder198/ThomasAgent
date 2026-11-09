package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type storedMessages struct {
	VisitorMessageReader
	messages []convmodel.Message
}

func (s storedMessages) ListLatest(context.Context, postgres.DBTX, uuid.UUID, int) ([]convmodel.Message, error) {
	return s.messages, nil
}

type previewSpy struct {
	kb, file uuid.UUID
	calls    int
}

func (p *previewSpy) FilePreview(_ context.Context, kb, file uuid.UUID) (ragx.FilePreview, error) {
	p.calls++
	p.kb, p.file = kb, file
	return ragx.FilePreview{FileId: file, Version: 3, Blocks: []ragx.PreviewBlock{{BlockId: "b1", Text: "one"}, {BlockId: "b2", Text: "two"}}}, nil
}

type previewFixture struct {
	svc          VisitorService
	spy          *previewSpy
	claims       model.VisitorClaims
	ctx          context.Context
	conversation uuid.UUID
	kb, file     uuid.UUID
}

func newPreviewFixture(t *testing.T, visibility model.CitationVisibility) previewFixture {
	t.Helper()
	agent, widget, conversation, kb, file := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	parts, err := json.Marshal([]map[string]any{
		{"type": "text", "text": "answer [1]"},
		{"type": "source-document", "sourceId": "S1", "providerMetadata": map[string]any{"thomas": map[string]any{
			"n": 1, "kbId": kb.String(), "fileId": file.String(), "blockIds": []string{"b2"}}}},
	})
	require.NoError(t, err)
	spy := &previewSpy{}
	svc := NewVisitorService(VisitorServiceParams{
		Widgets:  &fakeRepo{widgets: map[uuid.UUID]model.Widget{agent: {ID: widget, AgentID: agent, CitationVisibility: visibility}}},
		Visitors: ownedHistoryRepo{org: "org-a", widget: widget, visitor: "vis-a", conversation: conversation},
		Messages: storedMessages{messages: []convmodel.Message{{ID: "m1", Role: "assistant", Parts: parts}}},
		Previews: spy, ScanLimit: 50,
	})
	return previewFixture{svc: svc, spy: spy, ctx: tenant.WithID(t.Context(), "org-a"), conversation: conversation, kb: kb, file: file,
		claims: model.VisitorClaims{TenantID: "org-a", AgentID: agent, WidgetID: widget, VisitorID: "vis-a"}}
}

func TestSourcePreview_ViewerWidgetReturnsBlocksAndTheCitedBlockIDs(t *testing.T) {
	f := newPreviewFixture(t, model.CitationViewer)
	got, err := f.svc.PublicSourcePreview(f.ctx, f.claims, f.conversation, 1)
	require.NoError(t, err)
	require.Equal(t, []string{"b2"}, got.BlockIDs)
	require.Len(t, got.Preview.Blocks, 2)
	require.Equal(t, f.kb, f.spy.kb, "the KB comes from the stored locator, never the client")
	require.Equal(t, f.file, f.spy.file)
}

func TestSourcePreview_IsNotFoundForSnippetWidgetsUncitedSourcesAndOtherVisitors(t *testing.T) {
	f := newPreviewFixture(t, model.CitationSnippet)
	_, err := f.svc.PublicSourcePreview(f.ctx, f.claims, f.conversation, 1)
	require.ErrorIs(t, err, errors.ErrNotFound)

	f = newPreviewFixture(t, model.CitationViewer)
	_, err = f.svc.PublicSourcePreview(f.ctx, f.claims, f.conversation, 2)
	require.ErrorIs(t, err, errors.ErrNotFound, "source 2 was never stored")
	_, err = f.svc.PublicSourcePreview(f.ctx, f.claims, f.conversation, 0)
	require.ErrorIs(t, err, errors.ErrNotFound)

	other := f.claims
	other.VisitorID = "vis-b"
	_, err = f.svc.PublicSourcePreview(f.ctx, other, f.conversation, 1)
	require.ErrorIs(t, err, errors.ErrConversationNotFound)
	require.Zero(t, f.spy.calls, "no ragx call for any refused request")
}
