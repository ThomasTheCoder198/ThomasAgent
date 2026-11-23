package ragx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	opPresignAttachment  = "presign_attachment"
	opConfirmAttachment  = "confirm_attachment"
	opGetAttachment      = "get_attachment"
	opAttachmentContent  = "get_attachment_content"
	opAttachmentImage    = "get_attachment_image"
	opDeleteAttachment   = "delete_attachment"
	opCopyAttachmentToKB = "copy_attachment_to_kb"

	// ToolAttachmentSearch searches the conversation's own attachments; its token carries cv and never kb.
	ToolAttachmentSearch ToolName = "attachment_search"

	fieldQuery = "query"
)

// attachmentCall opens a call whose token names the conversation (claim cv) and no KB: an attachment route is the
// conversation's, never the Agent's.
func (c *Caller) attachmentCall(ctx context.Context, operation string, scope apptoken.Scope, conversationID uuid.UUID, timeout time.Duration) (call, error) {
	return c.beginClaims(ctx, operation, apptoken.Claims{Scope: scope, ConversationID: conversationID.String()}, timeout)
}

// doAttachmentData runs one bounded attachment call and decodes its {data} envelope.
func doAttachmentData[T any](c *Caller, ctx context.Context, operation string, scope apptoken.Scope, conversationID uuid.UUID, send sendFunc) (T, error) {
	var zero T
	cl, err := c.attachmentCall(ctx, operation, scope, conversationID, c.cfg.RequestTimeout)
	if err != nil {
		return zero, err
	}
	defer cl.cancel()
	body, err := readJSON[dataBody[T]](c, cl, send)
	return body.Data, err
}

// PresignAttachment asks ragx for the browser's upload ticket; ragx creates the attachment row under the conversation
// of the token.
func (c *Caller) PresignAttachment(ctx context.Context, conversationID uuid.UUID, in AttachmentUploadInput) (ChatAttachmentUpload, error) {
	return doAttachmentData[ChatAttachmentUpload](c, ctx, opPresignAttachment, apptoken.ScopeAttachmentWrite, conversationID, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.PresignAttachment(ctx, &PresignAttachmentParams{}, in, editors...)
	})
}

// ConfirmAttachment tells ragx the bytes are in place so it starts extraction.
func (c *Caller) ConfirmAttachment(ctx context.Context, conversationID, attachmentID uuid.UUID) (ChatAttachment, error) {
	return doAttachmentData[ChatAttachment](c, ctx, opConfirmAttachment, apptoken.ScopeAttachmentWrite, conversationID, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.ConfirmAttachment(ctx, attachmentID, &ConfirmAttachmentParams{}, editors...)
	})
}

// AttachmentStatus reads status, mode, page count and error code: core stores none of them.
func (c *Caller) AttachmentStatus(ctx context.Context, conversationID, attachmentID uuid.UUID) (ChatAttachment, error) {
	return doAttachmentData[ChatAttachment](c, ctx, opGetAttachment, apptoken.ScopeAttachmentRead, conversationID, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.GetAttachment(ctx, attachmentID, &GetAttachmentParams{}, editors...)
	})
}

// AttachmentContent reads the extracted markdown of an inline attachment (a run's prompt input).
func (c *Caller) AttachmentContent(ctx context.Context, conversationID, attachmentID uuid.UUID) (AttachmentContent, error) {
	return doAttachmentData[AttachmentContent](c, ctx, opAttachmentContent, apptoken.ScopeAttachmentRead, conversationID, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.GetAttachmentContent(ctx, attachmentID, &GetAttachmentContentParams{}, editors...)
	})
}

// AttachmentImage reads an image attachment's bytes; more than maxBytes is ATTACHMENT_FAILED (ragx already refuses an
// image over its own limit, so this only guards a misconfigured pair).
func (c *Caller) AttachmentImage(ctx context.Context, conversationID, attachmentID uuid.UUID, maxBytes int64) ([]byte, error) {
	cl, err := c.attachmentCall(ctx, opAttachmentImage, apptoken.ScopeAttachmentRead, conversationID, c.cfg.RequestTimeout)
	if err != nil {
		return nil, err
	}
	defer cl.cancel()
	res, err := c.api.GetAttachmentImage(cl.ctx, attachmentID, &GetAttachmentImageParams{}, cl.editors...)
	if err := c.check(cl, res, err); err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, errors.ErrRagxUnavailable.WithCause(fmt.Errorf("read ragx attachment image: %w", err))
	}
	if int64(len(raw)) > maxBytes {
		return nil, errors.ErrAttachmentFailed.WithCause(errors.ErrRagxResponseTooLarge)
	}
	return raw, nil
}

