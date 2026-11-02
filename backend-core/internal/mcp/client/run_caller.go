package client

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

const (
	logTool = "tool"
	// metricLabel is the one label pair every MCP tool call gets in the metrics: server slugs and tool names are
	// chosen by orgs, so they stay in the log line only (R21).
	metricLabel = "mcp"
	// logStatusFailed is the line when a run could not store a server's health: the tool's own failure still reaches the model.
	logStatusFailed = "mcp status write failed"
)

// ServerReader reads one server row of the run's org; the registry service satisfies it.
type ServerReader interface {
	Get(ctx context.Context, id uuid.UUID) (mcpmodel.Server, error)
}

// StatusMarker stores the health a run found a server in (R8); the registry service satisfies it.
type StatusMarker interface {
	MarkUnreachable(ctx context.Context, serverID uuid.UUID, code string) error
}

// ToolLogger writes the tool.call line and counts the call in the metrics; calllog.Logger satisfies it.
type ToolLogger interface {
	Tool(ctx context.Context, call calllog.ToolCall)
}

// RunCallerFactory makes the MCP caller of one chat run (R7). maxOutputChars is ChatConfig.ToolOutputMaxChars: the
// run passes it so MCP output is capped like every other tool's.
type RunCallerFactory struct {
	dialer         mcpx.Dialer
	servers        ServerReader
	headers        HeaderSource
	marker         StatusMarker
	maxOutputChars int
	toolLog        ToolLogger
	log            *slog.Logger
}

func NewRunCallerFactory(dialer mcpx.Dialer, servers ServerReader, headers HeaderSource, marker StatusMarker, maxOutputChars int, toolLog ToolLogger, log *slog.Logger) *RunCallerFactory {
	return &RunCallerFactory{dialer: dialer, servers: servers, headers: headers, marker: marker, maxOutputChars: maxOutputChars, toolLog: toolLog, log: log}
}

// NewRunCaller returns the caller of one run. runCtx is the run's own context: a session is dialled with it, not with
// the context of the call that happened to open it, because the transport keeps the dial context for the session's
// whole life and a tool batch's context ends when the batch does.
func (f *RunCallerFactory) NewRunCaller(runCtx context.Context) *RunCaller {
	return &RunCaller{f: f, runCtx: runCtx, entries: map[uuid.UUID]*sessionEntry{}, dropped: map[uuid.UUID]error{}, marked: map[uuid.UUID]bool{}}
}

// sessionEntry is one server's session. ready closes when the single dial is over; session or err is set by then.
type sessionEntry struct {
	ready   chan struct{}
	session mcpx.Session
	err     error
}

// RunCaller opens one session per server, lazily, and shares it between the run's concurrent calls.
type RunCaller struct {
	f      *RunCallerFactory
	runCtx context.Context

	mu      sync.Mutex
	entries map[uuid.UUID]*sessionEntry
	// dropped is the failure that took a server out of this run (R8): every later call to it gets the same error at once.
	dropped map[uuid.UUID]error
	// marked is the servers whose health this run already wrote.
	marked map[uuid.UUID]bool
	closed bool
}

// Call runs one tool on the tool's server. A server that cannot be reached or refuses the credentials is remembered for
// the rest of the run (R8): its next calls answer with the same error without dialling, and its health is written once.
// A tool that only reports isError, a bad response or a Stop leaves the server in the run.
func (c *RunCaller) Call(ctx context.Context, tool appmodel.OfferedExternalTool, input json.RawMessage) (mcpx.CallResult, error) {
	start := time.Now()
	result, err := c.call(ctx, tool, input)
	err = settle(ctx, err)
	c.dropIfDown(ctx, tool, err)
	c.record(ctx, tool, time.Since(start), err)
	return result, err
}

func (c *RunCaller) call(ctx context.Context, tool appmodel.OfferedExternalTool, input json.RawMessage) (mcpx.CallResult, error) {
	session, err := c.session(ctx, tool.ServerID)
	if err != nil {
		return mcpx.CallResult{}, err
	}
	return session.CallTool(ctx, tool.Name, input, mcpx.WithMaxOutputChars(c.f.maxOutputChars))
}

// settle keeps a Stop recognisable and turns a deadline into the server's unavailability: a bare deadline error would
// surface as INTERNAL_ERROR. A named MCP failure wins over a cancelled cause it carries: the guard reports a connect that
// timed out as MCP_UNAVAILABLE caused by the cancelled connect context, and that is the server's failure, not a Stop.
func settle(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil && stderrors.Is(ctx.Err(), context.Canceled):
		return context.Canceled
	case stderrors.Is(err, errors.ErrMCPAuthRequired):
		return errors.ErrMCPAuthRequired // bare: the cause may be a cancelled context that the chat would read as a Stop
	case stderrors.Is(err, errors.ErrMCPUnavailable):
		return errors.ErrMCPUnavailable
	case stderrors.Is(err, context.Canceled):
		return context.Canceled
	case stderrors.Is(err, context.DeadlineExceeded):
		return errors.ErrMCPUnavailable
	default:
		return err
	}
}

