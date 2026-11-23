package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

// KBSourceService links Google Docs and Sheets to a Knowledge Base and keeps the link in sync. Every method works for
// the org in ctx; a source of another KB or org is KB_SOURCE_NOT_FOUND.
type KBSourceService interface {
	List(ctx context.Context, kbID uuid.UUID, params pagination.Params) (pagination.Page[googlemodel.KBSource], error)
	// Add reads the file's metadata, refuses anything but a Doc or Sheet (GOOGLE_FILE_NOT_SUPPORTED), links it (a file
	// already linked to the KB is KB_SOURCE_CONFLICT) and imports it through ragx. A failed first import leaves no source
	// behind, so the operator can retry.
	Add(ctx context.Context, kbID uuid.UUID, driveFileID string) (googlemodel.KBSource, error)
	// Delete unlinks the source; the KB file it produced stays in the KB.
	Delete(ctx context.Context, kbID, id uuid.UUID) error
	// Sync imports the source again now, even when Drive's modifiedTime is unchanged.
	Sync(ctx context.Context, kbID, id uuid.UUID) error
}

type KBSourceServiceImpl struct{ *engine }

func NewKBSourceService(deps SourceDeps) KBSourceService {
	return &KBSourceServiceImpl{engine: newEngine(deps)}
}

func (s *KBSourceServiceImpl) List(ctx context.Context, kbID uuid.UUID, params pagination.Params) (pagination.Page[googlemodel.KBSource], error) {
	var page pagination.Page[googlemodel.KBSource]
	err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) (err error) {
		page, err = s.deps.Sources.List(ctx, tx, kbID, params)
		return err
	})
	return page, err
}

func (s *KBSourceServiceImpl) Add(ctx context.Context, kbID uuid.UUID, driveFileID string) (googlemodel.KBSource, error) {
	token, err := s.deps.Tokens.AccessToken(ctx)
	if err != nil {
		return googlemodel.KBSource{}, err
	}
	file, err := s.deps.Drive.File(ctx, token, driveFileID)
	if isAuthLost(err) {
		return googlemodel.KBSource{}, s.driveAuthLost(ctx, err)
	}
	if err != nil {
		return googlemodel.KBSource{}, err
	}
	kind, err := googleclient.KindOf(file)
	if err != nil {
		return googlemodel.KBSource{}, err
	}
	source := googlemodel.KBSource{ID: uuid.New(), KBID: kbID, Kind: kind, DriveFileID: file.ID, Name: file.Name,
		Status: googlemodel.SourceSyncing, CreatedAt: s.deps.Now().UTC()}
	// The row goes in first: the unique key is what refuses the same file twice, before any import is paid for.
	err = s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		if err := s.deps.Sources.Insert(ctx, tx, source); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionSourceAdded, source)
	})
	if err != nil {
		return googlemodel.KBSource{}, err
	}
	ctx = withRequestID(ctx)
	imported, err := s.importFile(ctx, source, token, file)
	if err != nil {
		s.dropAfterFailedImport(ctx, source)
		return googlemodel.KBSource{}, err
	}
	source = s.markImported(source, file, imported)
	if err := s.save(ctx, source); err != nil {
		return googlemodel.KBSource{}, err
	}
	s.observe(metrics.GoogleSyncImported)
	return source, nil
}

// dropAfterFailedImport removes the row a first import never finished, detached from the caller's cancellation.
func (s *KBSourceServiceImpl) dropAfterFailedImport(ctx context.Context, source googlemodel.KBSource) {
	detached := context.WithoutCancel(ctx)
	err := s.deps.Tx.WithTransaction(detached, func(tx pgx.Tx) error { return s.deps.Sources.Delete(detached, tx, source.KBID, source.ID) })
	if err != nil && s.deps.Log != nil {
		s.deps.Log.WarnContext(ctx, logSourceFailed, logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
}

func (s *KBSourceServiceImpl) Delete(ctx context.Context, kbID, id uuid.UUID) error {
	return s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		source, err := s.deps.Sources.Get(ctx, tx, kbID, id)
		if err != nil {
			return err
		}
		if err := s.deps.Sources.Delete(ctx, tx, kbID, id); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionSourceRemoved, source)
	})
}

func (s *KBSourceServiceImpl) Sync(ctx context.Context, kbID, id uuid.UUID) error {
	var source googlemodel.KBSource
	err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) (err error) {
		source, err = s.deps.Sources.Get(ctx, tx, kbID, id)
		return err
	})
	if err != nil {
		return err
	}
	_, err = s.syncOne(ctx, source, true)
	return err
}
