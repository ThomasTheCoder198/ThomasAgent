package smtp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	stderrors "errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer/mailmsg"
)

const (
	extStartTLS      = "STARTTLS"
	extAuth          = "AUTH"
	boundaryBytes    = 12
	messageIDBytes   = 12
	headerLineBreaks = "\r\n"
	dateFormat       = time.RFC1123Z
	utf8Charset      = "utf-8"
	qpEncoding       = "quoted-printable"
	// smtpClientErrorFloor..smtpServerErrorFloor classify a reply: 400-499 is final for the job, 500-599 retried.
	smtpClientErrorFloor = 400
	smtpServerErrorFloor = 500
	smtpErrorCeiling     = 600
)

// Option adjusts an SMTPMailer; tests use it to trust their own certificate.
type Option func(*SMTPMailer)

// WithTLSConfig replaces the base TLS settings (RootCAs in tests). ServerName and MinVersion are still set by the mailer.
func WithTLSConfig(c *tls.Config) Option { return func(m *SMTPMailer) { m.tlsConfig = c.Clone() } }

// SMTPMailer delivers over SMTP with mandatory STARTTLS: the only exception is a host the owner lists in
// CORE_SMTP_DEV_PLAINTEXT_HOSTS. It never falls back to plaintext on its own.
type SMTPMailer struct {
	cfg       config.MailConfig
	from      *mail.Address
	tlsConfig *tls.Config
	now       func() time.Time
}

// Configured reports whether the owner supplied what SMTP delivery needs: a host and a sender. It lives here, not in
// config, because other providers are configured by other keys.
func Configured(cfg config.MailConfig) bool { return cfg.Host != "" && cfg.From != "" }

// NewSMTPMailer validates the sender once; a bad CORE_SMTP_FROM fails at startup, not on the first invitation.
func NewSMTPMailer(cfg config.MailConfig, opts ...Option) (*SMTPMailer, error) {
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("CORE_SMTP_FROM: %w", errors.ErrMailMessageInvalid)
	}
	m := &SMTPMailer{cfg: cfg, from: from, tlsConfig: &tls.Config{MinVersion: tls.VersionTLS12}, now: time.Now}
	for _, opt := range opts {
		opt(m)
	}
	return m, nil
}

func (m *SMTPMailer) plaintextAllowed() bool {
	return slices.Contains(m.cfg.DevPlaintextHosts, m.cfg.Host)
}

// Send delivers one message. Errors never carry the address, the subject or the body.
func (m *SMTPMailer) Send(ctx context.Context, msg mailmsg.Message) error {
	to, err := mail.ParseAddress(msg.To)
	if err != nil {
		return errors.ErrInternalError.WithCause(errors.ErrMailMessageInvalid)
	}
	body, err := renderMIME(m.from, to, msg, m.now())
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	return classify(m.deliver(ctx, to.Address, body))
}

func (m *SMTPMailer) deliver(ctx context.Context, rcpt string, body []byte) error {
	deadline := m.now().Add(m.cfg.Timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	dialer := net.Dialer{Deadline: deadline}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port)))
	if err != nil {
		return err
	}
	// One deadline covers the whole conversation, so a server that stalls mid-DATA cannot hold the worker.
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return err
	}
	client, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = client.Close() }()
	if err := m.secure(client); err != nil {
		return err
	}
	if err := m.authenticate(client); err != nil {
		return err
	}
	return transmit(client, m.from.Address, rcpt, body)
}

func (m *SMTPMailer) authenticate(client *smtp.Client) error {
	if m.cfg.Username == "" {
		return nil
	}
	if ok, _ := client.Extension(extAuth); !ok {
		return nil
	}
	return client.Auth(smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host))
}

// transmit runs the MAIL/RCPT/DATA/QUIT conversation on a secured, authenticated client.
func transmit(client *smtp.Client, from, rcpt string, body []byte) error {
	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(rcpt); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// secure upgrades the connection. Without STARTTLS the send stops, except for an explicitly listed dev host.
func (m *SMTPMailer) secure(client *smtp.Client) error {
	if m.plaintextAllowed() {
		return nil
	}
	if ok, _ := client.Extension(extStartTLS); !ok {
		return errors.ErrMailTLSRequired
	}
	cfg := m.tlsConfig.Clone()
	cfg.ServerName = m.cfg.Host
	if cfg.MinVersion < tls.VersionTLS12 {
		cfg.MinVersion = tls.VersionTLS12
	}
	return client.StartTLS(cfg)
}

// classify maps a transport or reply error to the catalog and drops its text: replies may echo the recipient.
func classify(err error) error {
	if err == nil {
		return nil
	}
	if stderrors.Is(err, errors.ErrMailTLSRequired) || stderrors.Is(err, errors.ErrMailMessageInvalid) {
		return errors.ErrInternalError.WithCause(err)
	}
	var verify *tls.CertificateVerificationError
	if stderrors.As(err, &verify) {
		return errors.ErrInternalError.WithCause(errors.ErrMailTLSRequired)
	}
	var reply *textproto.Error
	if stderrors.As(err, &reply) {
		switch {
		case reply.Code >= smtpClientErrorFloor && reply.Code < smtpServerErrorFloor:
			return errors.ErrInternalError.WithCause(fmt.Errorf("%w: reply %d", errors.ErrMailRejected, reply.Code))
		case reply.Code >= smtpServerErrorFloor && reply.Code < smtpErrorCeiling:
			return errors.ErrDependencyTimeout.WithCause(fmt.Errorf("%w: reply %d", errors.ErrMailServerFailed, reply.Code))
		}
	}
	// Timeouts, resets, EOF, DNS failures: the server was not reached or went silent.
	return errors.ErrDependencyTimeout.WithCause(fmt.Errorf("smtp transport: %s", transportKind(err)))
}

// transportKind names the failure without its text (which may hold an address).
func transportKind(err error) string {
	var netErr net.Error
	if stderrors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	var opErr *net.OpError
	if stderrors.As(err, &opErr) {
		return "network " + opErr.Op
	}
	return "io"
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// renderMIME builds an RFC 5322 multipart/alternative body (text first, HTML last, so clients prefer the richer one).
func renderMIME(from, to *mail.Address, m mailmsg.Message, now time.Time) ([]byte, error) {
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
		if err := writeMIMEPart(&b, boundary, part.contentType, part.body); err != nil {
			return nil, err
		}
	}
	b.WriteString("--" + boundary + "--" + headerLineBreaks)
	return b.Bytes(), nil
}

func writeMIMEPart(b *bytes.Buffer, boundary, contentType, body string) error {
	b.WriteString("--" + boundary + headerLineBreaks)
	b.WriteString("Content-Type: " + contentType + "; charset=" + utf8Charset + headerLineBreaks)
	b.WriteString("Content-Transfer-Encoding: " + qpEncoding + headerLineBreaks + headerLineBreaks)
	w := quotedprintable.NewWriter(b)
	if _, err := w.Write([]byte(body)); err != nil {
		return fmt.Errorf("encode body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("encode body: %w", err)
	}
	b.WriteString(headerLineBreaks)
	return nil
}