// session returns the server's session, dialling it once: concurrent first calls wait for the one dial.
func (c *RunCaller) session(ctx context.Context, serverID uuid.UUID) (mcpx.Session, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.ErrMCPUnavailable
	}
	if err, down := c.dropped[serverID]; down {
		c.mu.Unlock()
		return nil, err
	}
	entry, dialing := c.entries[serverID]
	if !dialing {
		entry = &sessionEntry{ready: make(chan struct{})}
		c.entries[serverID] = entry
	}
	c.mu.Unlock()
	if dialing {
		select {
		case <-entry.ready:
			return entry.session, entry.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	entry.session, entry.err = c.dial(serverID)
	c.mu.Lock()
	switch {
	case entry.err != nil:
		delete(c.entries, serverID)
		if dropsServer(entry.err) {
			c.dropped[serverID] = entry.err // set under the same lock, so a call arriving next never dials again
		}
	case c.closed:
		_ = entry.session.Close() // Close ran while this dial was in flight: nobody will close it later
		entry.session, entry.err = nil, errors.ErrMCPUnavailable
	}
	c.mu.Unlock()
	close(entry.ready)
	return entry.session, entry.err
}

// dropIfDown remembers a server the run cannot use any more and writes its health, once. Only the codes R8 names drop a
// server; a Stop is the run's own end, and the status write must not turn a tool's failure into another one.
func (c *RunCaller) dropIfDown(ctx context.Context, tool appmodel.OfferedExternalTool, err error) {
	if err == nil || !dropsServer(err) {
		return
	}
	c.mu.Lock()
	// A closed caller refuses with MCP_UNAVAILABLE on its own account: that says nothing about the server.
	already := c.closed || c.marked[tool.ServerID]
	if _, kept := c.dropped[tool.ServerID]; !kept && !c.closed {
		c.dropped[tool.ServerID] = err
	}
	c.marked[tool.ServerID] = true
	c.mu.Unlock()
	if already || c.f.marker == nil {
		return
	}
	if markErr := c.f.marker.MarkUnreachable(ctx, tool.ServerID, toolErrorCode(err)); markErr != nil && c.f.log != nil {
		c.f.log.WarnContext(ctx, logStatusFailed, logServer, tool.ServerSlug, logging.FieldErrorCode, toolErrorCode(markErr))
	}
}

// dropsServer is R8: a server that cannot be reached (connect or initialize failure, 5xx, timeout) or refuses the
// credentials (401, 403).
func dropsServer(err error) bool {
	return stderrors.Is(err, errors.ErrMCPUnavailable) || stderrors.Is(err, errors.ErrMCPAuthRequired)
}

// dial reads the server row again, so a session always uses what is stored now (a renamed header, a rotated secret, a
// delete), and connects with the run's context.
func (c *RunCaller) dial(serverID uuid.UUID) (mcpx.Session, error) {
	server, err := c.f.servers.Get(c.runCtx, serverID)
	if err != nil {
		return nil, err
	}
	endpoint := mcpx.Endpoint{
		URL:       server.URL,
		Transport: server.Transport,
		Headers:   func(ctx context.Context) (http.Header, error) { return c.f.headers.HeadersFor(ctx, server) },
	}
	return c.f.dialer.Connect(c.runCtx, endpoint)
}

// Close ends every session the run opened and refuses further calls. It is safe to call twice.
func (c *RunCaller) Close(context.Context) error {
	c.mu.Lock()
	c.closed = true
	var sessions []mcpx.Session
	for id, entry := range c.entries {
		select {
		case <-entry.ready:
			if entry.session != nil {
				sessions = append(sessions, entry.session)
			}
			delete(c.entries, id)
		default: // still dialling: session() closes it when the dial returns
		}
	}
	c.mu.Unlock()
	var first error
	for _, session := range sessions {
		if err := session.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// record writes the boundary lines of one call: `mcp call` with the server slug, tool, status and duration, and the
// tool.call line the metrics count. Neither carries a header, the URL, the input or the output (R17).
func (c *RunCaller) record(ctx context.Context, tool appmodel.OfferedExternalTool, elapsed time.Duration, err error) {
	code := ""
	if err != nil {
		code = toolErrorCode(err)
	}
	if c.f.log != nil {
		attrs := []any{logServer, tool.ServerSlug, logTool, tool.Name, logging.FieldDurationMS, elapsed.Milliseconds()}
		if err != nil {
			c.f.log.WarnContext(ctx, logMessage, append(attrs, logStatus, statusFailure, logging.FieldErrorCode, code)...)
		} else {
			c.f.log.InfoContext(ctx, logMessage, append(attrs, logStatus, statusOK)...)
		}
	}
	if c.f.toolLog != nil {
		c.f.toolLog.Tool(ctx, calllog.ToolCall{App: tool.ServerSlug, Tool: tool.Name, Duration: elapsed, ErrorCode: code, MetricLabel: metricLabel})
	}
}

func toolErrorCode(err error) string {
	if stderrors.Is(err, context.Canceled) {
		return "CANCELLED"
	}
	return string(errors.CodeOf(err))
}
