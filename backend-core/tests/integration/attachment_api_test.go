package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	agentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/service"
	attachmentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/controller"
	attachmentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	attachmentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const (
	attachmentOrg      = "org-a"
	attachmentBasePath = "/api/v1/orgs/org-a/conversations/%s/attachments"
	ragxAttachments    = "/v1/attachments"
	maxFileBytes       = 104857600
	// fakeConversationID stands in for the conversation the token names; the service reads no conversation id from ragx.
	fakeConversationID = "00000000-0000-0000-0000-000000000000"
)

// attachmentRagx is a fake of ragx's attachment routes (contracts/openapi/ragx.v1.yaml): it keeps each attachment's
// status so a test can say "still processing", and answers KB lookups like kbResponder.
type attachmentRagx struct {
	mu       sync.Mutex
	status   map[string]string
	mode     map[string]string
	deleteAs int
	kbs      map[uuid.UUID]string
}

func newAttachmentRagx(kbs map[uuid.UUID]string) *attachmentRagx {
	return &attachmentRagx{status: map[string]string{}, mode: map[string]string{}, deleteAs: http.StatusNoContent, kbs: kbs}
}

func (a *attachmentRagx) setStatus(id, status, mode string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status[id], a.mode[id] = status, mode
}

func (a *attachmentRagx) setDeleteStatus(status int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deleteAs = status
}

func (a *attachmentRagx) attachment(id, conversation, name string) map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	status := a.status[id]
	if status == "" {
		status = "processing"
	}
	var mode any
	if a.mode[id] != "" {
		mode = a.mode[id]
	}
	return map[string]any{"id": id, "conversationId": conversation, "name": name, "mediaType": "application/pdf", "sizeBytes": 5,
		"status": status, "mode": mode, "pageCount": nil, "errorCode": nil,
		"createdAt": "2026-11-22T00:00:00Z", "expiresAt": "2026-12-22T00:00:00Z"}
}

