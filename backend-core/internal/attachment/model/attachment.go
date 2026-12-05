// Package model holds the chat attachment rows and the shapes the services pass around. Core stores who owns a file;
// status, mode and page count live in ragx and are read from there.
package model

import (
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// URLScheme is the only URL scheme a stored file part may carry (contracts/chat-attachment.json urlScheme).
	URLScheme        = "attachment:"
	imageMediaPrefix = "image/"

	FieldName      = "name"
	FieldSizeBytes = "sizeBytes"

	// NameMaxRunes bounds a file name; longer names are refused as invalid before anything is stored.
	NameMaxRunes = 255

	// ScopeMessage and ScopeConversation are the details.scope of ATTACHMENT_LIMIT_REACHED.
	ScopeMessage      = "message"
	ScopeConversation = "conversation"
	DetailScope       = "scope"
)

// Status is what a read shows. ragx says uploading, processing, ready or failed; core adds expired for a row past its
// retention, which it decides without asking ragx.
type Status string

const (
	StatusUploading  Status = "uploading"
	StatusProcessing Status = "processing"
	StatusReady      Status = "ready"
	StatusFailed     Status = "failed"
	StatusExpired    Status = "expired"
)

// Mode is how a ready attachment reaches the model (R4).
type Mode string

const (
	ModeInline  Mode = "inline"
	ModeIndexed Mode = "indexed"
	ModeImage   Mode = "image"
)

// mediaTypes are the allowed extensions of contracts/chat-attachment.json with the media type core stores. A drift
// test keeps the keys equal to that file.
var mediaTypes = map[string]string{
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".csv":  "text/csv",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".md":   "text/markdown",
	".txt":  "text/plain",
	".html": "text/html",
	".htm":  "text/html",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
}

// MediaTypeFor returns the media type of a file name's extension; ok=false for an extension that is not allowed.
func MediaTypeFor(name string) (string, bool) {
	mediaType, ok := mediaTypes[strings.ToLower(path.Ext(name))]
	return mediaType, ok
}

// Extensions lists the allowed extensions, for the drift test.
func Extensions() []string {
	out := make([]string, 0, len(mediaTypes))
	for ext := range mediaTypes {
		out = append(out, ext)
	}
	return out
}

// Attachment is one stored row. TenantID is read back for the purge job, which works across tenants.
type Attachment struct {
	ID                uuid.UUID
	TenantID          string
	ConversationID    uuid.UUID
	UserID            uuid.UUID
	Name              string
	MediaType         string
	SizeBytes         int64
	VisionText        *string
	CreatedAt         time.Time
	DeleteRequestedAt *time.Time
}

// ConversationRef is what an attachment route needs of the conversation: who owns it and which Agent answers in it.
type ConversationRef struct {
	UserID  uuid.UUID
	AgentID uuid.UUID
	Channel string
	// OwnerIsAdmin is true when the owner is the platform admin: those conversations are hidden from other readers.
	OwnerIsAdmin bool
}

// UploadInput is a presign request after the controller read it.
type UploadInput struct {
	Name      string
	SizeBytes int64
}

// Info is the ragx half of an attachment read: ragx owns these fields.
type Info struct {
	Status    Status
	Mode      *Mode
	PageCount *int
	ErrorCode *string
}

// View is one attachment as the API shows it.
type View struct {
	Attachment Attachment
	Info       Info
	ExpiresAt  time.Time
}

type Image struct {
	Bytes     []byte
	MediaType string
}

// IsImageMediaType checks the stored type against the upload allowlist.
func IsImageMediaType(value string) bool {
	for _, media := range mediaTypes {
		if media == value && strings.HasPrefix(media, imageMediaPrefix) {
			return true
		}
	}
	return false
}

// Upload is the presign answer: the attachment and the browser's storage ticket.
type Upload struct {
	View      View
	URL       string
	Fields    map[string]string
	ExpiresAt time.Time
}

// SavedToKB is the answer of save-to-kb.
type SavedToKB struct {
	FileID   uuid.UUID
	KBID     uuid.UUID
	KBName   string
	FileName string
	Status   string
}

// DescribeInput is one request to describe an image with the vision role. RunID ties the ledger row to the run that
// needed the description; ModelOverride is the Agent's vision pin, which goes before the org and platform role.
type DescribeInput struct {
	Attachment     ResolvedAttachment
	ConversationID uuid.UUID
	RunID          *uuid.UUID
	ModelOverride  *uuid.UUID
}

// ResolvedAttachment is what a run reads about one file part: the text of an inline file, the bytes of an image, or
// only the mode of an indexed one. Expired means the file is gone and the prompt says so.
type ResolvedAttachment struct {
	ID        uuid.UUID
	Name      string
	MediaType string
	Mode      Mode
	// PageCount is 0 when ragx did not report one.
	PageCount int
	Markdown  string
	// VisionText is the cached description of an image (the vision role wrote it on an earlier run), "" when none.
	VisionText string
	Expired    bool
}

type Preview struct {
	Mode      Mode
	Markdown  *string
	PageCount *int
	Truncated bool
}
