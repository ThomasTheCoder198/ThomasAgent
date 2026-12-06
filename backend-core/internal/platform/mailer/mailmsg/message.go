// Package mailmsg holds the provider-neutral email message. It is a leaf package so both the mailer package (which
// registers providers) and every provider subpackage can share one Message type without an import cycle.
package mailmsg

import (
	"net/mail"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// Message is one plain-text plus HTML mail to a single recipient. Neither version may load anything from the web.
type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string
}

const headerLineBreaks = "\r\n"

// Validate refuses what would let a value smuggle in another header or recipient.
func (m Message) Validate() error {
	if m.To == "" || m.Subject == "" || (m.Text == "" && m.HTML == "") || strings.ContainsAny(m.To+m.Subject, headerLineBreaks) {
		return errors.ErrInternalError.WithCause(errors.ErrMailMessageInvalid)
	}
	if _, err := mail.ParseAddress(m.To); err != nil {
		return errors.ErrInternalError.WithCause(errors.ErrMailMessageInvalid)
	}
	return nil
}
