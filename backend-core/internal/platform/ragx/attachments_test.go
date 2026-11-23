package ragx

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

var (
	testConversation = uuid.MustParse("1d48607e-cb02-4ac0-aa3e-9970236671df")
	testAttachment   = uuid.MustParse("7a1d5c0e-2b3f-4a6d-9c8e-5f4b3a2d1c0b")
)

const attachmentJSON = `{"id":"7a1d5c0e-2b3f-4a6d-9c8e-5f4b3a2d1c0b","conversationId":"1d48607e-cb02-4ac0-aa3e-9970236671df","name":"a.pdf",` +
	`"mediaType":"application/pdf","sizeBytes":5,"status":"processing","mode":null,"pageCount":null,"errorCode":null,` +
	`"createdAt":"2026-11-22T00:00:00Z","expiresAt":"2026-12-22T00:00:00Z"}`

func envelope(data string) string { return `{"data":` + data + `,"meta":{"requestId":"x"}}` }

func TestAttachmentCalls_SignTheConversationAndNeverTheKB(t *testing.T) {
	caller, requests, _, _ := newCaller(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/attachments/uploads":
			writeJSON(w, http.StatusCreated, envelope(`{"attachment":`+attachmentJSON+`,"upload":{"url":"http://minio/x","fields":{"k":"v"}},"expiresAt":"2026-11-22T00:10:00Z"}`))
		case "/v1/attachments/" + testAttachment.String() + "/content":
			writeJSON(w, http.StatusOK, envelope(`{"mode":"inline","markdown":"# hi","pageCount":1,"tokenEstimate":2}`))
		default:
			writeJSON(w, http.StatusOK, envelope(attachmentJSON))
		}
	})
	ctx := orgContext()
	upload, err := caller.PresignAttachment(ctx, testConversation, AttachmentUploadInput{AttachmentId: testAttachment, Name: "a.pdf", SizeBytes: 5})
	require.NoError(t, err)
	require.Equal(t, "http://minio/x", upload.Upload.Url)
	_, err = caller.ConfirmAttachment(ctx, testConversation, testAttachment)
	require.NoError(t, err)
	status, err := caller.AttachmentStatus(ctx, testConversation, testAttachment)
	require.NoError(t, err)
	require.Equal(t, ChatAttachmentStatus("processing"), status.Status)
	content, err := caller.AttachmentContent(ctx, testConversation, testAttachment)
	require.NoError(t, err)
	require.Equal(t, "# hi", *content.Markdown)

	want := []struct{ method, path, scope string }{
		{http.MethodPost, "/v1/attachments/uploads", "attachment:write"},
		{http.MethodPost, "/v1/attachments/" + testAttachment.String() + "/confirm", "attachment:write"},
		{http.MethodGet, "/v1/attachments/" + testAttachment.String(), "attachment:read"},
		{http.MethodGet, "/v1/attachments/" + testAttachment.String() + "/content", "attachment:read"},
	}
	require.Len(t, *requests, len(want))
	for i, w := range want {
		got := (*requests)[i]
		require.Equal(t, w.method, got.method)
		require.Equal(t, w.path, got.path)
		require.Equal(t, w.scope, got.claims["scp"], w.path)
		require.Equal(t, testConversation.String(), got.claims["cv"], w.path)
		require.NotContains(t, got.claims, "kb", w.path)
		require.Equal(t, testOrg, got.claims["oid"])
	}
	require.JSONEq(t, `{"attachmentId":"`+testAttachment.String()+`","name":"a.pdf","sizeBytes":5}`, string((*requests)[0].body))
}

