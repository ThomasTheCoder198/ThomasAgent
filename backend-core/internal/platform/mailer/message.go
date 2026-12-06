package mailer

import (
	"context"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer/mailmsg"
)

// Mailer sends one message. Implementations return catalog errors: retryable ones are DEPENDENCY_TIMEOUT, the rest
// INTERNAL_ERROR with a cause from internal/errors.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// Message is the provider-neutral mail; it is an alias so providers in subpackages share the type without importing
// this package (which imports them through the registry).
type Message = mailmsg.Message
