package model

import "github.com/google/uuid"

type RefreshCandidate struct {
	TenantID string
	ServerID uuid.UUID
}
