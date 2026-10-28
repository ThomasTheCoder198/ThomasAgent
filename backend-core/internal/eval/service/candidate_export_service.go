package service

import (
	"context"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// ExportSource reads every candidate of the tenant in ctx; the candidate repo satisfies it.
type ExportSource interface {
	ListForExport(ctx context.Context, db postgres.DBTX) ([]model.Candidate, error)
}

// CandidateExporter turns an org's candidates into the lines `core eval export-candidates` writes. It is the only
// bridge from the Inspector button to the golden set: core never calls Phoenix.
type CandidateExporter interface {
	Export(ctx context.Context) ([]model.ExportLine, error)
}

type CandidateExporterImpl struct {
	db   postgres.DBTX
	repo ExportSource
}

func NewCandidateExporter(db postgres.DBTX, repo ExportSource) CandidateExporter {
	return &CandidateExporterImpl{db: db, repo: repo}
}

func (e *CandidateExporterImpl) Export(ctx context.Context) ([]model.ExportLine, error) {
	if _, err := tenant.ID(ctx); err != nil {
		return nil, err
	}
	candidates, err := e.repo.ListForExport(ctx, e.db)
	if err != nil {
		return nil, errors.Normalize(err)
	}
	lines := make([]model.ExportLine, 0, len(candidates))
	for _, c := range candidates {
		lines = append(lines, model.NewExportLine(c))
	}
	return lines, nil
}