func TestDeleteAttachment_AnAlreadyGoneAttachmentIsDeleted(t *testing.T) {
	status := http.StatusNoContent
	caller, requests, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) {
		if status == http.StatusNotFound {
			writeJSON(w, status, `{"error":{"code":"ATTACHMENT_NOT_FOUND"}}`)
			return
		}
		w.WriteHeader(status)
	})
	require.NoError(t, caller.DeleteAttachment(orgContext(), testConversation, testAttachment))
	status = http.StatusNotFound
	require.NoError(t, caller.DeleteAttachment(orgContext(), testConversation, testAttachment), "ragx's own sweep may have removed it first")
	status = http.StatusInternalServerError
	require.ErrorIs(t, caller.DeleteAttachment(orgContext(), testConversation, testAttachment), errors.ErrRagxUnavailable)
	got := (*requests)[0]
	require.Equal(t, http.MethodDelete, got.method)
	require.Equal(t, "attachment:write", got.claims["scp"])
	require.Equal(t, testConversation.String(), got.claims["cv"])
}

func TestCopyAttachmentToKB_SignsBothTheConversationAndTheKB(t *testing.T) {
	caller, requests, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusAccepted, envelope(`{"id":"`+testAttachment.String()+`","kbId":"`+testKB.String()+`","name":"a.pdf","version":1,"contentType":"application/pdf",`+
			`"sizeBytes":5,"sha256":"x","status":"pending","errorCode":"","degraded":false,"createdAt":"2026-11-22T00:00:00Z","updatedAt":"2026-11-22T00:00:00Z"}`))
	})
	file, err := caller.CopyAttachmentToKB(orgContext(), testConversation, testKB, testAttachment)
	require.NoError(t, err)
	require.Equal(t, testKB, file.KbId)
	got := (*requests)[0]
	require.Equal(t, "/v1/attachments/"+testAttachment.String()+"/copy-to-kb", got.path)
	require.Equal(t, "kb:write", got.claims["scp"])
	require.Equal(t, testConversation.String(), got.claims["cv"])
	require.Equal(t, testKB.String(), got.claims["kb"])
}

func TestAttachmentImage_RefusesMoreThanTheLimit(t *testing.T) {
	caller, requests, _, _ := newCaller(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("0123456789"))
	})
	bytes, err := caller.AttachmentImage(orgContext(), testConversation, testAttachment, 10)
	require.NoError(t, err)
	require.Equal(t, "0123456789", string(bytes))
	_, err = caller.AttachmentImage(orgContext(), testConversation, testAttachment, 9)
	require.ErrorIs(t, err, errors.ErrAttachmentFailed)
	require.Equal(t, "attachment:read", (*requests)[0].claims["scp"])
}

func TestCallAttachmentSearch_SignsTheConversationAndSendsOnlyTheQuery(t *testing.T) {
	toolLog := &fakeToolLog{}
	caller, requests, _, _ := newCallerWithToolLog(t, toolLog, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, `{"data":{"results":[],"insufficientEvidence":true},"meta":{"requestId":"x"}}`)
	})
	result, err := caller.CallAttachmentSearch(orgContext(), testConversation, json.RawMessage(`{"query":"giá","conversationId":"other","kbId":"x","orgId":"y"}`))
	require.NoError(t, err)
	require.JSONEq(t, `{"results":[],"insufficientEvidence":true}`, string(result.Data))
	got := (*requests)[0]
	require.Equal(t, "/v1/tools/attachment_search", got.path)
	require.JSONEq(t, `{"query":"giá"}`, string(got.body))
	require.Equal(t, "tool:attachment_search", got.claims["scp"])
	require.Equal(t, testConversation.String(), got.claims["cv"])
	require.NotContains(t, got.claims, "kb")
	require.Len(t, toolLog.calls, 1)
	require.Equal(t, "attachment_search", toolLog.calls[0].Tool)

	_, err = caller.CallAttachmentSearch(orgContext(), testConversation, json.RawMessage(`{"conversationId":"other"}`))
	require.Error(t, err, "a query is required")
	_, err = caller.CallAttachmentSearch(context.Background(), uuid.Nil, json.RawMessage(`{"query":"x"}`))
	require.ErrorIs(t, err, errors.ErrInternalError)
}
