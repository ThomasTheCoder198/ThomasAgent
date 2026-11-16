package model

import (
	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

type SourceScope string

const (
	SourceScopeAll       SourceScope = "all"
	SourceScopeEnabled   SourceScope = "enabled"
	SourceScopeAttention SourceScope = "attention"
	QueryKind                        = "kind"
	QueryScope                       = "scope"
)

type SourceOptionQuery struct {
	Kind   SourceKind
	Text   string
	Scope  SourceScope
	Params pagination.Params
}

type SourceOption struct {
	ID, SourceID           uuid.UUID
	Kind                   SourceKind
	Name, Slug, Status     string
	Enabled                bool
	ToolCount, ReviewCount int
	HasActiveVersion       *bool
}

type SourceCounts struct{ All, Enabled, Attention int }

type SourceOptionPage struct {
	pagination.Page[SourceOption]
	Counts SourceCounts
}
