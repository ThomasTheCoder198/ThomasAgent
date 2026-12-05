// Package visitorctx carries the widget visitor a request or a run belongs to. A conversation has exactly one owner, a
// signed-in user or a visitor (conversations check constraint, R2); repositories read the owner from the context, so
// the visitor is never taken from a request body.
package visitorctx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/google/uuid"
)

// hashBytes is how much of the SHA-256 the audit log keeps: enough to tell visitors apart, too little to look one up.
const hashBytes = 8

// Visitor is the owner of a widget conversation.
type Visitor struct {
	ID       string
	WidgetID uuid.UUID
	// SessionID is the page session (token claim `sid`). A conversation is readable on the public routes only by the
	// session that created it. uuid.Nil means no session scope: a worker finishing a run the request already authorized.
	SessionID uuid.UUID
}

type contextKey struct{}

// With returns ctx carrying the visitor.
func With(ctx context.Context, v Visitor) context.Context {
	return context.WithValue(ctx, contextKey{}, v)
}

// From returns the visitor of ctx, if any.
func From(ctx context.Context) (Visitor, bool) {
	v, ok := ctx.Value(contextKey{}).(Visitor)
	return v, ok && v.ID != ""
}

// Hash is the `vidHash` of audit rows (R13): a short SHA-256 prefix, never the visitor id itself.
func Hash(visitorID string) string {
	sum := sha256.Sum256([]byte(visitorID))
	return hex.EncodeToString(sum[:hashBytes])
}
