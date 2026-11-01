package client

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// Log vocabulary of the outbound MCP boundary (R17). The line carries the server slug and tool counts only: never a
// header value, a URL path or anything the server returned.
const (
	logMessage    = "mcp call"
	logServer     = "server"
	logOp         = "op"
	logStatus     = "status"
	logToolCount  = "tool_count"
	opListTools   = "tools/list"
	statusOK      = "ok"
	statusFailure = "error"
)

// HeaderSource decrypts a server's auth header for one session; the registry service implements it and never caches.
type HeaderSource interface {
	HeadersFor(ctx context.Context, server mcpmodel.Server) (http.Header, error)
}

// MCPToolClient reaches an org's MCP server for the registry: it builds the endpoint with the server's auth and lists
// its tools in one short session.
type MCPToolClient struct {
	dialer      mcpx.Dialer
	headers     HeaderSource
	listTimeout time.Duration
	log         *slog.Logger
}

// NewMCPToolClient takes the dialer built from the guarded HTTP client. listTimeout bounds the whole session after
// the connect, which the dialer bounds itself.
func NewMCPToolClient(dialer mcpx.Dialer, headers HeaderSource, listTimeout time.Duration, log *slog.Logger) *MCPToolClient {
	return &MCPToolClient{dialer: dialer, headers: headers, listTimeout: listTimeout, log: log}
}

// Endpoint is the dial target of a server. The auth header is read when a request is sent, so a session never holds
// a secret longer than the request that needs it.
func (c *MCPToolClient) Endpoint(server mcpmodel.Server) mcpx.Endpoint {
	return mcpx.Endpoint{
		URL:       server.URL,
		Transport: server.Transport,
		Headers:   func(ctx context.Context) (http.Header, error) { return c.headers.HeadersFor(ctx, server) },
	}
}

// ListTools connects, lists every page and closes the session. The caller holds no database transaction across it.
func (c *MCPToolClient) ListTools(ctx context.Context, server mcpmodel.Server) ([]mcpx.Tool, error) {
	start := time.Now()
	tools, err := c.list(ctx, server)
	c.logCall(ctx, server, len(tools), time.Since(start), err)
	return tools, err
}

func (c *MCPToolClient) list(ctx context.Context, server mcpmodel.Server) ([]mcpx.Tool, error) {
	session, err := c.dialer.Connect(ctx, c.Endpoint(server))
	if err != nil {
		return nil, err
	}
	defer func() { _ = session.Close() }()
	listCtx, cancel := context.WithTimeout(ctx, c.listTimeout)
	defer cancel()
	return session.ListTools(listCtx)
}

func (c *MCPToolClient) logCall(ctx context.Context, server mcpmodel.Server, toolCount int, elapsed time.Duration, err error) {
	if c.log == nil {
		return
	}
	attrs := []any{logServer, server.Slug, logOp, opListTools, logging.FieldDurationMS, elapsed.Milliseconds()}
	if err != nil {
		c.log.WarnContext(ctx, logMessage, append(attrs, logStatus, statusFailure, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	c.log.InfoContext(ctx, logMessage, append(attrs, logStatus, statusOK, logToolCount, toolCount)...)
}
