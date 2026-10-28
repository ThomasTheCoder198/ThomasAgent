package client_test

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

const kbID = "3c2f8d4b-0000-4000-8000-000000000003"

type forwardedCall struct {
	Method, Path, RawQuery, ContentType, Idempotency string
	Scope                                            apptoken.Scope
	Body                                             string
}

// fakeForwarder is core's ragx proxy: it records each call and answers from a script keyed by method and path.
type fakeForwarder struct {
	mu      sync.Mutex
	calls   []forwardedCall
	answers map[string]ragx.ForwardResponse
}

func (f *fakeForwarder) Forward(_ context.Context, in ragx.ForwardRequest) (ragx.ForwardResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, forwardedCall{Method: in.Method, Path: in.Path, RawQuery: in.RawQuery, ContentType: in.ContentType,
		Idempotency: in.IdempotencyKey, Scope: in.Scope, Body: string(in.Body)})
	if answer, ok := f.answers[in.Method+" "+in.Path+"?"+in.RawQuery]; ok {
		return answer, nil
	}
	if answer, ok := f.answers[in.Method+" "+in.Path]; ok {
		return answer, nil
	}
	return ragx.ForwardResponse{Status: http.StatusNotFound, Body: []byte(`{"error":{"code":"NOT_FOUND"}}`)}, nil
}

func ok(body string) ragx.ForwardResponse {
	return ragx.ForwardResponse{Status: http.StatusOK, Body: []byte(body)}
}

func TestKBClient_ListsAndCreatesKnowledgeBasesWithTheScopeOfTheMethod(t *testing.T) {
	fwd := &fakeForwarder{answers: map[string]ragx.ForwardResponse{
		"GET knowledge-bases":  ok(`{"data":[{"id":"` + kbID + `","name":"m6-eval-kb-baseline"}],"meta":{}}`),
		"POST knowledge-bases": {Status: http.StatusCreated, Body: []byte(`{"data":{"id":"` + kbID + `","name":"m6-eval-kb-x"},"meta":{}}`)},
	}}
	kbs := client.NewKBClient(fwd, http.DefaultClient)
	list, err := kbs.ListKBs(context.Background())
	require.NoError(t, err)
	require.Equal(t, []model.KB{{ID: uuid.MustParse(kbID), Name: "m6-eval-kb-baseline"}}, list)
	created, err := kbs.CreateKB(context.Background(), "m6-eval-kb-x")
	require.NoError(t, err)
	require.Equal(t, "m6-eval-kb-x", created.Name)
	require.Equal(t, apptoken.ScopeKBRead, fwd.calls[0].Scope)
	require.Equal(t, apptoken.ScopeKBWrite, fwd.calls[1].Scope)
	require.JSONEq(t, `{"name":"m6-eval-kb-x"}`, fwd.calls[1].Body)
	require.Equal(t, "application/json", fwd.calls[1].ContentType)
}

func TestKBClient_ListFilesFollowsTheCursorAndReadsSha256AndStatus(t *testing.T) {
	fwd := &fakeForwarder{answers: map[string]ragx.ForwardResponse{
		"GET knowledge-bases/" + kbID + "/files?limit=100":               ok(`{"data":[{"id":"` + uuid.NewString() + `","name":"a.pdf","sha256":"sha-a","status":"ready"}],"meta":{"page":{"cursor":"next-1","limit":100}}}`),
		"GET knowledge-bases/" + kbID + "/files?cursor=next-1&limit=100": ok(`{"data":[{"id":"` + uuid.NewString() + `","name":"b.pdf","sha256":"sha-b","status":"parsing"}],"meta":{"page":{"cursor":null,"limit":100}}}`),
	}}
	files, err := client.NewKBClient(fwd, http.DefaultClient).ListFiles(context.Background(), uuid.MustParse(kbID))
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.Equal(t, "sha-a", files[0].SHA256)
	require.Equal(t, "parsing", files[1].Status)
}

func TestKBClient_RetriesAnExistingFailedFile(t *testing.T) {
	fileID := uuid.New()
	path := "knowledge-bases/" + kbID + "/files/" + fileID.String() + "/retry"
	fwd := &fakeForwarder{answers: map[string]ragx.ForwardResponse{
		"POST " + path: ok(`{"data":{"id":"` + fileID.String() + `","status":"pending"},"meta":{}}`),
	}}
	err := client.NewKBClient(fwd, http.DefaultClient).RetryFile(context.Background(), uuid.MustParse(kbID), fileID)
	require.NoError(t, err)
	require.Equal(t, path, fwd.calls[0].Path)
	require.Equal(t, apptoken.ScopeKBWrite, fwd.calls[0].Scope)
}

func TestKBClient_UploadCreatesATicketPostsTheFileToStorageThenConfirms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.pdf")
	require.NoError(t, os.WriteFile(path, []byte("%PDF-bytes"), 0o600))
	var order []string
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		require.NoError(t, err)
		reader := multipart.NewReader(r.Body, params["boundary"])
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			value, _ := io.ReadAll(part)
			order = append(order, part.FormName()+"="+string(value))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(storage.Close)
	fileID := uuid.NewString()
	fwd := &fakeForwarder{answers: map[string]ragx.ForwardResponse{
		"POST knowledge-bases/" + kbID + "/uploads": {Status: http.StatusCreated, Body: []byte(`{"data":{"fileId":"` + fileID + `","upload":{"url":"` + storage.URL +
			`","fields":{"key":"k1","policy":"p1"}},"expiresAt":"2026-10-30T00:00:00Z"},"meta":{}}`)},
		"POST knowledge-bases/" + kbID + "/files/" + fileID + "/confirm": ok(`{"data":{"id":"` + fileID + `","sha256":"sha-a","status":"pending"},"meta":{}}`),
	}}

	err := client.NewKBClient(fwd, http.DefaultClient).Upload(context.Background(), uuid.MustParse(kbID), model.Document{File: "a.pdf", SHA256: "sha-a", Path: path})

	require.NoError(t, err)
	require.JSONEq(t, `{"name":"a.pdf","sizeBytes":10}`, fwd.calls[0].Body, "the name is the manifest name, never the path")
	require.Equal(t, []string{"key=k1", "policy=p1", "file=%PDF-bytes"}, order, "form fields first, the file field last")
	require.True(t, strings.HasSuffix(fwd.calls[1].Path, "/confirm"))
	require.NotEmpty(t, fwd.calls[1].Idempotency)
}

func TestKBClient_AFailedConfirmOrStorageIsAnErrorAndAnUnreadableFileNeverReachesRagx(t *testing.T) {
	fwd := &fakeForwarder{}
	err := client.NewKBClient(fwd, http.DefaultClient).Upload(context.Background(), uuid.MustParse(kbID), model.Document{File: "a.pdf", Path: filepath.Join(t.TempDir(), "absent.pdf")})
	require.Error(t, err)
	require.Empty(t, fwd.calls, "the file is read before any ragx call")

	fwd = &fakeForwarder{answers: map[string]ragx.ForwardResponse{
		"POST knowledge-bases/" + kbID + "/uploads": {Status: http.StatusConflict, Body: []byte(`{"error":{"code":"CONFLICT"}}`)}}}
	path := filepath.Join(t.TempDir(), "a.pdf")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	err = client.NewKBClient(fwd, http.DefaultClient).Upload(context.Background(), uuid.MustParse(kbID), model.Document{File: "a.pdf", Path: path})
	require.ErrorIs(t, err, errors.ErrConflict)
}
