package client

import (
	"context"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// ToolLister lists the tools of a Composio MCP endpoint through the shared MCP dialer, so the connection gets the same
// guard, same-origin rule and metrics (`target="mcp"`) as every MCP call. It holds no key: the endpoint carries it.
type ToolLister struct{ dialer mcpx.Dialer }

func NewToolLister(dialer mcpx.Dialer) *ToolLister { return &ToolLister{dialer: dialer} }

// ListTools connects, lists every page and closes the session before returning.
func (l *ToolLister) ListTools(ctx context.Context, endpoint mcpx.Endpoint) ([]mcpx.Tool, error) {
	session, err := l.dialer.Connect(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	tools, listErr := session.ListTools(ctx)
	_ = session.Close() // the list is what the caller asked for; a close failure changes nothing about it
	return tools, listErr
}
