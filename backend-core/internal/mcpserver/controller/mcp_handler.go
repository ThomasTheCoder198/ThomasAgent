package controller

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// ToolAskAgent is the one tool an Agent's endpoint offers.
	ToolAskAgent = "ask_agent"

	// toolDescriptionSuffix tells the calling model when to use the tool; the Agent's own description comes before it.
	toolDescriptionSuffix = "Answers from the organization's documents and cites its sources as [n]. " +
		"Send the returned conversationId back to continue the same conversation."

	// Outcomes of core_mcp_server_requests_total.
	outcomeOK           = "ok"
	outcomeRefused      = "refused"
	outcomeFailed       = "failed"
	outcomeUnauthorized = "unauthorized"
	outcomeRateLimited  = "rate_limited"

	headerWWWAuthenticate = "WWW-Authenticate"
	headerRetryAfter      = "Retry-After"
	headerAuthorization   = "Authorization"
	schemeBearer          = "Bearer"
	bearerFields          = 2

	propQuestion = "question"

	logAskFinished  = "mcp ask finished"
	logAuthRefused  = "mcp authentication refused"
	logFieldAgentID = "agent_id"
	logFieldKeyID   = "mcp_key_id"
	logFieldOutcome = "outcome"
)

// Metrics counts MCP requests; metrics.Metrics implements it.
type Metrics interface {
	ObserveMCPRequest(outcome string, duration time.Duration)
}

// MCPToolHandlerParams are the collaborators of NewMCPToolHandler.
type MCPToolHandlerParams struct {
	Ask      service.AskService
	Agents   service.AgentReader
	Verifier service.MCPAuthService
	Log      *slog.Logger
	Metrics  Metrics
	// Version is the serverInfo.version every endpoint reports.
	Version string
	// QuestionMaxRunes bounds the question in the tool's input schema (CORE_CHAT_MESSAGE_MAX_RUNES).
	QuestionMaxRunes int
}

type mcpToolHandler struct {
	MCPToolHandlerParams
	inputSchema  *jsonschema.Schema
	outputSchema *jsonschema.Schema
}

type verifiedKey struct{}

// NewMCPToolHandler serves one Agent's MCP endpoint: bearer authentication, then the go-sdk's stateless streamable
// HTTP handler with the single ask_agent tool. The route must set the request's agentId path value (r.SetPathValue)
// before the handler runs.
func NewMCPToolHandler(p MCPToolHandlerParams) http.Handler {
	h := &mcpToolHandler{MCPToolHandlerParams: p}
	var err error
	if h.inputSchema, h.outputSchema, err = askSchemas(p.QuestionMaxRunes); err != nil {
		// The schemas derive from fixed Go types: a failure is a programming error, found at startup.
		panic(fmt.Sprintf("mcp server schemas: %v", err))
	}
	protocol := mcp.NewStreamableHTTPHandler(h.serverFor, &mcp.StreamableHTTPOptions{Stateless: true})
	// The gate has already verified the key; go-sdk's middleware only carries the result into the protocol layer
	// (RequestExtra.TokenInfo), because it answers every error but ErrInvalidToken with a bare 500.
	carried := auth.RequireBearerToken(h.verifiedInfo, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(protocol)
	return h.gate(carried)
}

// askSchemas derives the tool's schemas from the DTOs and adds the question's bounds, which struct tags cannot carry.
func askSchemas(questionMaxRunes int) (input, output *jsonschema.Schema, err error) {
	if input, err = jsonschema.For[dto.AskInput](nil); err != nil {
		return nil, nil, err
	}
	if output, err = jsonschema.For[dto.AskOutput](nil); err != nil {
		return nil, nil, err
	}
	question := input.Properties[propQuestion]
	minRunes, maxRunes := 1, questionMaxRunes
	question.MinLength, question.MaxLength = &minRunes, &maxRunes
	return input, output, nil
}

func (h *mcpToolHandler) verifiedInfo(ctx context.Context, _ string, _ *http.Request) (*auth.TokenInfo, error) {
	if info, ok := ctx.Value(verifiedKey{}).(*auth.TokenInfo); ok {
		return info, nil
	}
	return nil, auth.ErrInvalidToken
}

// gate verifies the bearer key before any protocol work and answers refusals in the shared error format: every key
// problem is the same 401 with WWW-Authenticate, an address over its failure budget is 429 with Retry-After, and a
// failure of the store or limiter is a masked 5xx (fail closed).
func (h *mcpToolHandler) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		secret, ok := bearerSecret(r)
		if !ok {
			h.refuse(w, r, errors.ErrMCPKeyInvalid, start)
			return
		}
		info, err := h.Verifier.Verify(r.Context(), secret, r)
		if err != nil {
			h.refuse(w, r, err, start)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), verifiedKey{}, info)))
	})
}

func bearerSecret(r *http.Request) (string, bool) {
	fields := strings.Fields(r.Header.Get(headerAuthorization))
	if len(fields) != bearerFields || !strings.EqualFold(fields[0], schemeBearer) {
		return "", false
	}
	return fields[1], true
}

