package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	DriveAPIURL      = "https://www.googleapis.com/drive/v3"
	documentMIME     = "application/vnd.google-apps.document"
	spreadsheetMIME  = "application/vnd.google-apps.spreadsheet"
	markdownMIME     = "text/markdown"
	xlsxMIME         = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	maxMetadataBytes = 1 << 20
)

type DriveFile struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	MIMEType     string    `json:"mimeType"`
	ModifiedTime time.Time `json:"modifiedTime"`
}

type DriveClient struct {
	http *http.Client
	base string
}

// The injected transport owns outbound metrics and deadlines; no request IDs go to Google.
func NewDriveClient(httpClient *http.Client, baseURL string) *DriveClient {
	bounded := *httpClient
	bounded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &DriveClient{http: &bounded, base: strings.TrimRight(baseURL, "/")}
}

func (c *DriveClient) File(ctx context.Context, token, id string) (DriveFile, error) {
	var file DriveFile
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/files/"+url.PathEscape(id)+"?fields=id,name,mimeType,modifiedTime", nil)
	if err != nil {
		return file, errors.ErrGoogleFileNotSupported
	}
	req.Header.Set(httpx.HeaderAuthorization, httpx.AuthSchemeBearer+" "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		// An unreachable Drive says nothing about the file; the error must stay retryable.
		return file, errors.ErrDependencyTimeout
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return file, errors.ErrGoogleAuthRequired
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError:
		return file, errors.ErrDependencyTimeout
	default:
		// 403 and 404: the file is gone or the picked scope no longer reaches it.
		return file, errors.ErrGoogleFileNotSupported
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, maxMetadataBytes)).Decode(&file); err != nil {
		return DriveFile{}, errors.ErrGoogleFileNotSupported
	}
	if file.ID == "" || file.Name == "" {
		return DriveFile{}, errors.ErrGoogleFileNotSupported
	}
	return file, nil
}

// driveExport is what a supported Drive type becomes: a KB source kind and the format ragx downloads.
type driveExport struct {
	kind      model.SourceKind
	mimeType  string
	extension string
}

var driveExports = map[string]driveExport{
	documentMIME:    {model.KindGoogleDoc, markdownMIME, "md"},
	spreadsheetMIME: {model.KindGoogleSheet, xlsxMIME, "xlsx"},
}

// KindOf is the KB source kind a Drive file becomes; any other type is refused.
func KindOf(file DriveFile) (model.SourceKind, error) {
	export, ok := driveExports[file.MIMEType]
	if !ok {
		return "", errors.ErrGoogleFileNotSupported
	}
	return export.kind, nil
}

// ExportURL is the URL ragx downloads a supported file from, and the extension of what it gets.
func (c *DriveClient) ExportURL(file DriveFile) (string, string, error) {
	export, ok := driveExports[file.MIMEType]
	if !ok {
		return "", "", errors.ErrGoogleFileNotSupported
	}
	return c.base + "/files/" + url.PathEscape(file.ID) + "/export?mimeType=" + url.QueryEscape(export.mimeType), export.extension, nil
}
