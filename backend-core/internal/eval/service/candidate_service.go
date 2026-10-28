package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// FieldLabel and FieldCursor name the request fields a validation error points at.
	FieldLabel  = "label"
	FieldCursor = "cursor"

	partTypeText           = "text"
	partTypeSourceDocument = "source-document"
	// answerPartSeparator joins the text parts of one answer (a model that calls a tool mid-answer writes several).
	answerPartSeparator = "\n"
	cursorSeparator     = "|"
)

// RunSource reads the run; the conversation repo's RunRepo satisfies it.
type RunSource interface {
	GetRun(ctx context.Context, db postgres.DBTX, id uuid.UUID) (convmodel.Run, error)
}

// ConversationSource proves the user may see the run's conversation: it filters tenant and session user.
type ConversationSource interface {
	GetConversation(ctx context.Context, db postgres.DBTX, id uuid.UUID) (convmodel.Conversation, error)
}

// MessageSource reads the conversation's stored messages.
type MessageSource interface {
	ListAll(ctx context.Context, db postgres.DBTX, conversationID uuid.UUID) ([]convmodel.Message, error)
}

type CandidateService interface {
	// Add copies the answered turn of runID into the eval dataset. The content comes from the stored conversation,
	// never from the caller. A repeat for the same run and user returns the stored row with Created false.
	Add(ctx context.Context, userID, runID uuid.UUID, in model.CandidateInput) (model.Candidate, error)
	// List returns the user's candidates newest first and the cursor of the next page ("" on the last page).
	List(ctx context.Context, userID uuid.UUID, limit int, cursor string) ([]model.Candidate, string, error)
	Delete(ctx context.Context, userID, id uuid.UUID) error
}

type CandidateServiceImpl struct {
	db            postgres.TransactionDB
	runs          RunSource
	conversations ConversationSource
	messages      MessageSource
	repo          repository.CandidateRepo
	maxRunes      int
	now           func() time.Time
}

func NewCandidateService(db postgres.TransactionDB, runs RunSource, conversations ConversationSource, messages MessageSource,
	repo repository.CandidateRepo, maxRunes int, now func() time.Time) CandidateService {
	return &CandidateServiceImpl{db: db, runs: runs, conversations: conversations, messages: messages, repo: repo, maxRunes: maxRunes, now: now}
}

// Add looks the run up through the tenant in ctx, then proves the session user owns its conversation, so another
// org's or another user's run is NOT_FOUND whatever org the path names (same order as the Run Inspector).
func (s *CandidateServiceImpl) Add(ctx context.Context, userID, runID uuid.UUID, in model.CandidateInput) (model.Candidate, error) {
	if !model.ValidLabel(in.Label) {
		return model.Candidate{}, errors.FieldError(FieldLabel, errors.FieldCodeInvalid)
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Candidate{}, err
	}
	run, err := s.runs.GetRun(ctx, s.db, runID)
	if err != nil {
		return model.Candidate{}, hideUnseen(err)
	}
	conversation, err := s.conversations.GetConversation(ctx, s.db, run.ConversationID)
	if err != nil {
		return model.Candidate{}, hideUnseen(err)
	}
	if conversation.UserID != userID {
		return model.Candidate{}, errors.ErrNotFound
	}
	messages, err := s.messages.ListAll(ctx, s.db, conversation.ID)
	if err != nil {
		return model.Candidate{}, errors.Normalize(err)
	}
	candidate, err := s.fromMessages(messages, run.AssistantMessageID)
	if err != nil {
		return model.Candidate{}, err
	}
	candidate.ID, candidate.TenantID, candidate.UserID = uuid.New(), tenantID, userID
	candidate.RunID, candidate.ConversationID = run.ID, conversation.ID
	candidate.Label, candidate.Note, candidate.CreatedAt = in.Label, s.trim(strings.TrimSpace(in.Note)), s.now().UTC()

	var stored model.Candidate
	var created bool
	err = postgres.WithTransaction(ctx, s.db, func(tx pgx.Tx) error {
		var insertErr error
		stored, created, insertErr = s.repo.Insert(ctx, tx, candidate)
		return insertErr
	})
	if err != nil {
		return model.Candidate{}, err
	}
	stored.Created = created
	return stored, nil
}

