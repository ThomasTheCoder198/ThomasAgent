// Package dto holds the Google HTTP shapes (contracts/openapi/core.v1.yaml GoogleConnection, GoogleAuthStart,
// GooglePickerConfig, KbSource, KbSourceInput).
package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
)

// FieldDriveFileID is the request field the source input names in a validation error.
const FieldDriveFileID = "driveFileId"

// ConnectionResponse is GoogleConnection; email and connectedAt are null until the org connects.
type ConnectionResponse struct {
	Configured  bool       `json:"configured"`
	Status      string     `json:"status"`
	Email       *string    `json:"email"`
	ConnectedAt *time.Time `json:"connectedAt"`
}

func NewConnectionResponse(view googlemodel.ConnectionView) ConnectionResponse {
	return ConnectionResponse{Configured: view.Configured, Status: string(view.Status), Email: view.Email, ConnectedAt: view.ConnectedAt}
}

// AuthStartResponse is GoogleAuthStart: the URL to open, never a redirect, so the UI decides how to open it.
type AuthStartResponse struct {
	AuthorizationURL string `json:"authorizationUrl"`
}

// PickerConfigResponse is GooglePickerConfig.
type PickerConfigResponse struct {
	APIKey      string    `json:"apiKey"`
	AppID       string    `json:"appId"`
	ClientID    string    `json:"clientId"`
	AccessToken string    `json:"accessToken"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

func NewPickerConfigResponse(config googlemodel.PickerConfig) PickerConfigResponse {
	return PickerConfigResponse{APIKey: config.APIKey, AppID: config.AppID, ClientID: config.ClientID, AccessToken: config.AccessToken, ExpiresAt: config.ExpiresAt}
}

// SourceInput is KbSourceInput.
type SourceInput struct {
	DriveFileID string `json:"driveFileId"`
}

// Validate answers VALIDATION_FAILED for a missing Drive file id.
func (i SourceInput) Validate() error {
	if i.DriveFileID == "" {
		return errors.FieldError(FieldDriveFileID, errors.FieldCodeRequired)
	}
	return nil
}

// SourceResponse is KbSource.
type SourceResponse struct {
	ID           uuid.UUID  `json:"id"`
	KBID         uuid.UUID  `json:"kbId"`
	Kind         string     `json:"kind"`
	DriveFileID  string     `json:"driveFileId"`
	Name         string     `json:"name"`
	FileID       *uuid.UUID `json:"fileId"`
	Status       string     `json:"status"`
	ErrorCode    *string    `json:"errorCode"`
	ModifiedTime *time.Time `json:"modifiedTime"`
	LastSyncedAt *time.Time `json:"lastSyncedAt"`
}

func NewSourceResponse(s googlemodel.KBSource) SourceResponse {
	return SourceResponse{ID: s.ID, KBID: s.KBID, Kind: string(s.Kind), DriveFileID: s.DriveFileID, Name: s.Name, FileID: s.FileID,
		Status: string(s.Status), ErrorCode: s.ErrorCode, ModifiedTime: s.ModifiedTime, LastSyncedAt: s.LastSyncedAt}
}

func NewSourceResponses(sources []googlemodel.KBSource) []SourceResponse {
	out := make([]SourceResponse, len(sources))
	for i, s := range sources {
		out[i] = NewSourceResponse(s)
	}
	return out
}
