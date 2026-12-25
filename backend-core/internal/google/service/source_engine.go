package service

import (
	"context"
	stderrors "errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	googlerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// importLockPrefix names the per-org import lock: one Drive import at a time per org (R11), across processes.
	importLockPrefix = "lock:google-import:"
	// importLockPoll is how often a run that lost the lock tries again; the wait itself is bounded by ImportTimeout.
	importLockPoll = 100 * time.Millisecond

	auditTargetSource        = "kb_source"
	auditActionSourceAdded   = "kb.source.added"
	auditActionSourceRemoved = "kb.source.removed"
	metaDriveFileID          = "driveFileId"
	metaKBID                 = "kbId"

	logSourceSync   = "google kb source synced"
	logSourceFailed = "google kb source sync failed"
	fieldSourceID   = "source_id"
)

// TokenSource is the org's Google access token and the verdict on it; GoogleAuthService implements it.
type TokenSource interface {
	AccessToken(ctx context.Context) (string, error)
	// RevokeAuthorization is called when Drive refuses the token: the connection and its sources are flagged together.
	RevokeAuthorization(ctx context.Context) error
}

// DriveReader is the part of client.DriveClient the sources use.
type DriveReader interface {
	File(ctx context.Context, token, id string) (googleclient.DriveFile, error)
	ExportURL(file googleclient.DriveFile) (url, ext string, err error)
}

// KBImporter is the part of ragx.Caller that imports an export as a new KB file version.
type KBImporter interface {
	ImportKBFile(ctx context.Context, kbID uuid.UUID, input ragx.KBImportInput) (ragx.KbFile, error)
}

// SyncRecorder counts source syncs by outcome (core_google_sync_total); it is optional.
type SyncRecorder interface {
	ObserveGoogleSync(outcome string)
}

// SourceDeps is everything the KB source service and the periodic sync share.
type SourceDeps struct {
	Tx      TxRunner
	Sources googlerepository.SourceRepo
	Tokens  TokenSource
	Drive   DriveReader
	Ragx    KBImporter
	// Locker is optional: without it two processes may import for one org at once.
	Locker  RefreshLocker
	Audit   AuditWriter
	Metrics SyncRecorder
	Config  config.GoogleConfig
	Log     *slog.Logger
	Now     func() time.Time
}

// engine holds the steps a manual add, a manual sync and the periodic sync have in common.
type engine struct{ deps SourceDeps }

func newEngine(deps SourceDeps) *engine {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &engine{deps: deps}
}

func (e *engine) observe(outcome string) {
	if e.deps.Metrics != nil {
		e.deps.Metrics.ObserveGoogleSync(outcome)
	}
}

// withImportLock serializes the org's imports: ragx versions a file by name, and two imports of one org racing for the
// same Drive file would race for the same version.
func (e *engine) withImportLock(ctx context.Context, fn func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, e.deps.Config.ImportTimeout)
	defer cancel()
	if e.deps.Locker == nil {
		return fn(ctx)
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	for {
		release, acquired, err := e.deps.Locker.Lock(ctx, importLockPrefix+tenantID, e.deps.Config.ImportTimeout)
		if err != nil {
			return err
		}
		if acquired {
			defer release()
			return fn(ctx)
		}
		select {
		case <-ctx.Done():
			return errors.ErrDependencyTimeout
		case <-time.After(importLockPoll):
		}
	}
}

// importFile asks ragx to download the export and ingest it as the next version of the KB file. The token goes only in
// the request body; the export URL carries none.
func (e *engine) importFile(ctx context.Context, source googlemodel.KBSource, token string, file googleclient.DriveFile) (ragx.KbFile, error) {
	exportURL, ext, err := e.deps.Drive.ExportURL(file)
	if err != nil {
		return ragx.KbFile{}, err
	}
	var imported ragx.KbFile
	err = e.withImportLock(ctx, func(ctx context.Context) error {
		var err error
		imported, err = e.deps.Ragx.ImportKBFile(ctx, source.KBID, ragx.KBImportInput{Name: file.Name, Extension: ragx.KBImportInputExtension(ext),
			SourceUrl: exportURL, AccessToken: token, SourceRef: source.DriveFileID})
		return err
	})
	return imported, err
}

// markImported records a finished import: the KB file, the Drive version it came from and the time.
func (e *engine) markImported(source googlemodel.KBSource, file googleclient.DriveFile, imported ragx.KbFile) googlemodel.KBSource {
	now := e.deps.Now().UTC()
	fileID := uuid.UUID(imported.Id)
	modified := file.ModifiedTime.UTC()
	source.Name, source.FileID, source.Status, source.ErrorCode = file.Name, &fileID, googlemodel.SourceReady, nil
	source.ModifiedTime, source.LastSyncedAt = &modified, &now
	return source
}

func (e *engine) save(ctx context.Context, source googlemodel.KBSource) error {
	return e.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error { return e.deps.Sources.Update(ctx, tx, source) })
}

// saveDetached writes a verdict that must survive the caller's cancellation (a deadline hit mid-import).
func (e *engine) saveDetached(ctx context.Context, source googlemodel.KBSource) error {
	return e.save(context.WithoutCancel(ctx), source)
}

