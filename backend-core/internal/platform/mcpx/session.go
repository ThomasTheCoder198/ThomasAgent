package mcpx

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

type session struct {
	sdk           *mcp.ClientSession
	cfg           config.MCPConfig
	cancel        context.CancelFunc
	streamFailure *failureState
}

func (s *session) ListTools(ctx context.Context) ([]Tool, error) {
	ctx, state := operationContext(ctx)
	var tools []Tool
	cursor := ""
	for range s.cfg.ListMaxPages {
		page, err := s.sdk.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, s.operationError(err, false, state)
		}
		for _, tool := range page.Tools {
			converted, err := convertTool(tool)
			if err != nil {
				return nil, err
			}
			tools = append(tools, converted)
		}
		cursor = page.NextCursor
		if cursor == "" {
			return tools, nil
		}
	}
	return nil, errors.ErrMCPResponseInvalid.WithDetails(map[string]any{reasonKey: "too_many_pages"})
}

func convertTool(tool *mcp.Tool) (Tool, error) {
	schema, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return Tool{}, errors.ErrMCPResponseInvalid
	}
	converted := Tool{Name: tool.Name, Description: tool.Description, InputSchema: schema}
	if a := tool.Annotations; a != nil {
		converted.Annotations = &ToolAnnotations{ReadOnlyHint: &a.ReadOnlyHint, DestructiveHint: a.DestructiveHint, IdempotentHint: &a.IdempotentHint, OpenWorldHint: a.OpenWorldHint}
	}
	return converted, nil
}

func (s *session) CallTool(ctx context.Context, name string, input json.RawMessage, opts ...CallOption) (CallResult, error) {
	var options callOptions
	for _, opt := range opts {
		opt(&options)
	}
	if !options.capSet {
		return CallResult{}, errors.ErrValidationFailed
	}
	raw := bytes.TrimSpace(input)
	if !json.Valid(raw) || len(raw) == 0 || raw[0] != '{' {
		return CallResult{}, errors.ErrValidationFailed
	}
	callCtx, cancel := context.WithTimeout(ctx, s.cfg.ToolTimeout)
	defer cancel()
	callCtx, state := operationContext(callCtx)
	result, err := s.sdk.CallTool(callCtx, &mcp.CallToolParams{Name: name, Arguments: input})
	if err != nil {
		return CallResult{}, s.operationError(err, true, state)
	}
	converted := ConvertResult(result, options.maxOutputChars)
	if converted.IsError {
		return converted, errors.ErrMCPToolFailed.WithDetails(map[string]any{"toolMessage": converted.ToolMessage})
	}
	return converted, nil
}

func (s *session) operationError(err error, toolCall bool, state *failureState) error {
	if failure := state.failure(); failure != nil {
		return failure
	}
	if failure := s.streamFailure.failure(); failure != nil {
		return failure
	}
	return mapError(err, toolCall)
}

func (s *session) Close() error { defer s.cancel(); return mapError(s.sdk.Close(), false) }

func mapError(err error, toolCall bool) error {
	if err == nil {
		return nil
	}
	for _, known := range []errors.NamedError{errors.ErrMCPDestinationRejected, errors.ErrMCPResponseInvalid, errors.ErrMCPAuthRequired, errors.ErrMCPUnavailable} {
		if stderrors.Is(err, known) {
			var app *errors.AppError
			if stderrors.As(err, &app) {
				return app
			}
			return known
		}
	}
	var rpc *jsonrpc.Error
	if toolCall && stderrors.As(err, &rpc) {
		return errors.ErrMCPToolFailed.WithDetails(map[string]any{"rpcCode": rpc.Code})
	}
	// SDK errors can include URLs and response bodies; do not attach them as causes.
	return errors.ErrMCPUnavailable
}
