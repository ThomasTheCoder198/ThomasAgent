package service

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// CoreDeadLetters is core's own Redis side; platform/jobs.DeadLetters satisfies it. The stream is the source stream.
type CoreDeadLetters interface {
	List(ctx context.Context, stream, tenantID string, limit int) ([]platformjobs.DeadLetter, error)
	Delete(ctx context.Context, stream, entryID, tenantID string) (bool, error)
}

// RagxJobs is ragx's side; *ragx.Caller satisfies it. ReplayDeadLetters reads a nil entryIDs as "all".
type RagxJobs interface {
	ListDeadLetters(ctx context.Context, limit int) ([]ragx.DeadLetter, error)
	ReplayDeadLetters(ctx context.Context, stream string, entryIDs []string) (int, error)
	DiscardDeadLetter(ctx context.Context, stream, entryID string) error
	IngestSummary(ctx context.Context) (ragx.IngestSummary, error)
}

type DeadLetterService interface {
	// List answers every source for the org in ctx; a ragx outage marks only the ragx sources unavailable.
	List(ctx context.Context) ([]model.SourceList, error)
	// Replay forwards to ragx and returns how many entries moved; a core source is DEAD_LETTER_NOT_REPLAYABLE.
	Replay(ctx context.Context, actor uuid.UUID, source string, selection model.ReplaySelection) (int, error)
	// Discard removes one entry; another org's or a missing one is DEAD_LETTER_NOT_FOUND.
	Discard(ctx context.Context, actor uuid.UUID, source, entryID string) error
	IngestSummary(ctx context.Context) (model.IngestSummary, error)
}

// DeadLetterServiceImpl merges core's dead letters with ragx's for the org in the context. Every read and write is
// scoped by that tenant: core entries by their stored tenant_id, ragx's by the token's oid (rule 11).
type DeadLetterServiceImpl struct {
	db        postgres.DBTX
	core      CoreDeadLetters
	ragx      RagxJobs
	pageLimit int
}

func NewDeadLetterService(db postgres.DBTX, core CoreDeadLetters, ragx RagxJobs, pageLimit int) DeadLetterService {
	return &DeadLetterServiceImpl{db: db, core: core, ragx: ragx, pageLimit: pageLimit}
}

// List answers every source. A core failure fails the call; a ragx outage only marks the ragx sources unavailable, so
// the operator still sees core's entries.
func (s *DeadLetterServiceImpl) List(ctx context.Context) ([]model.SourceList, error) {
	orgID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	sources := model.Sources()
	lists := make([]model.SourceList, 0, len(sources))
	var ragxLetters map[string][]model.DeadLetter
	ragxDown := false
	for _, source := range sources {
		list := model.SourceList{Source: source.Name, Status: model.SourceStatusOK, Entries: []model.DeadLetter{}}
		switch source.Origin {
		case model.OriginCore:
			entries, err := s.listCore(ctx, source, orgID)
			if err != nil {
				return nil, err
			}
			list.Entries = entries
		case model.OriginRagx:
			if ragxLetters == nil {
				if ragxLetters, ragxDown, err = s.listRagx(ctx); err != nil {
					return nil, err
				}
			}
			if ragxDown {
				list.Status, list.RequestID = model.SourceStatusUnavailable, requestid.FromContext(ctx)
			} else {
				list.Entries = append(list.Entries, ragxLetters[source.Name]...)
			}
		}
		lists = append(lists, list)
	}
	return lists, nil
}

func (s *DeadLetterServiceImpl) listCore(ctx context.Context, source model.Source, orgID string) ([]model.DeadLetter, error) {
	raw, err := s.core.List(ctx, source.Stream, orgID, s.pageLimit)
	if err != nil {
		return nil, errors.Normalize(err)
	}
	entries := make([]model.DeadLetter, 0, len(raw))
	for _, entry := range raw {
		entries = append(entries, model.DeadLetter{
			Source: source.Name, Stream: source.Stream, EntryID: entry.EntryID, FailedAt: failedAt(entry.EntryID),
			ErrorCode: string(errors.CodeFromErrorText(entry.Cause)), Deliveries: entry.Deliveries, RequestID: entry.RequestID,
			IDs: coreIDs(entry.Payload), Replayable: source.Replayable,
		})
	}
	return entries, nil
}