func (e *engine) record(ctx context.Context, tx pgx.Tx, action string, source googlemodel.KBSource) error {
	if e.deps.Audit == nil {
		return nil
	}
	return e.deps.Audit.Record(ctx, tx, audit.Event{Actor: authmiddleware.AuditActorFromContext(ctx), Action: action, TargetType: auditTargetSource, TargetID: source.ID.String(),
		Metadata: map[string]any{metaKBID: source.KBID.String(), metaDriveFileID: source.DriveFileID}})
}

// flagAuthRequired is what a lost Google grant does to the org's sources: they wait for the operator's reconnect. A
// failure to write it never hides the answer the caller returns.
func (e *engine) flagAuthRequired(ctx context.Context) {
	detached := context.WithoutCancel(ctx)
	err := e.deps.Tx.WithTransaction(detached, func(tx pgx.Tx) error {
		_, err := e.deps.Sources.MarkAuthRequired(detached, tx)
		return err
	})
	if err != nil && e.deps.Log != nil {
		e.deps.Log.WarnContext(ctx, logSourceFailed, logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
}

func isAuthLost(err error) bool {
	return stderrors.Is(err, errors.ErrGoogleAuthRequired) || stderrors.Is(err, errors.ErrGoogleNotConnected)
}

// withRequestID gives a job's context the request id its ragx call is signed with; an API request already has one.
func withRequestID(ctx context.Context) context.Context {
	if requestid.FromContext(ctx) != "" {
		return ctx
	}
	return requestid.NewContext(ctx, requestid.NewJob())
}

// syncOne brings one source up to date. It is the whole of the periodic sync's per-source work and of a manual sync,
// which only differs in force: a manual sync imports even when Drive's modifiedTime is unchanged.
func (e *engine) syncOne(ctx context.Context, source googlemodel.KBSource, force bool) (string, error) {
	start := e.deps.Now()
	outcome, err := e.syncSource(withRequestID(ctx), source, force)
	e.observe(outcome)
	e.logSync(ctx, source, outcome, e.deps.Now().Sub(start), err)
	return outcome, err
}

func (e *engine) syncSource(ctx context.Context, source googlemodel.KBSource, force bool) (string, error) {
	token, err := e.deps.Tokens.AccessToken(ctx)
	if err != nil {
		return e.authOrFail(ctx, err)
	}
	file, err := e.deps.Drive.File(ctx, token, source.DriveFileID)
	switch {
	case isAuthLost(err):
		return metrics.GoogleSyncAuthRequired, e.driveAuthLost(ctx, err)
	case stderrors.Is(err, errors.ErrGoogleFileNotSupported):
		// The file is gone, or no longer reaches this app: the source fails, the KB file it produced stays.
		return metrics.GoogleSyncMissing, e.fail(ctx, source, err)
	case err != nil:
		// Drive is down or throttling: not a verdict on the source, so its status stays and the next run tries again.
		return metrics.GoogleSyncFailed, err
	}
	if !force && source.Status == googlemodel.SourceReady && unchanged(source, file) {
		now := e.deps.Now().UTC()
		source.LastSyncedAt = &now
		return metrics.GoogleSyncUnchanged, e.save(ctx, source)
	}
	imported, err := e.importFile(ctx, source, token, file)
	if err != nil {
		return metrics.GoogleSyncFailed, e.fail(ctx, source, err)
	}
	return metrics.GoogleSyncImported, e.save(ctx, e.markImported(source, file, imported))
}

func unchanged(source googlemodel.KBSource, file googleclient.DriveFile) bool {
	return source.ModifiedTime != nil && source.ModifiedTime.Equal(file.ModifiedTime)
}

// driveAuthLost handles Drive refusing a token the store still holds as valid: that is a confirmed loss of access, so it
// goes through the auth service's one revocation (connection and sources), and the caller still gets the Drive error.
func (e *engine) driveAuthLost(ctx context.Context, cause error) error {
	_ = e.deps.Tokens.RevokeAuthorization(ctx) // answers GOOGLE_AUTH_REQUIRED by design; its write failure is logged there
	return cause
}

// authOrFail flags the org's sources when Google access is gone and returns the error unchanged.
func (e *engine) authOrFail(ctx context.Context, err error) (string, error) {
	if isAuthLost(err) {
		e.flagAuthRequired(ctx)
		return metrics.GoogleSyncAuthRequired, err
	}
	return metrics.GoogleSyncFailed, err
}

// fail marks the source failed with the catalog code, keeping its file and last good sync, and returns cause.
func (e *engine) fail(ctx context.Context, source googlemodel.KBSource, cause error) error {
	code := string(errors.CodeOf(cause))
	source.Status, source.ErrorCode = googlemodel.SourceFailed, &code
	if err := e.saveDetached(ctx, source); err != nil && e.deps.Log != nil {
		e.deps.Log.WarnContext(ctx, logSourceFailed, logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
	return cause
}

// logSync writes the boundary line of one source sync: ids, outcome and duration, never a name, token or URL.
func (e *engine) logSync(ctx context.Context, source googlemodel.KBSource, outcome string, elapsed time.Duration, err error) {
	if e.deps.Log == nil {
		return
	}
	attrs := []any{fieldSourceID, source.ID, logging.FieldOutcome, outcome, logging.FieldDurationMS, elapsed.Milliseconds()}
	if err != nil {
		e.deps.Log.WarnContext(ctx, logSourceFailed, append(attrs, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	e.deps.Log.InfoContext(ctx, logSourceSync, attrs...)
}
