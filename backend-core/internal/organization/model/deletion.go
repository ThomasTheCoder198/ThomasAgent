package model

import (
	"time"

	"github.com/google/uuid"
)

type DeletionRun struct {
	ID         uuid.UUID
	DeadlineAt time.Time
}
type DeletionIdentifiers struct {
	Keys      []string
	Visitors  []string
	ToolNames []string
	Runs      []DeletionRun
}
