package model

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCitationLocator_AttachmentSourceHasAnEmptyKBIDAndItsAttachmentID(t *testing.T) {
	id := uuid.New()
	raw, err := json.Marshal(CitationLocator{AttachmentID: &id, FileID: id, FileName: "a.pdf", Section: []string{}, BlockIDs: []string{}, Snippet: "đoạn"})
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(raw, &wire))
	require.Equal(t, "", wire["kbId"])
	require.Equal(t, id.String(), wire["attachmentId"])
	require.Equal(t, "đoạn", wire["snippet"])

	var back CitationLocator
	require.NoError(t, json.Unmarshal(raw, &back))
	require.Equal(t, uuid.Nil, back.KBID)
	require.Equal(t, &id, back.AttachmentID)
}

func TestCitationLocator_KBSourceKeepsItsKBIDAndNoAttachmentID(t *testing.T) {
	kb := uuid.New()
	raw, err := json.Marshal(CitationLocator{FileID: uuid.New(), KBID: kb, FileName: "a.pdf"})
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(raw, &wire))
	require.Equal(t, kb.String(), wire["kbId"])
	require.NotContains(t, wire, "attachmentId")
	var back CitationLocator
	require.NoError(t, json.Unmarshal(raw, &back))
	require.Equal(t, kb, back.KBID)
}

func TestCitationLocator_KeepsTheOriginalFieldOrder(t *testing.T) {
	kb, file := uuid.MustParse("3c2f8d4b-0000-4000-8000-000000000003"), uuid.MustParse("2b1e7c3a-0000-4000-8000-000000000002")
	raw, err := json.Marshal(CitationLocator{FileID: file, KBID: kb, FileName: "a.pdf", KBName: "KB", Section: []string{}, BlockIDs: []string{}, Locators: []json.RawMessage{}, Snippet: "s"})
	require.NoError(t, err)
	require.Equal(t, `{"fileId":"`+file.String()+`","kbId":"`+kb.String()+`","fileName":"a.pdf","kbName":"KB","section":[],"pageStart":null,"pageEnd":null,"blockIds":[],"score":0,"locators":[],"snippet":"s"}`, string(raw))
}
