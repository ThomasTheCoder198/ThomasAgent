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

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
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
	// metricLabelComposio is the same for the Composio meta tools (R17).
	metricLabelComposio = "composio"
	// logStatusFailed is the line when a run could not store a server's health: the tool's own failure still reaches the model.
	logStatusFailed = "mcp status write failed"
	// logConnectRefused is the line when a Composio connect link was refused (R13): host and field name only, never the link.
	logConnectRefused = "composio connect link refused"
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

// ComposioSessions resolves the org's Composio MCP endpoint for a run (R12). Composio has no server row: the endpoint is
// the session the Composio service keeps for the org, and a dead one is replaced there. The composio service satisfies it.
type ComposioSessions interface {
	// OpenEndpoint returns the endpoint and a reference to the session behind it.
	OpenEndpoint(ctx context.Context) (mcpx.Endpoint, string, error)
	// RenewEndpoint replaces the session named by staleRef (unless a concurrent run already did) and returns the new one.
	RenewEndpoint(ctx context.Context, staleRef string) (mcpx.Endpoint, string, error)
	// RecordFailure stores why the run could not use Composio, for the Tools page (R8).
	RecordFailure(ctx context.Context, cause error)
}

// ConnectRewriter moves the connect link of a COMPOSIO_MANAGE_CONNECTIONS result out of the model's reach (R13). The
// composio service implements it next to ComposioSessions; a failure is the tool's own failure, not a dead source.
type ConnectRewriter interface {
	RewriteConnect(result mcpx.CallResult) (mcpx.CallResult, error)
}

// TokenRenewer refreshes an OAuth server's access token on demand; the OAuth service satisfies it.
type TokenRenewer interface {
	RenewAccessToken(ctx context.Context, server mcpmodel.Server) error
}

// FactoryOption adds an optional collaborator to the factory.
type FactoryOption func(*RunCallerFactory)

// WithComposio lets the run caller serve the org's Composio tools. Without it a Composio tool answers COMPOSIO_UNAVAILABLE.
func WithComposio(sessions ComposioSessions) FactoryOption {
	return func(f *RunCallerFactory) { f.composio = sessions }
}

// WithOAuthRenewal lets a run answer a 401 at connect with one token refresh and one more connect (R10). Without it a
// 401 is MCP_AUTH_REQUIRED at once.
func WithOAuthRenewal(renewer TokenRenewer) FactoryOption {
	return func(f *RunCallerFactory) { f.renewer = renewer }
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
	composio       ComposioSessions
	renewer        TokenRenewer
}

func NewRunCallerFactory(dialer mcpx.Dialer, servers ServerReader, headers HeaderSource, marker StatusMarker, maxOutputChars int, toolLog ToolLogger, log *slog.Logger, opts ...FactoryOption) *RunCallerFactory {
	f := &RunCallerFactory{dialer: dialer, servers: servers, headers: headers, marker: marker, maxOutputChars: maxOutputChars, toolLog: toolLog, log: log}
	for _, opt := range opts {
		opt(f)
	}
	return f
}

// NewRunCaller returns the caller of one run. runCtx is the run's own context: a session is dialled with it, not with
// the context of the call that happened to open it, because the transport keeps the dial context for the session's
// whole life and a tool batch's context ends when the batch does.
func (f *RunCallerFactory) NewRunCaller(runCtx context.Context) *RunCaller {
	return &RunCaller{f: f, runCtx: runCtx, entries: map[uuid.UUID]*sessionEntry{}, dropped: map[uuid.UUID]error{}, marked: map[uuid.UUID]bool{}}
}

// sessionEntry is one server's session. ready closes when the single dial is over; session or err is set by then. ref
// names the Composio session behind the connection and renewRef the dead one this dial replaces (both empty for MCP).
type sessionEntry struct {
	ready    chan struct{}
	session  mcpx.Session
	err      error
	ref      string
	renewRef string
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
	result, err = c.rewriteConnect(tool, result, err)
	err = settle(ctx, err)
	if tool.Kind == appmodel.SourceKindComposio {
		err = composioError(err)
	}
	c.dropIfDown(ctx, tool, err)
	c.record(ctx, tool, time.Since(start), err)
	return result, err
}