func (h *mcpToolHandler) refuse(w http.ResponseWriter, r *http.Request, err error, start time.Time) {
	var refusal error
	outcome := outcomeFailed
	switch appErr := errors.ToAppError(err); {
	case stderrors.Is(err, auth.ErrInvalidToken) || appErr.Code == errors.CodeMCPKeyInvalid:
		w.Header().Set(headerWWWAuthenticate, schemeBearer)
		refusal, outcome = errors.ErrMCPKeyInvalid, outcomeUnauthorized
	case appErr.Code == errors.CodeRateLimited:
		if seconds, ok := appErr.Details[service.RetryAfterSecondsDetail].(int64); ok {
			w.Header().Set(headerRetryAfter, strconv.FormatInt(seconds, 10))
		}
		refusal, outcome = appErr, outcomeRateLimited
	default:
		refusal = appErr // WriteError masks a 5xx as INTERNAL_ERROR and logs the cause once
		if appErr.HTTPStatus() < http.StatusInternalServerError {
			outcome = outcomeRefused
		}
	}
	httpx.WriteError(w, r, refusal)
	duration := time.Since(start)
	h.Metrics.ObserveMCPRequest(outcome, duration)
	h.Log.LogAttrs(r.Context(), slog.LevelInfo, logAuthRefused, slog.String(logFieldOutcome, outcome),
		slog.Int64(logging.FieldDurationMS, duration.Milliseconds()))
}

// serverFor builds the MCP server of the caller's Agent: its name and description are what the client sees.
func (h *mcpToolHandler) serverFor(r *http.Request) *mcp.Server {
	caller, ok := service.CallerFrom(auth.TokenInfoFromContext(r.Context()))
	if !ok {
		return nil
	}
	agent, err := h.Agents.Get(tenant.WithID(r.Context(), caller.TenantID), caller.AgentID)
	if err != nil {
		// Verify found the Agent a moment ago; a nil server makes go-sdk refuse the request.
		h.Log.WarnContext(r.Context(), "mcp agent unreadable", logFieldAgentID, caller.AgentID.String(), logging.FieldErrorCode, errors.CodeOf(err))
		return nil
	}
	server := mcp.NewServer(&mcp.Implementation{Name: agent.Name, Version: h.Version}, &mcp.ServerOptions{Instructions: agent.Description})
	description := agent.Name
	if agent.Description != "" {
		description += ": " + agent.Description
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:         ToolAskAgent,
		Description:  strings.TrimRight(description, ".") + ". " + toolDescriptionSuffix,
		InputSchema:  h.inputSchema,
		OutputSchema: h.outputSchema,
	}, h.askAgent)
	return server
}

// askAgent is the tool handler. The output type is `any` so that a failed call carries no structured content: the
// SDK would otherwise validate an empty AskOutput against the output schema.
func (h *mcpToolHandler) askAgent(ctx context.Context, req *mcp.CallToolRequest, in dto.AskInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	requestID := requestid.FromContext(ctx)
	var info *auth.TokenInfo
	if req.Extra != nil {
		info = req.Extra.TokenInfo
	}
	caller, ok := service.CallerFrom(info)
	if !ok {
		return h.toolError(ctx, caller, in.Lang, requestID, errors.ErrInternalError, start), nil, nil
	}
	out, err := h.Ask.Ask(ctx, caller, in, h.progressSender(ctx, req))
	if err != nil {
		return h.toolError(ctx, caller, in.Lang, requestID, err, start), nil, nil
	}
	h.finish(ctx, caller, outcomeOK, start)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: service.FormatText(out, in.Lang)}}}, out, nil
}

// toolError is a domain failure as the MCP spec wants it: an isError result with the catalog code and the request id,
// never a JSON-RPC error and never a cause.
func (h *mcpToolHandler) toolError(ctx context.Context, caller service.Caller, lang, requestID string, err error, start time.Time) *mcp.CallToolResult {
	outcome := outcomeRefused
	if errors.ToAppError(err).HTTPStatus() >= http.StatusInternalServerError {
		outcome = outcomeFailed
	}
	h.finish(ctx, caller, outcome, start, logging.FieldErrorCode, errors.CodeOf(err))
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: service.FormatToolError(err, lang, requestID)}}}
}

// finish writes the call's boundary log and metric. The question and the answer appear in neither.
func (h *mcpToolHandler) finish(ctx context.Context, caller service.Caller, outcome string, start time.Time, extra ...any) {
	duration := time.Since(start)
	h.Metrics.ObserveMCPRequest(outcome, duration)
	attrs := append([]any{
		logFieldAgentID, uuidString(caller.AgentID), logFieldKeyID, uuidString(caller.KeyID),
		logFieldOutcome, outcome, logging.FieldDurationMS, duration.Milliseconds(),
	}, extra...)
	h.Log.InfoContext(ctx, logAskFinished, attrs...)
}

func uuidString(id uuid.UUID) string { return id.String() }

// progressSender sends notifications/progress when the client asked for them with a progress token; otherwise it
// sends nothing. The counter only goes up, as the protocol wants.
func (h *mcpToolHandler) progressSender(ctx context.Context, req *mcp.CallToolRequest) func(string) {
	token := req.Params.GetProgressToken()
	if token == nil || req.Session == nil {
		return func(string) {}
	}
	var step float64
	return func(message string) {
		step++
		// A client that went away or ignores progress must not fail the run; the run follows ctx for that.
		_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: step, Message: message})
	}
}
