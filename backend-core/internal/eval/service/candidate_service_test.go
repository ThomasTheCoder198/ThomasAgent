package service_test

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	candidateOrg       = "org-a"
	candidateMaxRunes  = 8000
	candidateAnswerMsg = "a-2"
)

type callLog struct{ calls []string }

func (l *callLog) record(name string) { l.calls = append(l.calls, name) }

type candidateRuns struct {
	log *callLog
	run convmodel.Run
	err error
}

func (f candidateRuns) GetRun(context.Context, postgres.DBTX, uuid.UUID) (convmodel.Run, error) {
	f.log.record("GetRun")
	return f.run, f.err
}

type candidateConversations struct {
	log          *callLog
	conversation convmodel.Conversation
	err          error
}

func (f candidateConversations) GetConversation(context.Context, postgres.DBTX, uuid.UUID) (convmodel.Conversation, error) {
	f.log.record("GetConversation")
	return f.conversation, f.err
}

type candidateMessages struct {
	log      *callLog
	messages []convmodel.Message
}

func (f candidateMessages) ListAll(context.Context, postgres.DBTX, uuid.UUID) ([]convmodel.Message, error) {
	f.log.record("ListAll")
	return f.messages, nil
}

type candidateRepoFake struct {
	inserts int
	deleted bool
}

func (f *candidateRepoFake) Insert(_ context.Context, _ postgres.DBTX, c model.Candidate) (model.Candidate, bool, error) {
	f.inserts++
	return c, true, nil
}

func (f *candidateRepoFake) List(context.Context, postgres.DBTX, uuid.UUID, int, *model.CandidateCursor) ([]model.Candidate, error) {
	return nil, nil
}

func (f *candidateRepoFake) ListForExport(context.Context, postgres.DBTX) ([]model.Candidate, error) {
	return nil, nil
}

func (f *candidateRepoFake) Delete(context.Context, postgres.DBTX, uuid.UUID, uuid.UUID) (bool, error) {
	return f.deleted, nil
}

// candidateDB opens fakeCandidateTx values; the embedded interface stays nil because the fake repo ignores it.
type candidateDB struct{ postgres.DBTX }

func (candidateDB) Begin(context.Context) (pgx.Tx, error) { return &fakeCandidateTx{}, nil }

type fakeCandidateTx struct{ pgx.Tx }

func (*fakeCandidateTx) Commit(context.Context) error   { return nil }
func (*fakeCandidateTx) Rollback(context.Context) error { return nil }

type candidateFixture struct {
	svc          service.CandidateService
	log          *callLog
	repo         *candidateRepoFake
	ctxA         context.Context
	u1, u2       uuid.UUID
	runID        uuid.UUID
	orgA         string
	conversation uuid.UUID
}

type candidateOption func(*candidateSetup)

type candidateSetup struct {
	runs       candidateRuns
	convs      candidateConversations
	messages   candidateMessages
	maxRunes   int
	answerText string
}

func withRunMissing() candidateOption {
	return func(s *candidateSetup) { s.runs.err = errors.ErrRunNotActive }
}

func withConversationNotFound() candidateOption {
	return func(s *candidateSetup) { s.convs.err = errors.ErrConversationNotFound }
}

func withRunError(err error) candidateOption { return func(s *candidateSetup) { s.runs.err = err } }

func withAnswerRunes(n int) candidateOption {
	return func(s *candidateSetup) { s.answerText = strings.Repeat("ạ", n) }
}

func withMaxRunes(n int) candidateOption { return func(s *candidateSetup) { s.maxRunes = n } }

func withRunStillRunning() candidateOption {
	return func(s *candidateSetup) { s.runs.run.AssistantMessageID = "a-not-stored-yet" }
}

func textMessage(id, role, text string) convmodel.Message {
	parts, _ := json.Marshal([]map[string]string{{"type": "text", "text": text}})
	return convmodel.Message{ID: id, Role: role, Parts: parts}
}

func newCandidateFixture(t *testing.T, options ...candidateOption) *candidateFixture {
	t.Helper()
	log := &callLog{}
	u1, u2, conversation, runID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	setup := &candidateSetup{
		runs:     candidateRuns{log: log, run: convmodel.Run{ID: runID, ConversationID: conversation, AssistantMessageID: candidateAnswerMsg}},
		convs:    candidateConversations{log: log, conversation: convmodel.Conversation{ID: conversation, UserID: u1}},
		maxRunes: candidateMaxRunes, answerText: "6 ngày [1]",
	}
	for _, option := range options {
		option(setup)
	}
	answer := convmodel.Message{ID: candidateAnswerMsg, Role: convmodel.RoleAssistant}
	answer.Parts, _ = json.Marshal([]any{
		map[string]string{"type": "text", "text": setup.answerText},
		map[string]any{"type": "source-document", "sourceId": "s1", "title": "Quy chế", "filename": "quy-che.pdf",
			"providerMetadata": map[string]any{"thomas": map[string]any{"pageStart": 3}}},
		map[string]any{"type": "data-usage", "data": map[string]any{"inputTokens": 5}},
	})
	setup.messages = candidateMessages{log: log, messages: []convmodel.Message{
		textMessage("u-1", convmodel.RoleUser, "Nghỉ phép mấy ngày?"),
		textMessage("a-1", convmodel.RoleAssistant, "12 ngày [1]"),
		textMessage("u-2", convmodel.RoleUser, "Con trong thử việc thì sao?"),
		answer,
	}}
	repo := &candidateRepoFake{}
	now := func() time.Time { return time.Date(2026, 10, 29, 8, 0, 0, 0, time.UTC) }
	return &candidateFixture{
		svc:  service.NewCandidateService(candidateDB{}, setup.runs, setup.convs, setup.messages, repo, setup.maxRunes, now),
		log:  log,
		repo: repo, ctxA: tenant.WithID(t.Context(), candidateOrg), u1: u1, u2: u2, runID: runID, orgA: candidateOrg, conversation: conversation,
	}
}