func (a *attachmentRagx) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, ragxAttachments) {
			kbResponder(a.kbs)(w, r)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, ragxAttachments+"/")
		switch {
		case r.URL.Path == ragxAttachments+"/uploads":
			var body struct {
				AttachmentID string `json:"attachmentId"`
				Name         string `json:"name"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			writeJSONBody(w, http.StatusCreated, map[string]any{"data": map[string]any{
				"attachment": a.attachment(body.AttachmentID, fakeConversationID, body.Name),
				"upload":     map[string]any{"url": "http://minio.test/chat-attachments", "fields": map[string]string{"key": body.AttachmentID}},
				"expiresAt":  "2026-11-22T00:10:00Z"}, "meta": map[string]any{"requestId": "x"}})
		case strings.HasSuffix(rest, "/image"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("png"))
		case strings.HasSuffix(rest, "/content"):
			writeJSONBody(w, http.StatusOK, map[string]any{"data": map[string]any{"mode": "inline", "markdown": "hello", "pageCount": 1, "tokenEstimate": 2}})
		case strings.HasSuffix(rest, "/copy-to-kb"):
			writeJSONBody(w, http.StatusAccepted, map[string]any{"data": map[string]any{"id": uuid.NewString(), "kbId": uuid.NewString(), "name": "a.pdf", "version": 1,
				"contentType": "application/pdf", "sizeBytes": 5, "sha256": "x", "status": "pending", "errorCode": "", "degraded": false,
				"createdAt": "2026-11-22T00:00:00Z", "updatedAt": "2026-11-22T00:00:00Z"}, "meta": map[string]any{"requestId": "x"}})
		case r.Method == http.MethodDelete:
			a.mu.Lock()
			status := a.deleteAs
			a.mu.Unlock()
			if status >= http.StatusBadRequest {
				ragxError(status, "INTERNAL_ERROR")(w, r)
				return
			}
			w.WriteHeader(status)
		default:
			id := strings.TrimSuffix(rest, "/confirm")
			writeJSONBody(w, http.StatusOK, map[string]any{"data": a.attachment(id, fakeConversationID, "a.pdf"), "meta": map[string]any{"requestId": "x"}})
		}
	}
}

type attachmentFixture struct {
	*chatAPIFixture
	fake    *attachmentRagx
	service attachmentservice.AttachmentService
	agentID uuid.UUID
	kb      uuid.UUID
	other   uuid.UUID
}

func attachmentTestConfig() config.AttachmentConfig {
	return config.AttachmentConfig{MaxPerMessage: 20, MaxPerConversation: 100, ImageMaxBytes: 5242880, PreviewMaxBytes: 2097152, MaxFileBytes: maxFileBytes, Retention: 720 * time.Hour,
		PurgeInterval: time.Hour, PurgeBatch: 500, PurgeTimeout: time.Minute, OrphanGrace: 24 * time.Hour, ListFetchConcurrency: 4}
}

func newAttachmentFixture(t *testing.T) *attachmentFixture {
	t.Helper()
	f := newChatAPIFixture(t)
	kb := uuid.New()
	fake := newAttachmentRagx(map[uuid.UUID]string{kb: "Hợp đồng"})
	f.ragx.setResponder(fake.handler())
	pool := f.llm.pool
	agents := agentservice.NewAgentService(pool, agentrepository.NewAgentRepo(), f.ragx.caller(t, f.logs), newResolveService(f.llm), logger(t, f.logs))
	service := attachmentservice.NewAttachmentService(attachmentservice.Deps{
		DB: pool, Tx: postgres.NewTransactor(pool), Repo: attachmentrepository.NewAttachmentRepo(), Ragx: f.ragx.caller(t, f.logs),
		Agents: agents, Audit: audit.NewWriter(), Config: attachmentTestConfig(), Log: logger(t, f.logs),
	})
	c := attachmentcontroller.NewAttachmentController(service, pagination.Limits{Default: 50, Max: 100}, testMaxBodyBytes, nil, 0)
	f.router.POST(attachmentcontroller.CollectionPath, c.HandlePresign)
	f.router.GET(attachmentcontroller.CollectionPath, c.HandleList)
	f.router.GET(attachmentcontroller.ImagePath, c.HandleImage)
	f.router.GET(attachmentcontroller.ContentPath, c.HandleContent)
	f.router.GET(attachmentcontroller.ItemPath, c.HandleGet)
	f.router.DELETE(attachmentcontroller.ItemPath, c.HandleDelete)
	f.router.POST(attachmentcontroller.ConfirmPath, c.HandleConfirm)
	f.router.POST(attachmentcontroller.SaveToKBPath, c.HandleSaveToKB)
	agentID := uuid.MustParse(dataOf(t, send(f.router, http.MethodPost, "/api/v1/orgs/org-a/agents", `{"name":"A","kbId":"`+kb.String()+`"}`, nil))["id"].(string))
	return &attachmentFixture{chatAPIFixture: f, fake: fake, service: service, agentID: agentID, kb: kb, other: seedUser(t, pool, "other@test.local")}
}

func (f *attachmentFixture) path(conversation uuid.UUID, rest ...string) string {
	return fmt.Sprintf(attachmentBasePath, conversation) + strings.Join(rest, "")
}

func (f *attachmentFixture) asOther() map[string]string {
	return map[string]string{"X-Test-User-Id": f.other.String()}
}

// presign uploads one file as the default user (or the headers' user) and returns the attachment id.
func (f *attachmentFixture) presign(t *testing.T, conversation uuid.UUID, name string, headers map[string]string) string {
	t.Helper()
	res := send(f.router, http.MethodPost, f.path(conversation), `{"name":"`+name+`","sizeBytes":5}`, headers)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	return dataOf(t, res)["attachment"].(map[string]any)["id"].(string)
}

func (f *attachmentFixture) attachmentCalls() []ragxCall {
	var out []ragxCall
	for _, call := range f.ragx.calls() {
		if strings.HasPrefix(call.path, ragxAttachments) {
			out = append(out, call)
		}
	}
	return out
}

func attachmentErrorCode(t *testing.T, body string) string {
	t.Helper()
	var parsed struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &parsed), body)
	return parsed.Error.Code
}

func TestAttachment_OtherUsersConversationIs404(t *testing.T) {
	f := newAttachmentFixture(t)
	sweep := func(t *testing.T, conversation uuid.UUID, attachment string) {
		before := len(f.attachmentCalls())
		for _, request := range []struct{ method, path, body string }{
			{http.MethodPost, f.path(conversation), `{"name":"x.pdf","sizeBytes":5}`},
			{http.MethodGet, f.path(conversation), ""},
			{http.MethodGet, f.path(conversation, "/", attachment), ""},
			{http.MethodPost, f.path(conversation, "/", attachment, "/confirm"), ""},
			{http.MethodDelete, f.path(conversation, "/", attachment), ""},
			{http.MethodPost, f.path(conversation, "/", attachment, "/save-to-kb"), ""},
		} {
			res := send(f.router, request.method, request.path, request.body, nil)
			require.Equal(t, http.StatusNotFound, res.Code, request.method+" "+request.path)
			require.Equal(t, "CONVERSATION_NOT_FOUND", attachmentErrorCode(t, res.Body.String()))
		}
		require.Len(t, f.attachmentCalls(), before, "a refused route makes no ragx call")
	}

	t.Run("an existing conversation of another user", func(t *testing.T) {
		conversation := uuid.New()
		_, _, err := f.store.EnsureConversation(conversationContext(attachmentOrg, f.other), conversation, f.agentID, f.other)
		require.NoError(t, err)
		sweep(t, conversation, uuid.NewString())
	})
	t.Run("a conversation not created yet whose first attachment is another user's", func(t *testing.T) {
		conversation := uuid.New()
		attachment := f.presign(t, conversation, "b.pdf", f.asOther())
		sweep(t, conversation, attachment)
		own := send(f.router, http.MethodGet, f.path(conversation, "/", attachment), "", f.asOther())
		require.Equal(t, http.StatusOK, own.Code, "the first owner still reads it")
	})
	t.Run("a conversation that exists in another org", func(t *testing.T) {
		conversation := uuid.New()
		_, _, err := f.store.EnsureConversation(conversationContext("org-b", f.user), conversation, seedAgent(t, f.llm.pool, "org-b", "B"), f.user)
		require.NoError(t, err)
		res := send(f.router, http.MethodPost, "/api/v1/orgs/org-a/conversations/"+conversation.String()+"/attachments", `{"name":"x.pdf","sizeBytes":5}`, nil)
		require.Equal(t, http.StatusCreated, res.Code, "org-b's conversation is unknown to org-a, so the id is free there (tenant scope)")
	})
}

func TestResolver_CheckForSendReturnsTheStoredNameAndMediaType(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	image := f.presign(t, conversation, "ảnh.png", nil)
	document := f.presign(t, conversation, "Báo cáo.pdf", nil)
	for _, id := range []string{image, document} {
		f.fake.setStatus(id, "ready", "inline")
	}
	resolver := attachmentservice.NewAttachmentResolver(f.llm.pool, attachmentrepository.NewAttachmentRepo(), f.ragx.caller(t, f.logs), attachmentTestConfig(), nil)
	imageID, documentID := uuid.MustParse(image), uuid.MustParse(document)

	canonical, err := resolver.CheckForSend(conversationContext(attachmentOrg, f.user), conversation, []chatmodel.FilePart{
		{AttachmentID: imageID, Name: "notes.txt", MediaType: "text/plain"}, // a PNG the client calls text
		{AttachmentID: documentID, Name: "ảnh.png", MediaType: "image/png"}, // a PDF the client calls an image
	})

	require.NoError(t, err)
	require.Equal(t, []chatmodel.FilePart{
		{AttachmentID: imageID, Name: "ảnh.png", MediaType: "image/png"},
		{AttachmentID: documentID, Name: "Báo cáo.pdf", MediaType: "application/pdf"},
	}, canonical, "the stored row wins over the client's claim, in the request's order")
}

func TestPresign_RefusesSizeAndType(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	before := len(f.attachmentCalls())

	res := send(f.router, http.MethodPost, f.path(conversation), fmt.Sprintf(`{"name":"big.pdf","sizeBytes":%d}`, maxFileBytes+1), nil)
	require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
	require.Equal(t, "VALIDATION_FAILED", attachmentErrorCode(t, res.Body.String()))
	require.Contains(t, res.Body.String(), `"sizeBytes"`)
	require.Contains(t, strings.ToLower(res.Body.String()), "too_large")

	res = send(f.router, http.MethodPost, f.path(conversation), `{"name":"setup.exe","sizeBytes":5}`, nil)
	require.Equal(t, http.StatusUnsupportedMediaType, res.Code, res.Body.String())
	require.Equal(t, "UNSUPPORTED_MEDIA_TYPE", attachmentErrorCode(t, res.Body.String()))

	for _, body := range []string{`{"name":"","sizeBytes":5}`, `{"name":"a.pdf","sizeBytes":0}`, `{"name":"a/b.pdf","sizeBytes":5}`} {
		require.Equal(t, http.StatusBadRequest, send(f.router, http.MethodPost, f.path(conversation), body, nil).Code, body)
	}
	require.Len(t, f.attachmentCalls(), before, "a refused upload never reaches ragx")
	var rows int
	require.NoError(t, f.llm.pool.QueryRow(context.Background(), `SELECT count(*) FROM chat_attachments`).Scan(&rows))
	require.Zero(t, rows)
	require.NotEmpty(t, errors.CodeOf(errors.ErrAttachmentLimitReached))
}

func TestPresign_LimitPerConversation(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	for i := 0; i < 100; i++ {
		_, err := f.llm.pool.Exec(context.Background(), `INSERT INTO chat_attachments (id, tenant_id, conversation_id, user_id, name, media_type, size_bytes)
			VALUES ($1, $2, $3, $4, 'f.pdf', 'application/pdf', 5)`, uuid.New(), attachmentOrg, conversation, f.user)
		require.NoError(t, err)
	}
	before := len(f.attachmentCalls())
	res := send(f.router, http.MethodPost, f.path(conversation), `{"name":"101.pdf","sizeBytes":5}`, nil)
	require.Equal(t, http.StatusConflict, res.Code, res.Body.String())
	require.Equal(t, "ATTACHMENT_LIMIT_REACHED", attachmentErrorCode(t, res.Body.String()))
	require.Contains(t, res.Body.String(), `"scope":"conversation"`)
	require.Len(t, f.attachmentCalls(), before)

	_, err := f.llm.pool.Exec(context.Background(), `UPDATE chat_attachments SET delete_requested_at = now() WHERE id = (SELECT id FROM chat_attachments WHERE conversation_id = $1 LIMIT 1)`, conversation)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, send(f.router, http.MethodPost, f.path(conversation), `{"name":"101.pdf","sizeBytes":5}`, nil).Code, "a deleted attachment frees a slot")
}

func TestPresign_SignsTheRouteConversationAsCV(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	id := f.presign(t, conversation, "Báo cáo.pdf", nil)
	calls := f.attachmentCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "/v1/attachments/uploads", calls[0].path)
	require.Equal(t, conversation.String(), calls[0].claims["cv"])
	require.Equal(t, "attachment:write", calls[0].claims["scp"])
	require.NotContains(t, calls[0].claims, "kb")
	require.Equal(t, attachmentOrg, calls[0].claims["oid"])
	var body struct {
		AttachmentID string `json:"attachmentId"`
		Name         string `json:"name"`
		SizeBytes    int    `json:"sizeBytes"`
	}
	require.NoError(t, json.Unmarshal(calls[0].body, &body))
	require.Equal(t, id, body.AttachmentID)
	require.Equal(t, "Báo cáo.pdf", body.Name)

	res := send(f.router, http.MethodPost, f.path(conversation, "/", id, "/confirm"), "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	for _, call := range f.attachmentCalls() {
		require.Equal(t, conversation.String(), call.claims["cv"])
		require.NotContains(t, call.claims, "kb")
	}

	get := dataOf(t, send(f.router, http.MethodGet, f.path(conversation, "/", id), "", nil))
	require.Equal(t, "processing", get["status"], "status comes from ragx")
	require.Equal(t, "application/pdf", get["mediaType"])
	require.Equal(t, conversation.String(), get["conversationId"])
}

func TestPresign_RagxFailureLeavesNoLiveRow(t *testing.T) {
	f := newAttachmentFixture(t)
	f.ragx.setResponder(ragxError(http.StatusInternalServerError, "INTERNAL_ERROR"))
	conversation := uuid.New()
	res := send(f.router, http.MethodPost, f.path(conversation), `{"name":"a.pdf","sizeBytes":5}`, nil)
	require.Equal(t, http.StatusServiceUnavailable, res.Code, res.Body.String())
	var live int
	require.NoError(t, f.llm.pool.QueryRow(context.Background(), `SELECT count(*) FROM chat_attachments WHERE conversation_id = $1 AND delete_requested_at IS NULL`, conversation).Scan(&live))
	require.Zero(t, live, "a row ragx never saw must not use up the conversation's limit")
}

func TestAttachment_ExpiredRowReadsExpiredWithoutRagx(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	id := f.presign(t, conversation, "old.pdf", nil)
	_, err := f.llm.pool.Exec(context.Background(), `UPDATE chat_attachments SET created_at = now() - interval '31 days' WHERE id = $1`, id)
	require.NoError(t, err)
	before := len(f.attachmentCalls())
	res := send(f.router, http.MethodGet, f.path(conversation, "/", id), "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "expired", dataOf(t, res)["status"])
	require.Len(t, f.attachmentCalls(), before)
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodPost, f.path(conversation, "/", id, "/confirm"), "", nil).Code)
}

func TestAttachment_ListPagesOldestFirstWithRagxStatus(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	first := f.presign(t, conversation, "1.pdf", nil)
	second := f.presign(t, conversation, "2.pdf", nil)
	f.fake.setStatus(first, "ready", "inline")
	res := send(f.router, http.MethodGet, f.path(conversation)+"?limit=1", "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var page struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Page struct {
				Cursor *string `json:"cursor"`
			} `json:"page"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &page))
	require.Len(t, page.Data, 1)
	require.Equal(t, first, page.Data[0]["id"])
	require.Equal(t, "ready", page.Data[0]["status"])
	require.Equal(t, "inline", page.Data[0]["mode"])
	require.NotNil(t, page.Meta.Page.Cursor)
	res = send(f.router, http.MethodGet, f.path(conversation)+"?limit=1&cursor="+*page.Meta.Page.Cursor, "", nil)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &page))
	require.Equal(t, second, page.Data[0]["id"])
	require.Nil(t, page.Meta.Page.Cursor)
}

