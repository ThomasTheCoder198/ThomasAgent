package model

import (
	"time"

	"github.com/google/uuid"
)

type SourceKind string

const (
	KindGoogleDoc   SourceKind = "google_doc"
	KindGoogleSheet SourceKind = "google_sheet"
)

type SourceStatus string

const (
	SourceSyncing      SourceStatus = "syncing"
	SourceReady        SourceStatus = "ready"
	SourceFailed       SourceStatus = "failed"
	SourceAuthRequired SourceStatus = "auth_required"
)

// KBSource links one Drive file to one Knowledge Base. The KB file it feeds survives the link (FileID stays valid in
// ragx after the source is deleted).
type KBSource struct {
	TenantID     string
	ID           uuid.UUID
	KBID         uuid.UUID
	Kind         SourceKind
	DriveFileID  string
	Name         string
	FileID       *uuid.UUID
	Status       SourceStatus
	ErrorCode    *string
	ModifiedTime *time.Time
	LastSyncedAt *time.Time
	CreatedAt    time.Time
}

// SyncCandidate locates a source that may be due; the sync re-reads the live row in its own tenant context.
type SyncCandidate struct {
	TenantID string
	KBID     uuid.UUID
	SourceID uuid.UUID
}
