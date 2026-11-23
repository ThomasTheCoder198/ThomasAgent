// Package dto holds the attachment HTTP shapes (contracts/openapi/core.v1.yaml ChatAttachment, ChatAttachmentInput,
// ChatAttachmentUpload, SavedToKb).
package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
)

// AttachmentInput is the body of a presign request.
type AttachmentInput struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
}

func (i AttachmentInput) ToModel() model.UploadInput {
	return model.UploadInput{Name: i.Name, SizeBytes: i.SizeBytes}
}

// AttachmentResponse is ChatAttachment; mode, pageCount and errorCode are null until ragx knows them.
type AttachmentResponse struct {
	ID             uuid.UUID `json:"id"`
	ConversationID uuid.UUID `json:"conversationId"`
	Name           string    `json:"name"`
	MediaType      string    `json:"mediaType"`
	SizeBytes      int64     `json:"sizeBytes"`
	Status         string    `json:"status"`
	Mode           *string   `json:"mode"`
	PageCount      *int      `json:"pageCount"`
	ErrorCode      *string   `json:"errorCode"`
	CreatedAt      time.Time `json:"createdAt"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

func NewAttachmentResponse(view model.View) AttachmentResponse {
	a := view.Attachment
	out := AttachmentResponse{ID: a.ID, ConversationID: a.ConversationID, Name: a.Name, MediaType: a.MediaType, SizeBytes: a.SizeBytes,
		Status: string(view.Info.Status), PageCount: view.Info.PageCount, ErrorCode: view.Info.ErrorCode, CreatedAt: a.CreatedAt, ExpiresAt: view.ExpiresAt}
	if view.Info.Mode != nil {
		mode := string(*view.Info.Mode)
		out.Mode = &mode
	}
	return out
}

func NewAttachmentResponses(views []model.View) []AttachmentResponse {
	out := make([]AttachmentResponse, len(views))
	for i, view := range views {
		out[i] = NewAttachmentResponse(view)
	}
	return out
}

// UploadTarget is the browser's storage ticket: a presigned POST.
type UploadTarget struct {
	URL    string            `json:"url"`
	Fields map[string]string `json:"fields"`
}

// UploadResponse is ChatAttachmentUpload.
type UploadResponse struct {
	Attachment AttachmentResponse `json:"attachment"`
	Upload     UploadTarget       `json:"upload"`
	ExpiresAt  time.Time          `json:"expiresAt"`
}

func NewUploadResponse(upload model.Upload) UploadResponse {
	fields := upload.Fields
	if fields == nil {
		fields = map[string]string{}
	}
	return UploadResponse{Attachment: NewAttachmentResponse(upload.View), Upload: UploadTarget{URL: upload.URL, Fields: fields}, ExpiresAt: upload.ExpiresAt}
}

// SavedToKBResponse is SavedToKb.
type SavedToKBResponse struct {
	FileID   uuid.UUID `json:"fileId"`
	KBID     uuid.UUID `json:"kbId"`
	KBName   string    `json:"kbName"`
	FileName string    `json:"fileName"`
	Status   string    `json:"status"`
}

func NewSavedToKBResponse(saved model.SavedToKB) SavedToKBResponse {
	return SavedToKBResponse{FileID: saved.FileID, KBID: saved.KBID, KBName: saved.KBName, FileName: saved.FileName, Status: saved.Status}
}
