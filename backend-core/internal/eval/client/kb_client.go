package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"sort"

	"github.com/google/uuid"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/appproxy/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

const (
	kbsPath         = "knowledge-bases"
	kbFilesFormat   = kbsPath + "/%s/files"
	kbUploadsFormat = kbsPath + "/%s/uploads"
	kbConfirmFormat = kbsPath + "/%s/files/%s/confirm"
	kbRetryFormat   = kbsPath + "/%s/files/%s/retry"
	pageLimit       = "100"
	queryCursor     = "cursor"
	queryLimit      = "limit"
	formFileField   = "file"
	confirmKeyBase  = "eval-confirm-"
	operationKB     = "ragx"
	operationStore  = "storage"
)

// Forwarder is core's ragx proxy (ragx.Caller satisfies it); the org it signs for comes from ctx.
type Forwarder interface {
	Forward(ctx context.Context, in ragx.ForwardRequest) (ragx.ForwardResponse, error)
}

// KBClient is the ragx KB and file API as setup needs it, reached the way the browser reaches it: through core's
// forwarder with an org App token. The presigned upload itself goes straight to storage.
type KBClient struct {
	forwarder Forwarder
	storage   *http.Client
}

func NewKBClient(forwarder Forwarder, storage *http.Client) *KBClient {
	return &KBClient{forwarder: forwarder, storage: storage}
}

type kbEnvelope[T any] struct {
	Data T `json:"data"`
	Meta struct {
		Page struct {
			Cursor *string `json:"cursor"`
		} `json:"page"`
	} `json:"meta"`
}

type kbRow struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type fileRow struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	SHA256 string    `json:"sha256"`
	Status string    `json:"status"`
}

func (c *KBClient) ListKBs(ctx context.Context) ([]model.KB, error) {
	var out kbEnvelope[[]kbRow]
	if err := c.call(ctx, http.MethodGet, kbsPath, "", nil, &out); err != nil {
		return nil, err
	}
	kbs := make([]model.KB, 0, len(out.Data))
	for _, row := range out.Data {
		kbs = append(kbs, model.KB{ID: row.ID, Name: row.Name})
	}
	return kbs, nil
}

func (c *KBClient) CreateKB(ctx context.Context, name string) (model.KB, error) {
	body, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		return model.KB{}, fmt.Errorf("eval: encode KB: %w", err)
	}
	var out kbEnvelope[kbRow]
	if err := c.call(ctx, http.MethodPost, kbsPath, "", body, &out); err != nil {
		return model.KB{}, err
	}
	return model.KB{ID: out.Data.ID, Name: out.Data.Name}, nil
}

// ListFiles pages through every file of the KB; the sha256 is what setup matches on.
func (c *KBClient) ListFiles(ctx context.Context, kbID uuid.UUID) ([]model.KBFile, error) {
	var files []model.KBFile
	cursor := ""
	for {
		query := url.Values{queryLimit: {pageLimit}}
		if cursor != "" {
			query.Set(queryCursor, cursor)
		}
		var page kbEnvelope[[]fileRow]
		if err := c.call(ctx, http.MethodGet, fmt.Sprintf(kbFilesFormat, kbID), query.Encode(), nil, &page); err != nil {
			return nil, err
		}
		for _, row := range page.Data {
			files = append(files, model.KBFile{ID: row.ID, Name: row.Name, SHA256: row.SHA256, Status: row.Status})
		}
		if page.Meta.Page.Cursor == nil || *page.Meta.Page.Cursor == "" {
			return files, nil
		}
		cursor = *page.Meta.Page.Cursor
	}
}

type uploadTicket struct {
	Data struct {
		FileID uuid.UUID `json:"fileId"`
		Upload struct {
			URL    string            `json:"url"`
			Fields map[string]string `json:"fields"`
		} `json:"upload"`
	} `json:"data"`
}

