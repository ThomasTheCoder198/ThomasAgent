package ragx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/scopekey"
)

// ToolName is the name of a ragx tool (POST /v1/tools/{name}); it is also the suffix of the token scope.
type ToolName string

const (
	ToolKBSearch        ToolName = "kb_search"
	ToolKBOutline       ToolName = "kb_outline"
	ToolKBReadSection   ToolName = "kb_read_section"
	ToolKBListDocuments ToolName = "kb_list_documents"
	appRagx                      = "ragx"
	opToolPrefix                 = "tool."
	toolsPath                    = "tools"
	fieldInput                   = "input"
)

var jsonNull = []byte("null")

// IsScopeKey is the rule for the input keys that name an org or KB (platform/scopekey): the chat run's input scrubber
// and the manifest checker share it.
func IsScopeKey(key string) bool { return scopekey.Is(key) }

type ToolResult struct {
	Data    json.RawMessage
	TraceID string
}

// CallTool signs the Agent's KB into the token and returns ragx data and trace id.
func (c *Caller) CallTool(ctx context.Context, kbID uuid.UUID, tool ToolName, input json.RawMessage) (ToolResult, error) {
	if kbID == uuid.Nil {
		return ToolResult{}, errors.ErrInternalError.WithCause(errors.ErrToolWithoutKB)
	}
	body, err := stripScopeKeys(input)
	if err != nil {
		return ToolResult{}, err
	}
	start := time.Now()
	cl, err := c.begin(ctx, opToolPrefix+string(tool), apptoken.ToolScope(string(tool)), kbID.String(), c.cfg.ToolTimeout)
	if err != nil {
		return ToolResult{}, err
	}
	defer cl.cancel()
	return c.postTool(cl, tool, body, start)
}

// postTool sends a tool body on an already signed call, then records the outcome in the tool log.
func (c *Caller) postTool(cl call, tool ToolName, body []byte, start time.Time) (ToolResult, error) {
	req, err := http.NewRequestWithContext(cl.ctx, http.MethodPost, c.base.JoinPath(apiPrefix, toolsPath, string(tool)).String(), bytes.NewReader(body))
	if err != nil {
		return ToolResult{}, errors.ErrInternalError.WithCause(fmt.Errorf("build ragx tool request: %w", err))
	}
	req.Header.Set(httpx.HeaderContentType, httpx.MediaTypeJSON)
	markRepeatable(req.Header)
	for _, edit := range cl.editors {
		if err := edit(cl.ctx, req); err != nil {
			return ToolResult{}, errors.ErrInternalError.WithCause(err)
		}
	}
	res, err := c.http.Do(req) //nolint:bodyclose // check and readToolData close the body
	traceID := responseTraceID(res)
	failure := c.check(cl, res, err)
	var data json.RawMessage
	if failure == nil {
		data, failure = c.readToolData(res)
	}
	errorCode := ""
	if failure != nil {
		errorCode = string(errors.CodeOf(failure))
	}
	c.toolLog.Tool(cl.ctx, calllog.ToolCall{App: appRagx, Tool: string(tool), Duration: time.Since(start), ErrorCode: errorCode, RagxTraceID: traceID})
	if failure != nil {
		return ToolResult{TraceID: traceID}, failure
	}
	return ToolResult{Data: data, TraceID: traceID}, nil
}

func responseTraceID(res *http.Response) string {
	if res == nil {
		return ""
	}
	traceID := res.Header.Get(outbound.HeaderRagxTraceID)
	if !outbound.IsRagxTraceID(traceID) {
		return ""
	}
	return traceID
}

func (c *Caller) readToolData(res *http.Response) (json.RawMessage, error) {
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, c.cfg.MaxResponseBytes+1))
	if err != nil {
		return nil, errors.ErrRagxUnavailable.WithCause(fmt.Errorf("read ragx tool response: %w", err))
	}
	if int64(len(raw)) > c.cfg.MaxResponseBytes {
		return nil, errors.ErrRagxUnavailable.WithCause(errors.ErrRagxResponseTooLarge)
	}
	var body dataBody[json.RawMessage]
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, errors.ErrRagxUnavailable.WithCause(fmt.Errorf("decode ragx tool response: %w", err))
	}
	if len(body.Data) == 0 || bytes.Equal(body.Data, jsonNull) { // a null result would crash the run loop's presenter
		return nil, errors.ErrRagxUnavailable.WithCause(errors.ErrRagxResponseNoData)
	}
	return body.Data, nil
}

func stripScopeKeys(input json.RawMessage) ([]byte, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(input, &object); err != nil || object == nil {
		return nil, errors.FieldError(fieldInput, errors.FieldCodeInvalid).WithCause(errors.ErrToolInputNotObject)
	}
	for key := range object {
		if IsScopeKey(key) {
			delete(object, key)
		}
	}
	body, err := json.Marshal(object)
	if err != nil {
		return nil, errors.ErrInternalError.WithCause(err)
	}
	return body, nil
}
