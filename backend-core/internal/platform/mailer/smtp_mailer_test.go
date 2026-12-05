package mailer

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const testHost = "127.0.0.1"

// fakeSMTP is a single-connection-at-a-time SMTP server. rcptReply and dataReply script a refusal.
type fakeSMTP struct {
	listener   net.Listener
	cert       tls.Certificate
	startTLS   bool
	rcptReply  string
	dataReply  string
	mu         sync.Mutex
	tlsUsed    bool
	mailFrom   string
	rcpt       string
	data       string
	sawCommand bool
}

func selfSigned(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: testHost},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP(testHost)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func startFake(t *testing.T, startTLS bool) (*fakeSMTP, *x509.CertPool) {
	t.Helper()
	cert, pool := selfSigned(t)
	l, err := net.Listen("tcp", testHost+":0")
	require.NoError(t, err)
	f := &fakeSMTP{listener: l, cert: cert, startTLS: startTLS}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f, pool
}

func (f *fakeSMTP) port() int { return f.listener.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r, w := bufio.NewReader(conn), conn
	reply := func(line string) { _, _ = w.Write([]byte(line + "\r\n")) }
	reply("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		switch verb {
		case "EHLO":
			f.ehlo(reply)
		case "STARTTLS":
			reply("220 go ahead")
			tc, ok := f.upgrade(conn)
			if !ok {
				return
			}
			conn, r, w = tc, bufio.NewReader(tc), tc
		case "MAIL", "RCPT":
			reply(f.envelope(verb, line))
		case "DATA":
			reply("354 go")
			if !f.readData(r) {
				return
			}
			reply(orDefault(f.dataReply, "250 queued"))
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}

// envelope records MAIL FROM and RCPT TO and answers with the scripted RCPT reply.
func (f *fakeSMTP) envelope(verb, line string) string {
	if verb == "MAIL" {
		f.record(func() { f.mailFrom, f.sawCommand = line, true })
		return "250 ok"
	}
	f.record(func() { f.rcpt = line })
	return orDefault(f.rcptReply, "250 ok")
}

func (f *fakeSMTP) upgrade(conn net.Conn) (*tls.Conn, bool) {
	tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{f.cert}, MinVersion: tls.VersionTLS12})
	if tc.Handshake() != nil {
		return nil, false
	}
	f.record(func() { f.tlsUsed = true })
	return tc, true
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func (f *fakeSMTP) ehlo(reply func(string)) {
	if f.startTLS && !f.tlsUsedNow() {
		reply("250-fake")
		reply("250 STARTTLS")
		return
	}
	reply("250 fake")
}

// readData records the message up to the lone dot; false means the connection broke first.
func (f *fakeSMTP) readData(r *bufio.Reader) bool {
	var b strings.Builder
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			return false
		}
		if l == ".\r\n" {
			break
		}
		b.WriteString(l)
	}
	f.record(func() { f.data = b.String() })
	return true
}

func (f *fakeSMTP) tlsUsedNow() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.tlsUsed }
func (f *fakeSMTP) record(fn func()) { f.mu.Lock(); defer f.mu.Unlock(); fn() }

func newMailer(t *testing.T, f *fakeSMTP, pool *x509.CertPool, plaintext ...string) *SMTPMailer {
	t.Helper()
	m, err := NewSMTPMailer(config.MailConfig{Host: testHost, Port: f.port(), From: "Thomas <noreply@example.test>", Timeout: 3 * time.Second, DevPlaintextHosts: plaintext},
		WithTLSConfig(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}))
	require.NoError(t, err)
	return m
}

var sample = Message{To: "member@example.test", Subject: "Lời mời tham gia", Text: "hello text", HTML: "<p>hello html</p>"}

func TestSMTPMailer_SendsWithSTARTTLS(t *testing.T) {
	f, pool := startFake(t, true)
	require.NoError(t, newMailer(t, f, pool).Send(t.Context(), sample))
	require.True(t, f.tlsUsedNow(), "the conversation must be upgraded before MAIL FROM")
	require.Contains(t, f.mailFrom, "<noreply@example.test>")
	require.Contains(t, f.rcpt, "<member@example.test>")
	require.Contains(t, f.data, "multipart/alternative")
	require.Contains(t, f.data, "text/plain")
	require.Contains(t, f.data, "text/html")
	require.Contains(t, f.data, "Subject: =?utf-8?q?")
}

