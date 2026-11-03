package model_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

func validInput() model.ServerInput {
	return model.ServerInput{Slug: "notes", Name: "Notes", URL: "https://mcp.example.com/mcp", Transport: mcpx.TransportStreamableHTTP, AuthKind: model.AuthNone}
}

func requireField(t *testing.T, err error, field string) {
	t.Helper()
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	fields, ok := app.Details["fields"].([]map[string]string)
	require.True(t, ok)
	require.Equal(t, field, fields[0]["field"])
}

func TestNormalizeInput(t *testing.T) {
	in := validInput()
	in.Name = "  Notes  "
	require.NoError(t, model.NormalizeInput(&in))
	require.Equal(t, "Notes", in.Name)

	for field, mutate := range map[string]func(*model.ServerInput){
		"slug":       func(i *model.ServerInput) { i.Slug = "Bad_Slug" },
		"name":       func(i *model.ServerInput) { i.Name = "   " },
		"url":        func(i *model.ServerInput) { i.URL = "/relative" },
		"transport":  func(i *model.ServerInput) { i.Transport = "websocket" },
		"authKind":   func(i *model.ServerInput) { i.AuthKind = "basic" },
		"headerName": func(i *model.ServerInput) { i.AuthKind = model.AuthHeader },
	} {
		in := validInput()
		mutate(&in)
		requireField(t, model.NormalizeInput(&in), field)
	}
}

func TestValidateHeaderName(t *testing.T) {
	require.NoError(t, model.ValidateHeaderName("X-Api-Key"))
	for _, bad := range []string{"", "Host", "cookie", "Content-Length", "TRANSFER-ENCODING", "Connection", "Mcp-Session-Id", "bad name", "x:y", "a\r\nb"} {
		require.Error(t, model.ValidateHeaderName(bad), bad)
	}
}

func TestApply_ResetsStatusOnEndpointChange(t *testing.T) {
	server := model.Server{Name: "Notes", URL: "https://a.example.com/mcp", Transport: mcpx.TransportStreamableHTTP, AuthKind: model.AuthNone,
		Status: model.StatusOK, LastErrorCode: "X"}
	name := "Renamed"
	merged, changed, err := server.Apply(model.ServerPatch{Name: &name})
	require.NoError(t, err)
	require.False(t, changed)
	require.Equal(t, model.StatusOK, merged.Status)

	next := "https://b.example.com/mcp"
	merged, changed, err = server.Apply(model.ServerPatch{URL: &next})
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, model.StatusUnknown, merged.Status)
	require.Empty(t, merged.LastErrorCode)
}

func TestApply_AuthKindAndHeaderName(t *testing.T) {
	header := model.AuthHeader
	none := model.AuthNone
	key := "X-Api-Key"
	server := model.Server{Name: "N", URL: "https://a.example.com/mcp", Transport: mcpx.TransportSSE, AuthKind: model.AuthNone}

	_, _, err := server.Apply(model.ServerPatch{AuthKind: &header})
	requireField(t, err, "headerName") // header needs a name

	merged, changed, err := server.Apply(model.ServerPatch{AuthKind: &header, HeaderName: &key})
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, key, merged.HeaderName)

	_, _, err = server.Apply(model.ServerPatch{HeaderName: &key})
	requireField(t, err, "headerName") // a name without the header kind

	merged, _, err = merged.Apply(model.ServerPatch{AuthKind: &none})
	require.NoError(t, err)
	require.Empty(t, merged.HeaderName, "leaving the header kind drops the name")

	bad := "Host"
	_, _, err = server.Apply(model.ServerPatch{AuthKind: &header, HeaderName: &bad})
	requireField(t, err, "headerName")
}

func TestValidateSecretValue_RefusesHeaderBreakingBytesWithoutEchoingThem(t *testing.T) {
	for name, value := range map[string]string{
		"empty": "", "lf": "abc\n", "cr": "abc\r", "crlf": "abc\r\nX-Evil: 1", "nul": "a\x00b", "del": "a\x7fb", "escape": "a\x1bb",
	} {
		t.Run(name, func(t *testing.T) {
			err := model.ValidateSecretValue(value)
			requireField(t, err, model.FieldValue)
			if value != "" {
				require.NotContains(t, err.Error(), value)
			}
		})
	}
	for _, ok := range []string{"sk-abc", "Bearer a b", "tab\tinside", "ключ-é"} {
		require.NoError(t, model.ValidateSecretValue(ok), ok)
	}
}
