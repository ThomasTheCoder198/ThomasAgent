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
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/convaccess"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/costmask"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

type ConversationService interface {
	// List is scoped by the caller's permissions: the admin and conversations.read see every readable conversation, anyone
	// else only their own. It never answers FORBIDDEN.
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

// PrincipalReader loads the acting principal of the request. It is declared by its consumer (rule 2); the container
// wires membermiddleware.ContextPrincipalReader. A nil reader, or a context without a principal, reads only the
// caller's own conversations.
type PrincipalReader interface {
	Principal(ctx context.Context) (membermodel.Principal, error)
}

type ConversationServiceImpl struct {
	pool          *pgxpool.Pool
	conversations repository.ConversationRepo
	messages      repository.MessageRepo
	runs          repository.RunRepo
	agents        agentrepository.AgentRepo
	kbs           agentservice.KnowledgeBaseLookup
	cfg           config.ConversationConfig
	principals    PrincipalReader
	log           *slog.Logger
}

func NewConversationService(pool *pgxpool.Pool, conversations repository.ConversationRepo, messages repository.MessageRepo, runs repository.RunRepo,
	agents agentrepository.AgentRepo, kbs agentservice.KnowledgeBaseLookup, cfg config.ConversationConfig, principals PrincipalReader, log *slog.Logger) ConversationService {
	return &ConversationServiceImpl{pool: pool, conversations: conversations, messages: messages, runs: runs, agents: agents, kbs: kbs, cfg: cfg, principals: principals, log: log}
}

// readsOthers is the service's canRead rule (plan B5): a conversation of the caller's is always readable, and anyone
// else's is readable by a holder of conversations.read. The repository then keeps the platform admin's conversations
// out of that wider path, so a member gets CONVERSATION_NOT_FOUND for them exactly as for an unknown id.
func (s *ConversationServiceImpl) readsOthers(ctx context.Context) bool {
	return convaccess.Holds(ctx, s.principals, permission.ConversationsRead)
}

// readable reads a conversation for display. Writers never come through here.
func (s *ConversationServiceImpl) readable(ctx context.Context, id uuid.UUID) (model.Conversation, error) {
	return s.conversations.GetReadable(ctx, s.pool, id, s.readsOthers(ctx))
}

// listScope is the list's only scoping input (owner decision 2026-12-06): the caller's permissions. The admin and a
// holder of conversations.read list everything they may read; anyone else, and a caller with no principal, lists only
// their own. There is no request parameter and no refusal, so the answer for a caller without the permission is
// simply the shorter list.
func (s *ConversationServiceImpl) listScope(ctx context.Context) model.ListScope {
	if s.readsOthers(ctx) {
		return model.ScopeReadable
	}
	return model.ScopeOwn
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
	rows, err := s.conversations.ListPage(ctx, s.pool, after, afterID, params.Fetch(), s.listScope(ctx))
	if err != nil {
		return pagination.Page[model.ConversationSummary]{}, errors.Normalize(err)
	}
	creators, err := s.creatorsOf(ctx, rows)
	if err != nil {
		return pagination.Page[model.ConversationSummary]{}, err
	}
	summaries := make([]model.ConversationSummary, 0, len(rows))
	for _, c := range rows {
		summaries = append(summaries, model.ConversationSummary{ID: c.ID, Title: c.Title, AgentID: c.AgentID,
			Lines: []string{model.LineKB}, UpdatedAt: c.UpdatedAt, Source: model.SourceOf(c.Channel), CreatedBy: creators.of(c)})
	}
	return pagination.Trim(summaries, params, func(c model.ConversationSummary) string {
		return pagination.EncodeTime(c.UpdatedAt, c.ID.String())
	}), nil
}

// creatorIndex answers who created each listed conversation.
type creatorIndex map[uuid.UUID]model.Creator

// of is nil for a conversation with no user (widget, MCP). A user whose row has gone keeps an id with an empty name.
func (i creatorIndex) of(c model.Conversation) *model.Creator {
	if c.UserID == uuid.Nil {
		return nil
	}
	creator, ok := i[c.UserID]
	if !ok {
		creator = model.Creator{UserID: c.UserID}
	}
	return &creator
}

func (s *ConversationServiceImpl) creatorsOf(ctx context.Context, rows []model.Conversation) (creatorIndex, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, c := range rows {
		if c.UserID != uuid.Nil {
			ids = append(ids, c.UserID)
		}
	}
	found, err := s.conversations.Creators(ctx, s.pool, ids)
	if err != nil {
		return nil, errors.Normalize(err)
	}
	return found, nil
}

func (s *ConversationServiceImpl) Get(ctx context.Context, id uuid.UUID) (model.ConversationDetail, error) {
	conversation, err := s.readable(ctx, id)
	if err != nil {
		return model.ConversationDetail{}, errors.Normalize(err)
	}
	messages, err := s.messages.ListLatest(ctx, s.pool, id, s.cfg.PageDefaultLimit)
	if err != nil {
		return model.ConversationDetail{}, errors.Normalize(err)
	}
	messages = s.withoutMoney(ctx, messages)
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
	creators, err := s.creatorsOf(ctx, []model.Conversation{conversation})
	if err != nil {
		return model.ConversationDetail{}, err
	}
	return model.ConversationDetail{ID: conversation.ID, Title: conversation.Title, AgentID: conversation.AgentID, Scope: scope, Messages: messages, LastRun: lastRun,
		Source: model.SourceOf(conversation.Channel), CreatedBy: creators.of(conversation)}, nil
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
	summary := &model.RunSummary{ID: run.ID, Status: run.Status, ErrorCode: run.ErrorCode, RequestID: run.RequestID, CostUSD: run.CostUSD}
	if s.hidesMoney(ctx) {
		summary.CostUSD, summary.CostHidden = nil, true
	}
	return summary, nil
}

// hidesMoney is D12: a caller with a principal that lacks usage.read never receives an amount. No principal (a
// worker, a test) keeps today's behaviour, because the route label already stopped anyone who should not be here.
func (s *ConversationServiceImpl) hidesMoney(ctx context.Context) bool {
	return convaccess.Lacks(ctx, s.principals, permission.UsageRead)
}

// withoutMoney removes costUsd from the data-usage parts of messages read for a caller that may not see money.
func (s *ConversationServiceImpl) withoutMoney(ctx context.Context, messages []model.Message) []model.Message {
	if !s.hidesMoney(ctx) {
		return messages
	}
	out := make([]model.Message, len(messages))
	for i, message := range messages {
		message.Parts = costmask.StripParts(message.Parts)
		out[i] = message
	}
	return out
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

// Delete removes the caller's own conversation, whatever their permissions. Someone else's needs conversations.delete,
// and a caller without it gets CONVERSATION_NOT_FOUND, as for any write to a conversation the caller did not create.
// The admin's conversations are never reachable by a member: the repository leaves them out of the wider path.
func (s *ConversationServiceImpl) Delete(ctx context.Context, id uuid.UUID) error {
	includeOthers := convaccess.Holds(ctx, s.principals, permission.ConversationsDelete)
	return errors.Normalize(s.conversations.DeleteConversation(ctx, s.pool, id, includeOthers))
}

func (s *ConversationServiceImpl) Messages(ctx context.Context, id uuid.UUID, params pagination.Params) (pagination.Page[model.Message], error) {
	if _, err := s.readable(ctx, id); err != nil {
		return pagination.Page[model.Message]{}, errors.Normalize(err)
	}
	page, err := ReadMessagePage(ctx, s.pool, s.messages, id, params)
	page.Items = s.withoutMoney(ctx, page.Items)
	return page, err
}