// Upload reads the file first (an unreadable path never reaches ragx), takes a presigned ticket named by the manifest
// file name, posts the bytes to storage and confirms. Confirm is idempotent by file id.
func (c *KBClient) Upload(ctx context.Context, kbID uuid.UUID, doc model.Document) error {
	content, err := os.ReadFile(doc.Path)
	if err != nil {
		return fmt.Errorf("eval: read %s: %w", doc.File, err)
	}
	request, err := json.Marshal(map[string]any{"name": doc.File, "sizeBytes": len(content)})
	if err != nil {
		return fmt.Errorf("eval: encode upload request: %w", err)
	}
	var ticket uploadTicket
	if err := c.call(ctx, http.MethodPost, fmt.Sprintf(kbUploadsFormat, kbID), "", request, &ticket); err != nil {
		return err
	}
	if err := c.postToStorage(ctx, ticket, content); err != nil {
		return err
	}
	return c.confirm(ctx, kbID, ticket.Data.FileID)
}

func (c *KBClient) postToStorage(ctx context.Context, ticket uploadTicket, content []byte) error {
	form, contentType, err := uploadForm(ticket.Data.Upload.Fields, content)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ticket.Data.Upload.URL, form)
	if err != nil {
		return fmt.Errorf("eval: build storage request: %w", err)
	}
	req.Header.Set(httpx.HeaderContentType, contentType)
	res, err := c.storage.Do(req)
	if err != nil {
		return fmt.Errorf("eval: %s request failed: %w", operationStore, err)
	}
	defer res.Body.Close()
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf(errUnexpectedBody, operationStore, res.StatusCode)
	}
	return nil
}

// uploadForm is the presigned POST body: the policy fields in a stable order, the file field last (storage requires it).
func uploadForm(fields map[string]string, content []byte) (*bytes.Buffer, string, error) {
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writer.WriteField(name, fields[name]); err != nil {
			return nil, "", fmt.Errorf("eval: build upload form: %w", err)
		}
	}
	part, err := writer.CreateFormFile(formFileField, formFileField)
	if err != nil {
		return nil, "", fmt.Errorf("eval: build upload form: %w", err)
	}
	if _, err := part.Write(content); err != nil {
		return nil, "", fmt.Errorf("eval: build upload form: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("eval: build upload form: %w", err)
	}
	return &form, writer.FormDataContentType(), nil
}

func (c *KBClient) confirm(ctx context.Context, kbID, fileID uuid.UUID) error {
	var out kbEnvelope[fileRow]
	return c.callWithKey(ctx, http.MethodPost, fmt.Sprintf(kbConfirmFormat, kbID, fileID), "", nil, confirmKeyBase+fileID.String(), &out)
}

func (c *KBClient) RetryFile(ctx context.Context, kbID, fileID uuid.UUID) error {
	var out kbEnvelope[fileRow]
	return c.call(ctx, http.MethodPost, fmt.Sprintf(kbRetryFormat, kbID, fileID), "", nil, &out)
}

func (c *KBClient) call(ctx context.Context, method, path, rawQuery string, body []byte, out any) error {
	return c.callWithKey(ctx, method, path, rawQuery, body, "", out)
}

func (c *KBClient) callWithKey(ctx context.Context, method, path, rawQuery string, body []byte, idempotencyKey string, out any) error {
	scope, _ := appmodel.ScopeFor(method)
	in := ragx.ForwardRequest{Method: method, Path: path, RawQuery: rawQuery, IdempotencyKey: idempotencyKey, Body: body, Scope: scope}
	if body != nil {
		in.ContentType = httpx.MediaTypeJSON
	}
	res, err := c.forwarder.Forward(ctx, in)
	if err != nil {
		return err
	}
	if res.Status < http.StatusOK || res.Status >= http.StatusMultipleChoices {
		return failureOfBody(res.Body, res.Status, operationKB)
	}
	if err := json.Unmarshal(res.Body, out); err != nil {
		return fmt.Errorf(errUnreadableBody, operationKB, err)
	}
	return nil
}
