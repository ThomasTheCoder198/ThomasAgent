package service

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	fieldQuestion       = "question"
	fieldConversationID = "conversationId"
	fieldLang           = "lang"

	// storedPartType is the part type of a stored user message, as the chat DTO writes it.
	storedPartType = "text"

	// workingLabel* is what a progress tick says before the run has reported any status.
	workingLabelVI = "Đang xử lý…"
	workingLabelEN = "Working…"
)

// ChatRunner is the part of chat/service.ChatService an MCP call uses (the consumer declares it, rule 2); chat's
// internals stay out of reach, as for the widget.
type ChatRunner interface {
	Begin(ctx context.Context, req chatmodel.ChatRequest) (chatmodel.StartedRun, error)
	Follow(ctx context.Context, run chatmodel.StartedRun, emit func(chatmodel.Event) error)
	Stop(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error)
}

// AskService runs one question against the caller's Agent and returns the cited answer.
type AskService interface {
	// Ask validates in, passes the limits, runs the Agent and waits for the answer. progress receives a status label
	// whenever the run changes status, and the last label again every ProgressInterval; it may be called from two
	// goroutines but never concurrently. Every failure is an AppError: a refused call before the run, the run's own
	// catalog error after it. ctx ending stops the run (ChatRunner.Follow does that).
	Ask(ctx context.Context, caller Caller, in dto.AskInput, progress func(message string)) (dto.AskOutput, error)
}

type AskServiceParams struct {
	Runner ChatRunner
	Limits Limits
	// MessageMaxRunes is CORE_CHAT_MESSAGE_MAX_RUNES: a question is as long as a chat message may be.
	MessageMaxRunes int
	Cfg             config.MCPServerConfig
	// NewID makes the id of the user message; NewTicker is time.NewTicker's channel and stop. Both are replaced in tests.
	NewID     func() string
	NewTicker func(d time.Duration) (ticks <-chan time.Time, stop func())
}

type AskServiceImpl struct{ AskServiceParams }

func NewAskService(params AskServiceParams) AskService {
	if params.NewID == nil {
		params.NewID = uuid.NewString
	}
	if params.NewTicker == nil {
		params.NewTicker = func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		}
	}
	return &AskServiceImpl{params}
}

// question is a validated AskInput.
type question struct {
	text           string
	conversationID uuid.UUID
	lang           errors.Lang
}

func (s *AskServiceImpl) validate(in dto.AskInput) (question, error) {
	q := question{text: strings.TrimSpace(in.Question), lang: errors.LangVI}
	if q.text == "" {
		return question{}, errors.FieldError(fieldQuestion, errors.FieldCodeRequired)
	}
	if utf8.RuneCountInString(q.text) > s.MessageMaxRunes {
		return question{}, errors.FieldError(fieldQuestion, errors.FieldCodeInvalid)
	}
	if in.ConversationID != "" {
		id, err := uuid.Parse(in.ConversationID)
		if err != nil || id == uuid.Nil {
			return question{}, errors.FieldError(fieldConversationID, errors.FieldCodeInvalid)
		}
		q.conversationID = id
	}
	switch errors.Lang(in.Lang) {
	case "":
	case errors.LangVI, errors.LangEN:
		q.lang = errors.Lang(in.Lang)
	default:
		return question{}, errors.FieldError(fieldLang, errors.FieldCodeInvalid)
	}
	return q, nil
}

func (s *AskServiceImpl) Ask(ctx context.Context, caller Caller, in dto.AskInput, progress func(string)) (dto.AskOutput, error) {
	q, err := s.validate(in)
	if err != nil {
		return dto.AskOutput{}, err
	}
	// Tenant and key come from the verified key, never from the request; the chat service reads both from ctx.
	ctx = mcpcaller.With(tenant.WithID(ctx, caller.TenantID), mcpcaller.Caller{KeyID: caller.KeyID, AgentID: caller.AgentID})
	if err := s.Limits.Check(ctx, caller.Key); err != nil {
		return dto.AskOutput{}, err
	}
	message, err := userMessage(s.NewID(), q.text)
	if err != nil {
		return dto.AskOutput{}, err
	}
	started, err := s.Runner.Begin(ctx, chatmodel.ChatRequest{
		Channel: chatmodel.ChannelMCP, MCPKeyID: caller.KeyID, AgentID: &caller.AgentID, Trigger: chatmodel.TriggerSubmit,
		Message: message, ConversationID: q.conversationID, Lang: q.lang, MaxKeyRuns: s.Cfg.MaxConcurrentPerKey,
	})
	if err != nil {
		return dto.AskOutput{}, err
	}
	var c collector
	s.follow(ctx, started, q.lang, &c, progress)
	return c.result(requestid.FromContext(ctx), started.ConversationID.String())
}

// follow relays the run into c and reports progress until the run ends. The ticker goroutine ends before follow returns.
func (s *AskServiceImpl) follow(ctx context.Context, run chatmodel.StartedRun, lang errors.Lang, c *collector, progress func(string)) {
	var mu sync.Mutex
	last := workingLabel(lang)
	report := func(message string) {
		mu.Lock()
		defer mu.Unlock()
		progress(message)
	}
	ticks, stopTicker := s.NewTicker(s.Cfg.ProgressInterval)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-ticks:
				mu.Lock()
				label := last
				mu.Unlock()
				report(label)
			case <-done:
				return
			}
		}
	}()
	s.Runner.Follow(ctx, run, func(e chatmodel.Event) error {
		c.add(e)
		if status, ok := e.(chatmodel.Status); ok {
			mu.Lock()
			last = status.Label
			mu.Unlock()
			report(status.Label)
		}
		return nil
	})
	close(done)
	stopTicker()
	wg.Wait()
}

func workingLabel(lang errors.Lang) string {
	if lang == errors.LangEN {
		return workingLabelEN
	}
	return workingLabelVI
}

// userMessage is the question as a stored plain-text message, the form the chat DTO makes of a browser's message.
func userMessage(id, text string) (chatmodel.UserMessage, error) {
	parts, err := json.Marshal([]struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{{Type: storedPartType, Text: text}})
	if err != nil {
		return chatmodel.UserMessage{}, errors.ErrInternalError.WithCause(err)
	}
	return chatmodel.UserMessage{ID: id, Text: text, Parts: parts}, nil
}