// listRagx makes the one ragx call and groups its entries by source. Only RAGX_UNAVAILABLE (down, timeout, 5xx, a
// rejected token) means "unavailable"; any other error is a fault on core's side and fails the listing.
func (s *DeadLetterServiceImpl) listRagx(ctx context.Context) (grouped map[string][]model.DeadLetter, down bool, err error) {
	letters, err := s.ragx.ListDeadLetters(ctx, s.pageLimit)
	if err != nil {
		if errors.CodeOf(err) == errors.CodeRagxUnavailable {
			return map[string][]model.DeadLetter{}, true, nil
		}
		return nil, false, errors.Normalize(err)
	}
	grouped = make(map[string][]model.DeadLetter)
	for _, letter := range letters {
		source, ok := model.ParseSource(model.RagxSourceName(string(letter.Stream)))
		if !ok {
			continue
		}
		grouped[source.Name] = append(grouped[source.Name], model.DeadLetter{
			Source: source.Name, Stream: source.Stream, EntryID: letter.EntryId, FailedAt: letter.FailedAt, ErrorCode: letter.ErrorCode,
			Deliveries: int64(letter.Deliveries), RequestID: letter.RequestId, Replayable: source.Replayable,
			IDs: model.Ids{FileID: deref(letter.Ids.FileId), KBID: deref(letter.Ids.KbId), RunID: deref(letter.Ids.RunId), ConversationID: deref(letter.Ids.ConversationId)},
		})
	}
	return grouped, false, nil
}

// Replay forwards to ragx; a core source is refused before any call (R9).
func (s *DeadLetterServiceImpl) Replay(ctx context.Context, actor uuid.UUID, source string, selection model.ReplaySelection) (int, error) {
	known, ok := model.ParseSource(source)
	if !ok {
		return 0, errors.FieldError(fieldSource, errors.FieldCodeInvalid)
	}
	if !known.Replayable {
		return 0, errors.ErrDeadLetterNotReplayable
	}
	var entryIDs []string // nil means "all" to the ragx caller; a named list, even an empty one, is never nil
	if !selection.All {
		entryIDs = append([]string{}, selection.EntryIDs...)
	}
	replayed, err := s.ragx.ReplayDeadLetters(ctx, known.Stream, entryIDs)
	if err != nil {
		return 0, errors.Normalize(err)
	}
	return replayed, s.audit(ctx, actor, auditActionReplayed, known.Name, entryIDs, replayed)
}

// Discard removes one entry. Core's is removed only when its stored tenant is the context's, so another org's entry
// answers like a missing one.
func (s *DeadLetterServiceImpl) Discard(ctx context.Context, actor uuid.UUID, source, entryID string) error {
	known, ok := model.ParseSource(source)
	if !ok {
		return errors.ErrDeadLetterNotFound
	}
	var err error
	if known.Origin == model.OriginCore {
		err = s.discardCore(ctx, known, entryID)
	} else {
		err = errors.Normalize(s.ragx.DiscardDeadLetter(ctx, known.Stream, entryID))
	}
	if err != nil {
		return err
	}
	return s.audit(ctx, actor, auditActionDiscarded, known.Name, []string{entryID}, 1)
}

func (s *DeadLetterServiceImpl) discardCore(ctx context.Context, source model.Source, entryID string) error {
	orgID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	deleted, err := s.core.Delete(ctx, source.Stream, entryID, orgID)
	if err != nil {
		return errors.Normalize(err)
	}
	if !deleted {
		return errors.ErrDeadLetterNotFound
	}
	return nil
}

func (s *DeadLetterServiceImpl) IngestSummary(ctx context.Context) (model.IngestSummary, error) {
	summary, err := s.ragx.IngestSummary(ctx)
	if err != nil {
		return model.IngestSummary{}, errors.Normalize(err)
	}
	return model.IngestSummary{ByStatus: summary.ByStatus, OldestPendingAt: summary.OldestPendingAt}, nil
}

// audit records a mutation that already happened, so a failure here is reported, not hidden: the operator must know
// the action has no audit row. Entry ids and counts only, never a payload.
func (s *DeadLetterServiceImpl) audit(ctx context.Context, actor uuid.UUID, action, source string, entryIDs []string, count int) error {
	err := audit.Record(ctx, s.db, audit.Event{Actor: actor.String(), Action: action, TargetType: auditTargetDeadLetter, TargetID: source,
		Metadata: map[string]any{auditMetaSource: source, auditMetaEntryIDs: entryIDs, auditMetaCount: count}})
	return errors.Normalize(err)
}

// failedAt is the millisecond part of a Redis stream entry id; an id that has none gives the zero time.
func failedAt(entryID string) time.Time {
	millis, _, _ := strings.Cut(entryID, entryIDSeparator)
	value, err := strconv.ParseInt(millis, decimalBase, bitSize64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(value).UTC()
}

// coreIDs reads the ids out of a chat.runs payload. The user id and everything else in it stays behind; a payload that
// does not parse costs the entry its ids, not the listing.
func coreIDs(payload string) model.Ids {
	var job convmodel.ChatRunJob
	if json.Unmarshal([]byte(payload), &job) != nil {
		return model.Ids{}
	}
	return model.Ids{RunID: uuidOrEmpty(job.RunID), ConversationID: uuidOrEmpty(job.ConversationID)}
}

func uuidOrEmpty(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
