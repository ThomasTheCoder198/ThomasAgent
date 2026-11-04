package service

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	agentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

type ConversationService interface {
	List(ctx context.Context, params pagination.Params) (pagination.Page[model.ConversationSummary], error)
	Get(ctx context.Context, id uuid.UUID) (model.ConversationDetail, error)
	Messages(ctx context.Context, id uuid.UUID, params pagination.Params) (pagination.Page[model.Message], error)
	Rename(ctx context.Context, id uuid.UUID, title string) error
	Delete(ctx context.Context, id uuid.UUID) error
}

const (
	logKBLookupFailed = "conversation kb lookup failed"
	fieldKBID         = "kb_id"
)

type ConversationServiceImpl struct {
	pool          *pgxpool.Pool
	conversations repository.ConversationRepo
	messages      repository.MessageRepo
	runs          repository.RunRepo
	agents        agentrepository.AgentRepo
	kbs           agentservice.KnowledgeBaseLookup
	cfg           config.ConversationConfig
	log           *slog.Logger
}

func NewConversationService(pool *pgxpool.Pool, conversations repository.ConversationRepo, messages repository.MessageRepo, runs repository.RunRepo,
	agents agentrepository.AgentRepo, kbs agentservice.KnowledgeBaseLookup, cfg config.ConversationConfig, log *slog.Logger) ConversationService {
	return &ConversationServiceImpl{pool: pool, conversations: conversations, messages: messages, runs: runs, agents: agents, kbs: kbs, cfg: cfg, log: log}
}

func (s *ConversationServiceImpl) List(ctx context.Context, params pagination.Params) (pagination.Page[model.ConversationSummary], error) {
	var after *time.Time
	var afterID uuid.UUID
	if params.Cursor != "" {
		at, id, err := pagination.DecodeTime(params.Cursor)
		if err != nil {
			return pagination.Page[model.ConversationSummary]{}, err
		}
		parsed, err := uuid.Parse(id)
		if err != nil {
			return pagination.Page[model.ConversationSummary]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
		after, afterID = &at, parsed
	}
	rows, err := s.conversations.ListPage(ctx, s.pool, after, afterID, params.Fetch())
	if err != nil {
		return pagination.Page[model.ConversationSummary]{}, errors.Normalize(err)
	}
	summaries := make([]model.ConversationSummary, 0, len(rows))
	for _, c := range rows {
		summaries = append(summaries, model.ConversationSummary{ID: c.ID, Title: c.Title, AgentID: c.AgentID,
			Lines: []string{model.LineKB}, UpdatedAt: c.UpdatedAt})
	}
	return pagination.Trim(summaries, params, func(c model.ConversationSummary) string {
		return pagination.EncodeTime(c.UpdatedAt, c.ID.String())
	}), nil
}

func (s *ConversationServiceImpl) Get(ctx context.Context, id uuid.UUID) (model.ConversationDetail, error) {
	conversation, err := s.conversations.GetConversation(ctx, s.pool, id)
	if err != nil {
		return model.ConversationDetail{}, errors.Normalize(err)
	}
	messages, err := s.messages.ListLatest(ctx, s.pool, id, s.cfg.PageDefaultLimit)
	if err != nil {
		return model.ConversationDetail{}, errors.Normalize(err)
	}
	agent, err := s.agents.GetAgent(ctx, s.pool, conversation.AgentID)
	if err != nil {
		return model.ConversationDetail{}, errors.Normalize(err)
	}
	kb := s.lookupKB(ctx, agent.KBID)
	scope := model.Scope{Agent: model.ScopeAgent{ID: agent.ID, Name: agent.Name}, KB: kb, ToolSources: []model.ToolSource{}}
	if !kb.Missing {
		scope.ToolSources = append(scope.ToolSources, model.ToolSource{Line: model.LineKB, Name: kb.Name})
	}
	lastRun, err := s.lastRun(ctx, id)
	if err != nil {
		return model.ConversationDetail{}, err
	}
	return model.ConversationDetail{ID: conversation.ID, Title: conversation.Title, AgentID: conversation.AgentID, Scope: scope, Messages: messages, LastRun: lastRun}, nil
}

// lastRun reads the latest run only after the conversation passed the tenant and user check, so it never leaks a run id.
func (s *ConversationServiceImpl) lastRun(ctx context.Context, conversationID uuid.UUID) (*model.RunSummary, error) {
	run, ok, err := s.runs.LatestRun(ctx, s.pool, conversationID)
	if err != nil {
		return nil, errors.Normalize(err)
	}
	if !ok {
		return nil, nil
	}
	return &model.RunSummary{ID: run.ID, Status: run.Status, ErrorCode: run.ErrorCode, RequestID: run.RequestID, CostUSD: run.CostUSD}, nil
}

// lookupKB never fails a read. Index amendment 18: only KB_NOT_FOUND marks the KB missing; an outage leaves the name
// empty and the KB present, so the run keeps its KB tools and reports the outage per tool call.
func (s *ConversationServiceImpl) lookupKB(ctx context.Context, kbID uuid.UUID) model.ScopeKB {
	found, err := s.kbs.GetKnowledgeBase(ctx, kbID)
	if err == nil {
		return model.ScopeKB{ID: kbID, Name: found.Name}
	}
	if errors.CodeOf(err) == errors.CodeKbNotFound {
		return model.ScopeKB{ID: kbID, Missing: true}
	}
	s.log.WarnContext(ctx, logKBLookupFailed, slog.String(fieldKBID, kbID.String()), slog.String(logging.FieldErrorCode, string(errors.CodeOf(err))))
	return model.ScopeKB{ID: kbID}
}

func (s *ConversationServiceImpl) Rename(ctx context.Context, id uuid.UUID, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.FieldError(model.FieldTitle, errors.FieldCodeRequired)
	}
	if utf8.RuneCountInString(title) > model.TitleMaxRunes {
		return errors.FieldError(model.FieldTitle, errors.FieldCodeInvalid)
	}
	return errors.Normalize(s.conversations.SetTitle(ctx, s.pool, id, title))
}

func (s *ConversationServiceImpl) Delete(ctx context.Context, id uuid.UUID) error {
	return errors.Normalize(s.conversations.DeleteConversation(ctx, s.pool, id))
}

func (s *ConversationServiceImpl) Messages(ctx context.Context, id uuid.UUID, params pagination.Params) (pagination.Page[model.Message], error) {
	if _, err := s.conversations.GetConversation(ctx, s.pool, id); err != nil {
		return pagination.Page[model.Message]{}, errors.Normalize(err)
	}
	return ReadMessagePage(ctx, s.pool, s.messages, id, params)
}