// rewriteConnect applies R13 to the connect tool's successful result. Without a rewriter the result is withheld: a live
// link must never reach the model unrewritten.
func (c *RunCaller) rewriteConnect(tool appmodel.OfferedExternalTool, result mcpx.CallResult, err error) (mcpx.CallResult, error) {
	if err != nil || tool.Kind != appmodel.SourceKindComposio || tool.Name != composiomodel.ToolManageConnection {
		return result, err
	}
	rewriter, ok := c.f.composio.(ConnectRewriter)
	if !ok {
		return mcpx.CallResult{}, errors.ErrMCPToolFailed
	}
	rewritten, rewriteErr := rewriter.RewriteConnect(result)
	if rewriteErr != nil {
		var app *errors.AppError
		if stderrors.As(rewriteErr, &app) {
			c.f.log.WarnContext(c.runCtx, logConnectRefused, composiomodel.DetailHost, app.Details[composiomodel.DetailHost], composiomodel.DetailField, app.Details[composiomodel.DetailField])
		}
	}
	return rewritten, rewriteErr
}

func (c *RunCaller) call(ctx context.Context, tool appmodel.OfferedExternalTool, input json.RawMessage) (mcpx.CallResult, error) {
	entry, err := c.session(ctx, tool, "")
	if err != nil {
		return mcpx.CallResult{}, err
	}
	result, err := entry.session.CallTool(ctx, tool.Name, input, mcpx.WithMaxOutputChars(c.f.maxOutputChars))
	if tool.Kind != appmodel.SourceKindComposio || !mcpx.IsSessionGone(err) {
		return result, err
	}
	// R12: the stored Composio session died under the run. Replace it once and send the call again; a second dead
	// answer is the source being unavailable.
	if entry, err = c.replace(ctx, tool, entry); err != nil {
		return mcpx.CallResult{}, err
	}
	return entry.session.CallTool(ctx, tool.Name, input, mcpx.WithMaxOutputChars(c.f.maxOutputChars))
}

// replace drops the dead connection of a Composio tool and dials the replacement session. Only the caller whose entry
// is still the current one closes it and renews; a concurrent caller that lost the race joins the replacement.
func (c *RunCaller) replace(ctx context.Context, tool appmodel.OfferedExternalTool, dead *sessionEntry) (*sessionEntry, error) {
	c.mu.Lock()
	stale := c.entries[tool.ServerID] == dead
	if stale {
		delete(c.entries, tool.ServerID)
	}
	c.mu.Unlock()
	if stale {
		_ = dead.session.Close()
	}
	return c.session(ctx, tool, dead.ref)
}

