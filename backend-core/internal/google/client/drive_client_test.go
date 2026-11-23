package client

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestDriveFileAndExports(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer synthetic-token", r.Header.Get("Authorization"))
		assert.Empty(t, r.Header.Get("X-Request-Id"))
		assert.Equal(t, "/files/doc-id", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"doc-id","name":"Document","mimeType":"application/vnd.google-apps.document","modifiedTime":"2026-11-22T00:00:00Z"}`))
	}))
	defer server.Close()
	c := NewDriveClient(server.Client(), server.URL)
	file, err := c.File(context.Background(), "synthetic-token", "doc-id")
	require.NoError(t, err)
	export, ext, err := c.ExportURL(file)
	require.NoError(t, err)
	require.Equal(t, "md", ext)
	require.Contains(t, export, "mimeType=text%2Fmarkdown")
	file.MIMEType = "application/vnd.google-apps.spreadsheet"
	_, ext, err = c.ExportURL(file)
	require.NoError(t, err)
	require.Equal(t, "xlsx", ext)
	file.MIMEType = "application/pdf"
	if _, _, err = c.ExportURL(file); !stderrors.Is(err, errors.ErrGoogleFileNotSupported) {
		t.Fatal(err)
	}
}

func TestDriveErrorsNeverExposeTokenOrBody(t *testing.T) {
	for _, status := range []int{401, 403, 404, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte("synthetic-token"))
			}))
			defer server.Close()
			_, err := NewDriveClient(server.Client(), server.URL).File(context.Background(), "synthetic-token", "id")
			if err == nil || strings.Contains(err.Error(), "synthetic-token") {
				t.Fatalf("unsafe error %v", err)
			}
		})
	}
}

// A Drive outage or throttle is not a verdict on the file: it must stay retryable, never become "file not supported".
func TestDriveTransientFailuresAreRetryableNotUnsupported(t *testing.T) {
	for _, status := range []int{429, 500, 503} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		_, err := NewDriveClient(server.Client(), server.URL).File(context.Background(), "t", "id")
		server.Close()
		require.ErrorIs(t, err, errors.ErrDependencyTimeout, status)
	}
	for _, status := range []int{403, 404} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		_, err := NewDriveClient(server.Client(), server.URL).File(context.Background(), "t", "id")
		server.Close()
		require.ErrorIs(t, err, errors.ErrGoogleFileNotSupported, status)
	}
	unreachable := httptest.NewServer(http.NotFoundHandler())
	url := unreachable.URL
	unreachable.Close()
	_, err := NewDriveClient(http.DefaultClient, url).File(context.Background(), "t", "id")
	require.ErrorIs(t, err, errors.ErrDependencyTimeout)
}

func TestKindOf(t *testing.T) {
	kind, err := KindOf(DriveFile{MIMEType: "application/vnd.google-apps.document"})
	require.NoError(t, err)
	require.Equal(t, "google_doc", string(kind))
	kind, err = KindOf(DriveFile{MIMEType: "application/vnd.google-apps.spreadsheet"})
	require.NoError(t, err)
	require.Equal(t, "google_sheet", string(kind))
	_, err = KindOf(DriveFile{MIMEType: "application/vnd.google-apps.presentation"})
	require.ErrorIs(t, err, errors.ErrGoogleFileNotSupported)
}
