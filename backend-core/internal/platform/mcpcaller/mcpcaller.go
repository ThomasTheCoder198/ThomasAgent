// Package mcpcaller carries the MCP key a request or a run belongs to. The key is the owner of an MCP conversation, as
// a signed-in user or a widget visitor is of theirs; repositories read the owner from the context, so the key is never
// taken from a request body. The package sits beside visitorctx and leaves it untouched.
package mcpcaller

import (
	"context"

	"github.com/google/uuid"
)

// Caller is the MCP key of the call and the Agent it opens.
type Caller struct {
	KeyID   uuid.UUID
	AgentID uuid.UUID
}

type contextKey struct{}

// With returns ctx carrying the caller.
func With(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, contextKey{}, c)
}

// From returns the caller of ctx; ok is false when ctx has none or its key is empty.
func From(ctx context.Context) (Caller, bool) {
	c, ok := ctx.Value(contextKey{}).(Caller)
	return c, ok && c.KeyID != uuid.Nil
}