// DeleteAttachment removes the attachment's bytes and index points. A 404 counts as done: ragx's own sweep may have
// removed it first, and the purge job must still be able to drop its row.
func (c *Caller) DeleteAttachment(ctx context.Context, conversationID, attachmentID uuid.UUID) error {
	cl, err := c.attachmentCall(ctx, opDeleteAttachment, apptoken.ScopeAttachmentWrite, conversationID, c.cfg.RequestTimeout)
	if err != nil {
		return err
	}
	defer cl.cancel()
	res, err := c.api.DeleteAttachment(cl.ctx, attachmentID, &DeleteAttachmentParams{}, cl.editors...)
	if err == nil && res.StatusCode == http.StatusNotFound {
		_ = res.Body.Close()
		c.logCall(cl, res.StatusCode, "", nil)
		return nil
	}
	if err := c.check(cl, res, err); err != nil {
		return err
	}
	return res.Body.Close()
}

// CopyAttachmentToKB copies the attachment into the Agent's KB inside ragx (bytes never pass through core). It is the
// one attachment call whose token carries both cv and kb.
func (c *Caller) CopyAttachmentToKB(ctx context.Context, conversationID, kbID, attachmentID uuid.UUID) (KbFile, error) {
	var zero KbFile
	claims := apptoken.Claims{Scope: apptoken.ScopeKBWrite, KnowledgeBaseID: kbID.String(), ConversationID: conversationID.String()}
	cl, err := c.beginClaims(ctx, opCopyAttachmentToKB, claims, c.cfg.RequestTimeout)
	if err != nil {
		return zero, err
	}
	defer cl.cancel()
	body, err := readJSON[dataBody[KbFile]](c, cl, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.CopyAttachmentToKB(ctx, attachmentID, &CopyAttachmentToKBParams{}, editors...)
	})
	return body.Data, err
}

// CallAttachmentSearch runs attachment_search for a run's conversation. Whatever the model sent, the body is exactly
// {query}: the conversation comes from the signed token, never from the input.
func (c *Caller) CallAttachmentSearch(ctx context.Context, conversationID uuid.UUID, input json.RawMessage) (ToolResult, error) {
	if conversationID == uuid.Nil {
		return ToolResult{}, errors.ErrInternalError.WithCause(errors.ErrToolWithoutConversation)
	}
	body, err := attachmentSearchBody(input)
	if err != nil {
		return ToolResult{}, err
	}
	start := time.Now()
	cl, err := c.attachmentCall(ctx, opToolPrefix+string(ToolAttachmentSearch), apptoken.ScopeAttachmentSearch, conversationID, c.cfg.ToolTimeout)
	if err != nil {
		return ToolResult{}, err
	}
	defer cl.cancel()
	req, err := http.NewRequestWithContext(cl.ctx, http.MethodPost, c.base.JoinPath(apiPrefix, toolsPath, string(ToolAttachmentSearch)).String(), bytes.NewReader(body))
	if err != nil {
		return ToolResult{}, errors.ErrInternalError.WithCause(fmt.Errorf("build ragx tool request: %w", err))
	}
	req.Header.Set(httpx.HeaderContentType, httpx.MediaTypeJSON)
	markRepeatable(req.Header)
	for _, edit := range cl.editors {
		if err := edit(cl.ctx, req); err != nil {
			return ToolResult{}, errors.ErrInternalError.WithCause(err)
		}
	}
	res, err := c.http.Do(req) //nolint:bodyclose // check and readToolData close the body
	traceID := responseTraceID(res)
	failure := c.check(cl, res, err)
	var data json.RawMessage
	if failure == nil {
		data, failure = c.readToolData(res)
	}
	errorCode := ""
	if failure != nil {
		errorCode = string(errors.CodeOf(failure))
	}
	c.toolLog.Tool(cl.ctx, calllog.ToolCall{App: appRagx, Tool: string(ToolAttachmentSearch), Duration: time.Since(start), ErrorCode: errorCode, RagxTraceID: traceID})
	if failure != nil {
		return ToolResult{TraceID: traceID}, failure
	}
	return ToolResult{Data: data, TraceID: traceID}, nil
}

// attachmentSearchBody keeps the query and drops everything else the model wrote.
func attachmentSearchBody(input json.RawMessage) ([]byte, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(input, &object); err != nil || object == nil {
		return nil, errors.FieldError(fieldInput, errors.FieldCodeInvalid).WithCause(errors.ErrToolInputNotObject)
	}
	var query string
	if err := json.Unmarshal(object[fieldQuery], &query); err != nil || query == "" {
		return nil, errors.FieldError(fieldQuery, errors.FieldCodeRequired)
	}
	body, err := json.Marshal(map[string]string{fieldQuery: query})
	if err != nil {
		return nil, errors.ErrInternalError.WithCause(err)
	}
	return body, nil
}