func (s *CandidateServiceImpl) List(ctx context.Context, userID uuid.UUID, limit int, cursor string) ([]model.Candidate, string, error) {
	var after *model.CandidateCursor
	if cursor != "" {
		decoded, err := decodeCandidateCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		after = &decoded
	}
	rows, err := s.repo.List(ctx, s.db, userID, limit, after)
	if err != nil {
		return nil, "", errors.Normalize(err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = encodeCandidateCursor(model.CandidateCursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	return rows, next, nil
}

func (s *CandidateServiceImpl) Delete(ctx context.Context, userID, id uuid.UUID) error {
	removed, err := s.repo.Delete(ctx, s.db, userID, id)
	if err != nil {
		return errors.Normalize(err)
	}
	if !removed {
		return errors.ErrNotFound
	}
	return nil
}

// part is the subset of a stored UIMessage part the candidate needs.
type part struct {
	Type             string          `json:"type"`
	Text             string          `json:"text"`
	Title            string          `json:"title"`
	Filename         string          `json:"filename"`
	ProviderMetadata json.RawMessage `json:"providerMetadata"`
}

// fromMessages finds the run's assistant message, the user message right before it (the question), everything
// earlier (history) and the source-document parts of the answer. A run whose answer is not stored yet is NOT_FOUND.
func (s *CandidateServiceImpl) fromMessages(messages []convmodel.Message, assistantID string) (model.Candidate, error) {
	answerAt := indexOfAnswer(messages, assistantID)
	if answerAt < 0 {
		return model.Candidate{}, errors.ErrNotFound
	}
	questionAt := indexOfQuestion(messages, answerAt)
	if questionAt < 0 {
		return model.Candidate{}, errors.ErrNotFound
	}
	answerParts := decodeParts(messages[answerAt].Parts)
	candidate := model.Candidate{
		Question: s.trim(joinText(decodeParts(messages[questionAt].Parts))),
		Answer:   s.trim(joinText(answerParts)),
		History:  []model.HistoryTurn{},
		Sources:  []model.CandidateSource{},
	}
	for _, m := range messages[:questionAt] {
		if text := joinText(decodeParts(m.Parts)); text != "" {
			candidate.History = append(candidate.History, model.HistoryTurn{Role: m.Role, Text: s.trim(text)})
		}
	}
	for _, p := range answerParts {
		if p.Type == partTypeSourceDocument {
			candidate.Sources = append(candidate.Sources, model.CandidateSource{Title: s.trim(p.Title), Filename: s.trim(p.Filename), ProviderMetadata: p.ProviderMetadata})
		}
	}
	return candidate, nil
}

func indexOfAnswer(messages []convmodel.Message, assistantID string) int {
	for i, m := range messages {
		if m.ID == assistantID && m.Role == convmodel.RoleAssistant {
			return i
		}
	}
	return -1
}

// indexOfQuestion is the nearest user message before the answer.
func indexOfQuestion(messages []convmodel.Message, answerAt int) int {
	for i := answerAt - 1; i >= 0; i-- {
		if messages[i].Role == convmodel.RoleUser {
			return i
		}
	}
	return -1
}

// trim keeps the first maxRunes runes, so a very long answer cannot grow the table without bound.
func (s *CandidateServiceImpl) trim(text string) string {
	if utf8.RuneCountInString(text) <= s.maxRunes {
		return text
	}
	return string([]rune(text)[:s.maxRunes])
}

// decodeParts reads a stored parts array; a malformed value reads as no parts, never as an error to the user.
func decodeParts(raw json.RawMessage) []part {
	var parts []part
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil
	}
	return parts
}

func joinText(parts []part) string {
	texts := make([]string, 0, len(parts))
	for _, p := range parts {
		if p.Type == partTypeText && p.Text != "" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, answerPartSeparator)
}

// hideUnseen turns what the user cannot see into NOT_FOUND; an outage stays an outage, never a 404.
func hideUnseen(err error) error {
	switch errors.CodeOf(err) {
	case errors.CodeRunNotActive, errors.CodeConversationNotFound:
		return errors.ErrNotFound
	default:
		return errors.Normalize(err)
	}
}

// encodeCandidateCursor is opaque to clients: base64url("<created_at RFC3339Nano>|<id>").
func encodeCandidateCursor(c model.CandidateCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.CreatedAt.UTC().Format(time.RFC3339Nano) + cursorSeparator + c.ID.String()))
}

func decodeCandidateCursor(cursor string) (model.CandidateCursor, error) {
	invalid := errors.FieldError(FieldCursor, errors.FieldCodeInvalid)
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return model.CandidateCursor{}, invalid
	}
	at, idText, found := strings.Cut(string(raw), cursorSeparator)
	if !found {
		return model.CandidateCursor{}, invalid
	}
	createdAt, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return model.CandidateCursor{}, invalid
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return model.CandidateCursor{}, invalid
	}
	return model.CandidateCursor{CreatedAt: createdAt, ID: id}, nil
}
