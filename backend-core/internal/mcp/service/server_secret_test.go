package service_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

const markerSecret = "sk-marker-8f3a91"

func headerInput() mcpmodel.ServerInput {
	in := input()
	in.AuthKind, in.HeaderName = mcpmodel.AuthHeader, "X-Api-Key"
	return in
}

func TestSetSecret_RejectsEmptyOversizedAndControlBytes(t *testing.T) {
	svc, f := newService(t)
	created, err := svc.Create(orgContext(), headerInput())
	require.NoError(t, err)
	for name, value := range map[string]string{
		"empty":     "",
		"oversized": strings.Repeat("a", mcpmodel.SecretMaxBytes+1),
		"newline":   "abc\r\nX-Evil: 1",
		"nul":       "abc\x00",
	} {
		t.Run(name, func(t *testing.T) {
			requireCode(t, svc.SetSecret(orgContext(), created.ID, value), errors.CodeValidationFailed)
		})
	}
	require.Empty(t, f.vault, "nothing is stored for a refused value")
	require.NoError(t, svc.SetSecret(orgContext(), created.ID, strings.Repeat("a", mcpmodel.SecretMaxBytes)), "the limit itself is accepted")
}

func TestSetSecret_OnlyForHeaderServers(t *testing.T) {
	svc, _ := newService(t)
	created, err := svc.Create(orgContext(), input())
	require.NoError(t, err)
	requireCode(t, svc.SetSecret(orgContext(), created.ID, markerSecret), errors.CodeValidationFailed)
	requireCode(t, svc.SetSecret(orgContext(), uuid.New(), markerSecret), errors.CodeMCPServerNotFound)
}

func TestSetSecret_ReplacesOldSecretAndAuditsWithoutValue(t *testing.T) {
	svc, f := newService(t)
	created, err := svc.Create(orgContext(), headerInput())
	require.NoError(t, err)
	require.NoError(t, svc.SetSecret(orgContext(), created.ID, markerSecret))
	first := *f.servers[created.ID].SecretID

	stored := f.servers[created.ID]
	stored.Status = mcpmodel.StatusOK
	f.servers[created.ID] = stored
	require.NoError(t, svc.SetSecret(orgContext(), created.ID, markerSecret+"-2"))
	second := *f.servers[created.ID].SecretID

	require.NotEqual(t, first, second)
	require.Equal(t, []uuid.UUID{first}, f.deletedSecret, "the previous secret row is deleted")
	require.Len(t, f.vault, 1)
	require.Equal(t, mcpmodel.StatusUnknown, f.servers[created.ID].Status, "new credentials reset the health status")
	require.True(t, f.servers[created.ID].HasSecret)

	last := f.audits[len(f.audits)-1]
	require.Equal(t, "mcp.server.secret.set", last.Action)
	require.Equal(t, created.ID.String(), last.TargetID)
	require.NotContains(t, fmt.Sprintf("%+v", f.audits), markerSecret)
}

func TestHeadersFor(t *testing.T) {
	svc, f := newService(t)
	created, err := svc.Create(orgContext(), headerInput())
	require.NoError(t, err)

	_, err = svc.HeadersFor(orgContext(), created)
	requireCode(t, err, errors.CodeMCPAuthRequired)

	require.NoError(t, svc.SetSecret(orgContext(), created.ID, markerSecret))
	withSecret, err := svc.Get(orgContext(), created.ID)
	require.NoError(t, err)
	headers, err := svc.HeadersFor(orgContext(), withSecret)
	require.NoError(t, err)
	require.Equal(t, http.Header{"X-Api-Key": {markerSecret}}, headers)

	// A secret row that vanished is the same "needs credentials" state, not an internal error.
	delete(f.vault, *withSecret.SecretID)
	_, err = svc.HeadersFor(orgContext(), withSecret)
	requireCode(t, err, errors.CodeMCPAuthRequired)
}

func TestHeadersFor_NoAuthHasNoHeaders(t *testing.T) {
	svc, _ := newService(t)
	created, err := svc.Create(orgContext(), input())
	require.NoError(t, err)
	headers, err := svc.HeadersFor(orgContext(), created)
	require.NoError(t, err)
	require.Empty(t, headers)
	require.Equal(t, mcpx.TransportStreamableHTTP, created.Transport)
}

func TestHeadersFor_OAuthWithoutTokenRequiresAuth(t *testing.T) {
	svc, _ := newService(t)
	in := input()
	in.AuthKind = mcpmodel.AuthOAuth
	created, err := svc.Create(orgContext(), in)
	require.NoError(t, err)
	_, err = svc.HeadersFor(orgContext(), created)
	require.Error(t, err)
	requireCode(t, err, errors.CodeMCPAuthRequired)
}

func TestSecretNeverAppearsInServerOrErrors(t *testing.T) {
	svc, f := newService(t)
	created, err := svc.Create(orgContext(), headerInput())
	require.NoError(t, err)
	require.NoError(t, svc.SetSecret(orgContext(), created.ID, markerSecret))
	server, err := svc.Get(orgContext(), created.ID)
	require.NoError(t, err)

	rendered := []string{fmt.Sprintf("%v %+v %#v", server, server, server), fmt.Sprint(f.audits)}
	_, refused := svc.HeadersFor(orgContext(), mcpmodel.Server{AuthKind: mcpmodel.AuthHeader, HeaderName: "X-Api-Key"})
	rendered = append(rendered, fmt.Sprintf("%v %+v", refused, refused))
	refused = svc.SetSecret(orgContext(), created.ID, strings.Repeat(markerSecret, mcpmodel.SecretMaxBytes))
	rendered = append(rendered, fmt.Sprintf("%v %+v", refused, refused))
	for _, text := range rendered {
		require.NotContains(t, text, markerSecret)
	}
}

// A session reads the server row again: a snapshot taken before a rotation, a rename or a delete must not decide.
func TestHeadersFor_ReadsTheCurrentRowNotTheSnapshot(t *testing.T) {
	svc, _ := newService(t)
	created, err := svc.Create(orgContext(), headerInput())
	require.NoError(t, err)
	require.NoError(t, svc.SetSecret(orgContext(), created.ID, markerSecret))
	snapshot, err := svc.Get(orgContext(), created.ID)
	require.NoError(t, err)

	require.NoError(t, svc.SetSecret(orgContext(), created.ID, markerSecret+"-rotated"))
	headers, err := svc.HeadersFor(orgContext(), snapshot)
	require.NoError(t, err)
	require.Equal(t, http.Header{"X-Api-Key": {markerSecret + "-rotated"}}, headers, "the rotated secret wins over the stale snapshot")

	newName := "X-Other"
	_, err = svc.Update(orgContext(), created.ID, mcpmodel.ServerPatch{HeaderName: &newName})
	require.NoError(t, err)
	headers, err = svc.HeadersFor(orgContext(), snapshot)
	require.NoError(t, err)
	require.Equal(t, http.Header{"X-Other": {markerSecret + "-rotated"}}, headers, "a renamed header is used at once")

	require.NoError(t, svc.Delete(orgContext(), created.ID))
	_, err = svc.HeadersFor(orgContext(), snapshot)
	requireCode(t, err, errors.CodeMCPServerNotFound)
}