func (f *candidateFixture) calls() []string { return f.log.calls }

func TestAdd_ReadsQuestionHistoryAnswerAndSourcesFromTheStoredConversation(t *testing.T) {
	f := newCandidateFixture(t)
	got, err := f.svc.Add(f.ctxA, f.u1, f.runID, model.CandidateInput{Label: "good", Note: "x"})
	require.NoError(t, err)
	require.Equal(t, "Con trong thử việc thì sao?", got.Question)
	require.Equal(t, "6 ngày [1]", got.Answer)
	require.Equal(t, []model.HistoryTurn{{Role: "user", Text: "Nghỉ phép mấy ngày?"}, {Role: "assistant", Text: "12 ngày [1]"}}, got.History)
	require.Len(t, got.Sources, 1)
	require.Equal(t, "Quy chế", got.Sources[0].Title)
	require.Equal(t, "quy-che.pdf", got.Sources[0].Filename)
	require.JSONEq(t, `{"thomas":{"pageStart":3}}`, string(got.Sources[0].ProviderMetadata))
	require.Equal(t, f.orgA, got.TenantID)
	require.Equal(t, f.u1, got.UserID)
	require.Equal(t, f.runID, got.RunID)
	require.Equal(t, f.conversation, got.ConversationID)
	require.Equal(t, "x", got.Note)
	require.True(t, got.Created)
	require.Equal(t, 1, f.repo.inserts)
}

func TestAdd_LookupOrderIsRunThenConversationThenMessagesAndStopsAtTheFirstMiss(t *testing.T) {
	f := newCandidateFixture(t, withRunMissing())
	_, err := f.svc.Add(f.ctxA, f.u1, f.runID, model.CandidateInput{Label: "good"})
	require.ErrorIs(t, err, errors.ErrNotFound)
	require.Equal(t, []string{"GetRun"}, f.calls())
	f2 := newCandidateFixture(t, withConversationNotFound())
	_, err = f2.svc.Add(f2.ctxA, f2.u2, f2.runID, model.CandidateInput{Label: "good"})
	require.ErrorIs(t, err, errors.ErrNotFound)
	require.Equal(t, []string{"GetRun", "GetConversation"}, f2.calls())
}

func TestAdd_AnotherUsersConversationIsNotFoundEvenIfTheRepoReturnedIt(t *testing.T) {
	f := newCandidateFixture(t)
	_, err := f.svc.Add(f.ctxA, f.u2, f.runID, model.CandidateInput{Label: "good"})
	require.ErrorIs(t, err, errors.ErrNotFound)
	require.Equal(t, []string{"GetRun", "GetConversation"}, f.calls())
	require.Zero(t, f.repo.inserts)
}

func TestAdd_AnOutageStaysAnOutageNotANotFound(t *testing.T) {
	f := newCandidateFixture(t, withRunError(&pgconn.PgError{Code: "57P01"}))
	_, err := f.svc.Add(f.ctxA, f.u1, f.runID, model.CandidateInput{Label: "good"})
	require.Error(t, err)
	require.False(t, stderrors.Is(err, errors.ErrNotFound))
	require.Equal(t, []string{"GetRun"}, f.calls())
}

func TestAdd_BadLabelIsRejectedBeforeAnyRead(t *testing.T) {
	f := newCandidateFixture(t)
	_, err := f.svc.Add(f.ctxA, f.u1, f.runID, model.CandidateInput{Label: "great"})
	require.ErrorIs(t, err, errors.ErrValidationFailed)
	require.Empty(t, f.calls())
	require.Zero(t, f.repo.inserts)
}

func TestAdd_TheAnswerQuestionAndSourcesAreTrimmedToTheConfiguredRunes(t *testing.T) {
	f := newCandidateFixture(t, withAnswerRunes(12000), withMaxRunes(8000))
	got, err := f.svc.Add(f.ctxA, f.u1, f.runID, model.CandidateInput{Label: "needs_review"})
	require.NoError(t, err)
	require.Equal(t, 8000, utf8.RuneCountInString(got.Answer))
}

func TestAdd_ARunWithoutAnAssistantMessageYetIsNotFound(t *testing.T) {
	f := newCandidateFixture(t, withRunStillRunning())
	_, err := f.svc.Add(f.ctxA, f.u1, f.runID, model.CandidateInput{Label: "good"})
	require.ErrorIs(t, err, errors.ErrNotFound)
	require.Equal(t, []string{"GetRun", "GetConversation", "ListAll"}, f.calls())
	require.Zero(t, f.repo.inserts)
}

func TestDelete_AMissingRowIsNotFound(t *testing.T) {
	f := newCandidateFixture(t)
	require.ErrorIs(t, f.svc.Delete(f.ctxA, f.u1, uuid.New()), errors.ErrNotFound)
	f.repo.deleted = true
	require.NoError(t, f.svc.Delete(f.ctxA, f.u1, uuid.New()))
}