func TestSMTPMailer_RefusesPlaintextUnlessHostIsListed(t *testing.T) {
	f, pool := startFake(t, false)
	err := newMailer(t, f, pool).Send(t.Context(), sample)
	require.ErrorIs(t, err, errors.ErrMailTLSRequired)
	require.False(t, errors.ErrInternalError.WithCause(err).Retryable(), "a missing STARTTLS is a configuration fault, not a transient one")
	require.False(t, f.sawCommand, "nothing may be sent in clear text")

	require.NoError(t, newMailer(t, f, pool, testHost).Send(t.Context(), sample), "a dev plaintext host may skip STARTTLS")
	require.True(t, f.sawCommand)
	require.False(t, f.tlsUsedNow())
}

func TestSMTPMailer_UntrustedCertificateIsFinalAndNothingIsSent(t *testing.T) {
	f, _ := startFake(t, true)
	err := newMailer(t, f, x509.NewCertPool()).Send(t.Context(), sample)
	require.ErrorIs(t, err, errors.ErrInternalError)
	require.False(t, f.sawCommand)
}

func TestSMTPMailer_ReplyClassesAndTransport(t *testing.T) {
	cases := map[string]struct {
		rcpt, data string
		retryable  bool
		code       errors.Code
	}{
		"4xx is final":     {rcpt: "452 mailbox full", retryable: false, code: errors.CodeInternalError},
		"5xx is retryable": {rcpt: "550 no such user", retryable: true, code: errors.CodeDependencyTimeout},
		"5xx after DATA":   {data: "554 rejected", retryable: true, code: errors.CodeDependencyTimeout},
		"4xx after DATA":   {data: "451 try later", retryable: false, code: errors.CodeInternalError},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, pool := startFake(t, true)
			f.rcptReply, f.dataReply = tc.rcpt, tc.data
			err := newMailer(t, f, pool).Send(t.Context(), sample)
			var app *errors.AppError
			require.ErrorAs(t, err, &app)
			require.Equal(t, tc.code, app.Code)
			require.Equal(t, tc.retryable, app.Retryable())
			require.NotContains(t, err.Error(), "member@example.test", "reply text can echo the address and must not be kept")
		})
	}
	t.Run("connection refused is retryable", func(t *testing.T) {
		l, err := net.Listen("tcp", testHost+":0")
		require.NoError(t, err)
		port := l.Addr().(*net.TCPAddr).Port
		require.NoError(t, l.Close())
		m, err := NewSMTPMailer(config.MailConfig{Host: testHost, Port: port, From: "noreply@example.test", Timeout: time.Second})
		require.NoError(t, err)
		sendErr := m.Send(t.Context(), sample)
		var app *errors.AppError
		require.ErrorAs(t, sendErr, &app)
		require.Equal(t, errors.CodeDependencyTimeout, app.Code)
		require.True(t, app.Retryable())
	})
	t.Run("a silent server times out and is retryable", func(t *testing.T) {
		l, err := net.Listen("tcp", testHost+":0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			c, err := l.Accept()
			if err == nil {
				time.Sleep(2 * time.Second)
				_ = c.Close()
			}
		}()
		m, err := NewSMTPMailer(config.MailConfig{Host: testHost, Port: l.Addr().(*net.TCPAddr).Port, From: "noreply@example.test", Timeout: 200 * time.Millisecond})
		require.NoError(t, err)
		sendErr := m.Send(t.Context(), sample)
		var app *errors.AppError
		require.ErrorAs(t, sendErr, &app)
		require.Equal(t, errors.CodeDependencyTimeout, app.Code)
	})
}

func TestMessage_RejectsHeaderInjectionAndBadAddress(t *testing.T) {
	for name, m := range map[string]Message{
		"newline in subject": {To: "a@example.test", Subject: "x\r\nBcc: y@example.test", Text: "t"},
		"newline in to":      {To: "a@example.test\r\nBcc: y@example.test", Subject: "s", Text: "t"},
		"not an address":     {To: "nobody", Subject: "s", Text: "t"},
		"empty body":         {To: "a@example.test", Subject: "s"},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, m.validate(), errors.ErrInternalError)
		})
	}
	_, err := NewSMTPMailer(config.MailConfig{Host: "h", Port: 25, From: "not an address"})
	require.Error(t, err)
}
