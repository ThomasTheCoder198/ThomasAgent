package dto

import (
	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
)

type SourceOptionResponse struct {
	ID               uuid.UUID        `json:"id"`
	SourceID         uuid.UUID        `json:"sourceId"`
	Kind             model.SourceKind `json:"kind"`
	Name             string           `json:"name"`
	Slug             string           `json:"slug"`
	Status           string           `json:"status,omitempty"`
	Enabled          bool             `json:"enabled"`
	ToolCount        int              `json:"toolCount"`
	ReviewCount      int              `json:"reviewCount"`
	HasActiveVersion *bool            `json:"hasActiveVersion,omitempty"`
}

type SourceCountsResponse struct {
	All       int `json:"all"`
	Enabled   int `json:"enabled"`
	Attention int `json:"attention"`
}

func NewSourceOptionResponses(rows []model.SourceOption) []SourceOptionResponse {
	out := make([]SourceOptionResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, SourceOptionResponse{ID: row.ID, SourceID: row.SourceID, Kind: row.Kind, Name: row.Name, Slug: row.Slug, Status: row.Status, Enabled: row.Enabled, ToolCount: row.ToolCount, ReviewCount: row.ReviewCount, HasActiveVersion: row.HasActiveVersion})
	}
	return out
}

type ToolSourcesPreviewResponse struct {
	ToolCount int `json:"toolCount"`
	MaxTools  int `json:"maxTools"`
}