func TestAttachment_DeleteHidesTheRowAndRagxDownLeavesItToThePurge(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	gone := f.presign(t, conversation, "a.pdf", nil)
	require.Equal(t, http.StatusNoContent, send(f.router, http.MethodDelete, f.path(conversation, "/", gone), "", nil).Code)
	var rows int
	require.NoError(t, f.llm.pool.QueryRow(context.Background(), `SELECT count(*) FROM chat_attachments WHERE id = $1`, gone).Scan(&rows))
	require.Zero(t, rows, "ragx confirmed, so the row is gone")
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodGet, f.path(conversation, "/", gone), "", nil).Code)

	kept := f.presign(t, conversation, "b.pdf", nil)
	f.fake.setDeleteStatus(http.StatusInternalServerError)
	require.Equal(t, http.StatusNoContent, send(f.router, http.MethodDelete, f.path(conversation, "/", kept), "", nil).Code)
	var marked bool
	require.NoError(t, f.llm.pool.QueryRow(context.Background(), `SELECT delete_requested_at IS NOT NULL FROM chat_attachments WHERE id = $1`, kept).Scan(&marked))
	require.True(t, marked, "the purge job finishes it")
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodGet, f.path(conversation, "/", kept), "", nil).Code)
}

func TestSaveToKB_UsesTheConversationAgentKB(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	_, _, err := f.store.EnsureConversation(conversationContext(attachmentOrg, f.user), conversation, f.agentID, f.user)
	require.NoError(t, err)
	id := f.presign(t, conversation, "a.pdf", nil)

	res := send(f.router, http.MethodPost, f.path(conversation, "/", id, "/save-to-kb"), "", nil)
	require.Equal(t, http.StatusAccepted, res.Code, res.Body.String())
	saved := dataOf(t, res)
	require.Equal(t, f.kb.String(), saved["kbId"])
	require.Equal(t, "Hợp đồng", saved["kbName"])
	require.Equal(t, "a.pdf", saved["fileName"])
	require.Equal(t, "pending", saved["status"])

	var copyCall *ragxCall
	for _, call := range f.attachmentCalls() {
		if strings.HasSuffix(call.path, "/copy-to-kb") {
			copyCall = &call
		}
	}
	require.NotNil(t, copyCall)
	require.Equal(t, "/v1/attachments/"+id+"/copy-to-kb", copyCall.path)
	require.Equal(t, f.kb.String(), copyCall.claims["kb"], "the KB is the conversation Agent's, never a client value")
	require.Equal(t, conversation.String(), copyCall.claims["cv"])
	require.Equal(t, "kb:write", copyCall.claims["scp"])

	var audits int
	require.NoError(t, f.llm.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action = 'attachment.saved_to_kb' AND target_id = $1`, id).Scan(&audits))
	require.Equal(t, 1, audits)
	var other int
	require.NoError(t, f.llm.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action LIKE 'attachment.%' AND action <> 'attachment.saved_to_kb'`).Scan(&other))
	require.Zero(t, other, "only the save is audited")

	notYet := uuid.New()
	idNotYet := f.presign(t, notYet, "b.pdf", nil)
	res = send(f.router, http.MethodPost, f.path(notYet, "/", idNotYet, "/save-to-kb"), "", nil)
	require.Equal(t, http.StatusNotFound, res.Code, "a conversation without a first message has no Agent")
}

func TestAttachment_PreviewRoutes(t *testing.T) {
	f := newAttachmentFixture(t)
	conversation := uuid.New()
	id := f.presign(t, conversation, "a.png", nil)
	f.fake.setStatus(id, "ready", "image")
	for _, suffix := range []string{"/image", "/content"} {
		path := f.path(conversation, "/", id, suffix)
		own := send(f.router, http.MethodGet, path, "", nil)
		require.Equal(t, http.StatusOK, own.Code, own.Body.String())
		require.Contains(t, own.Header().Get("Cache-Control"), "private")
		before := len(f.attachmentCalls())
		other := send(f.router, http.MethodGet, path, "", f.asOther())
		require.Equal(t, http.StatusNotFound, other.Code)
		require.Len(t, f.attachmentCalls(), before)
		f.fake.setStatus(id, "processing", "image")
		waiting := send(f.router, http.MethodGet, path, "", nil)
		require.Equal(t, http.StatusConflict, waiting.Code)
		f.fake.setStatus(id, "ready", "image")
	}
}
