package mailer

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// Mailer sends one message. Implementations return catalog errors: retryable ones are DEPENDENCY_TIMEOUT, the rest
// INTERNAL_ERROR with a cause from internal/errors.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// Message is one plain-text plus HTML mail to a single recipient. Neither version may load anything from the web.
type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string
}

const (
	boundaryBytes    = 12
	messageIDBytes   = 12
	headerLineBreaks = "\r\n"
	dateFormat       = time.RFC1123Z
	utf8Charset      = "utf-8"
	qpEncoding       = "quoted-printable"
)

// validate refuses what would let a value smuggle in another header or recipient.
func (m Message) validate() error {
	if m.To == "" || m.Subject == "" || (m.Text == "" && m.HTML == "") || strings.ContainsAny(m.To+m.Subject, headerLineBreaks) {
		return errors.ErrInternalError.WithCause(errors.ErrMailMessageInvalid)
	}
	if _, err := mail.ParseAddress(m.To); err != nil {
		return errors.ErrInternalError.WithCause(errors.ErrMailMessageInvalid)
	}
	return nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// render builds an RFC 5322 multipart/alternative body (text first, HTML last, so clients prefer the richer one).
func render(from, to *mail.Address, m Message, now time.Time) ([]byte, error) {
	boundary, err := randomHex(boundaryBytes)
	if err != nil {
		return nil, err
	}
	idLocal, err := randomHex(messageIDBytes)
	if err != nil {
		return nil, err
	}
	domain := from.Address[strings.LastIndex(from.Address, "@")+1:]
	var b bytes.Buffer
	header := func(name, value string) { b.WriteString(name + ": " + value + headerLineBreaks) }
	header("From", from.String())
	header("To", to.String())
	header("Subject", mime.QEncoding.Encode(utf8Charset, m.Subject))
	header("Date", now.UTC().Format(dateFormat))
	header("Message-ID", "<"+idLocal+"@"+domain+">")
	header("MIME-Version", "1.0")
	header("Content-Type", `multipart/alternative; boundary="`+boundary+`"`)
	b.WriteString(headerLineBreaks)
	for _, part := range []struct{ contentType, body string }{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		if part.body == "" {
			continue
		}
		b.WriteString("--" + boundary + headerLineBreaks)
		b.WriteString("Content-Type: " + part.contentType + "; charset=" + utf8Charset + headerLineBreaks)
		b.WriteString("Content-Transfer-Encoding: " + qpEncoding + headerLineBreaks + headerLineBreaks)
		w := quotedprintable.NewWriter(&b)
		if _, err := w.Write([]byte(part.body)); err != nil {
			return nil, fmt.Errorf("encode body: %w", err)
		}
		if err := w.Close(); err != nil {
			return nil, fmt.Errorf("encode body: %w", err)
		}
		b.WriteString(headerLineBreaks)
	}
	b.WriteString("--" + boundary + "--" + headerLineBreaks)
	return b.Bytes(), nil
}
