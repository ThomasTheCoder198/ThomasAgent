package ragx

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

func TestImportKBFile_SignsKBAndOrgAndKeepsTokenOutOfLogs(t *testing.T) {
	kbID, fileID := uuid.New(), uuid.New()
	caller, requests, _, logs := newCaller(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"data":{"id":"` + fileID.String() + `","name":"Document","status":"pending"}}`))
	})
	ctx := requestid.NewContext(tenant.WithID(context.Background(), testOrg), testRequestID)
	input := KBImportInput{Name: "Document", Extension: Md, SourceUrl: "https://www.googleapis.com/drive/v3/files/doc/export", AccessToken: "synthetic-google-access-token", SourceRef: "doc"}
	file, err := caller.ImportKBFile(ctx, kbID, input)
	require.NoError(t, err)
	require.Equal(t, fileID, file.Id)
	require.Len(t, *requests, 1)
	req := (*requests)[0]
	require.Equal(t, "/v1/knowledge-bases/"+kbID.String()+"/imports", req.path)
	require.Equal(t, "kb:write", req.claims["scp"])
	require.Equal(t, kbID.String(), req.claims["kb"])
	require.Equal(t, testOrg, req.claims["oid"])
	require.Equal(t, testRequestID, req.header.Get("X-Request-Id"))
	var sent KBImportInput
	require.NoError(t, json.Unmarshal(req.body, &sent))
	require.Equal(t, input, sent)
	require.False(t, strings.Contains(logs.String(), input.AccessToken))
	require.False(t, strings.Contains(logs.String(), input.SourceUrl))
}
