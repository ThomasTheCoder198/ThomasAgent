package model

import "github.com/google/uuid"

type CollectionSource struct {
	ID   uuid.UUID
	Slug string
	Kind SourceKind
	App  App
}

type NamedSource struct {
	ID   uuid.UUID
	Name string
}