// composioError names a failure of a Composio tool in Composio's codes (R8): the MCP endpoint refusing the key is
// COMPOSIO_REJECTED, an unreachable one COMPOSIO_UNAVAILABLE, and an org that lost its key mid-run is unavailable to the run.
func composioError(err error) error {
	if stderrors.Is(err, errors.ErrComposioNotConfigured) {
		return errors.ErrComposioUnavailable
	}
	return composiomodel.FromMCP(err)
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

// session returns the server's connection, dialling it once: concurrent first calls wait for the one dial. renewRef is
// the dead Composio session a replacement dial supersedes; only the call that creates the entry uses it.
func (c *RunCaller) session(ctx context.Context, tool appmodel.OfferedExternalTool, renewRef string) (*sessionEntry, error) {
	serverID := tool.ServerID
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
		entry = &sessionEntry{ready: make(chan struct{}), renewRef: renewRef}
		c.entries[serverID] = entry
	}
	c.mu.Unlock()
	if dialing {
		select {
		case <-entry.ready:
			return entry, entry.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	entry.session, entry.err = c.dial(tool, entry)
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
	return entry, entry.err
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
	if already {
		return
	}
	c.markHealth(ctx, tool, err)
}

// markHealth writes why the source is down: the Composio connection's status, or the MCP server row's.
func (c *RunCaller) markHealth(ctx context.Context, tool appmodel.OfferedExternalTool, err error) {
	if tool.Kind == appmodel.SourceKindComposio {
		if c.f.composio != nil {
			c.f.composio.RecordFailure(ctx, err)
		}
		return
	}
	if c.f.marker == nil {
		return
	}
	if markErr := c.f.marker.MarkUnreachable(ctx, tool.ServerID, toolErrorCode(err)); markErr != nil && c.f.log != nil {
		c.f.log.WarnContext(ctx, logStatusFailed, logServer, tool.ServerSlug, logging.FieldErrorCode, toolErrorCode(markErr))
	}
}

// dropsServer is R8: a server that cannot be reached (connect or initialize failure, 5xx, timeout) or refuses the
// credentials (401, 403).
func dropsServer(err error) bool {
	return stderrors.Is(err, errors.ErrMCPUnavailable) || stderrors.Is(err, errors.ErrMCPAuthRequired) ||
		stderrors.Is(err, errors.ErrComposioUnavailable) || stderrors.Is(err, errors.ErrComposioRejected)
}

// dial connects a tool's source with the run's context: the org's Composio session, or an MCP server whose row is read
// again, so a session always uses what is stored now (a renamed header, a rotated secret, a delete).
func (c *RunCaller) dial(tool appmodel.OfferedExternalTool, entry *sessionEntry) (mcpx.Session, error) {
	if tool.Kind == appmodel.SourceKindComposio {
		return c.dialComposio(entry)
	}
	return c.dialServer(tool.ServerID)
}

// dialComposio opens the org's Composio session (or, for a replacement dial, renews the dead one) and connects. A 404 or
// 410 at connect means the stored session is dead: it is renewed once and the connect retried (R12).
func (c *RunCaller) dialComposio(entry *sessionEntry) (mcpx.Session, error) {
	if c.f.composio == nil {
		return nil, errors.ErrComposioUnavailable
	}
	var endpoint mcpx.Endpoint
	var err error
	if entry.renewRef != "" {
		endpoint, entry.ref, err = c.f.composio.RenewEndpoint(c.runCtx, entry.renewRef)
	} else {
		endpoint, entry.ref, err = c.f.composio.OpenEndpoint(c.runCtx)
	}
	if err != nil {
		return nil, err
	}
	session, err := c.f.dialer.Connect(c.runCtx, endpoint)
	if err == nil || !mcpx.IsSessionGone(err) || entry.renewRef != "" {
		return session, err
	}
	if endpoint, entry.ref, err = c.f.composio.RenewEndpoint(c.runCtx, entry.ref); err != nil {
		return nil, err
	}
	return c.f.dialer.Connect(c.runCtx, endpoint)
}

func (c *RunCaller) dialServer(serverID uuid.UUID) (mcpx.Session, error) {
	server, err := c.f.servers.Get(c.runCtx, serverID)
	if err != nil {
		return nil, err
	}
	endpoint := mcpx.Endpoint{
		URL:       server.URL,
		Transport: server.Transport,
		Headers:   func(ctx context.Context) (http.Header, error) { return c.f.headers.HeadersFor(ctx, server) },
	}
	session, err := c.f.dialer.Connect(c.runCtx, endpoint)
	if err == nil || !stderrors.Is(err, errors.ErrMCPAuthRequired) || server.AuthKind != mcpmodel.AuthOAuth || c.f.renewer == nil {
		return session, err
	}
	// R10: the bearer was refused at connect, so it may have been revoked or expired early. Refresh it once and connect
	// again; a second refusal, or a refused refresh, is the server needing authorization. Only the connect is retried:
	// a tools/call that already went out may have had side effects.
	if err := c.f.renewer.RenewAccessToken(c.runCtx, server); err != nil {
		return nil, err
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
		label := metricLabel
		if tool.Kind == appmodel.SourceKindComposio {
			label = metricLabelComposio
		}
		c.f.toolLog.Tool(ctx, calllog.ToolCall{App: tool.ServerSlug, Tool: tool.Name, Duration: elapsed, ErrorCode: code, MetricLabel: label})
	}
}

func toolErrorCode(err error) string {
	if stderrors.Is(err, context.Canceled) {
		return "CANCELLED"
	}
	return string(errors.CodeOf(err))
}
