package client_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	vectorPath    = "../../../../contracts/app-token.json"
	testOrg       = "org-a"
	testRequestID = "req_7d1f2a3b-4c5d-4e6f-8a9b-0c1d2e3f4a5b"
	// testElapsed is what the fake clock reports for one whole call: AppClient reads the clock exactly twice.
	testElapsed = 137 * time.Millisecond
)

type vectorFile struct {
	Keys []struct {
		Kid            string `json:"kid"`
		PrivateKeySeed string `json:"privateKeySeed"`
	} `json:"keys"`
}

// fakeResolver answers from a table, so no test performs a real DNS lookup.
type fakeResolver map[string][]netip.Addr

func (r fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if addresses, ok := r[host]; ok {
		return addresses, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

// countingDialer counts every dial the guard attempts and refuses the first `refuse` of them.
type countingDialer struct {
	count  *atomic.Int32
	refuse atomic.Int32
	real   net.Dialer
}

func (d *countingDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d.count.Add(1)
	if d.refuse.Add(-1) >= 0 {
		return nil, &net.OpError{Op: "dial", Net: network, Err: io.ErrClosedPipe}
	}
	return d.real.DialContext(ctx, network, address)
}

type fakeToolLog struct{ calls []calllog.ToolCall }

func (f *fakeToolLog) Tool(_ context.Context, call calllog.ToolCall) { f.calls = append(f.calls, call) }

type harness struct {
	client    *appclient.AppClient
	requestID string
	elapsed   time.Duration
	toolLog   *fakeToolLog
	logBuffer *bytes.Buffer
	slept     []time.Duration
	serverURL string
	public    ed25519.PublicKey

	hitCount  atomic.Int32
	dialCount atomic.Int32
	mu        sync.Mutex
	keys      []string
}

func (h *harness) ctx() context.Context {
	return requestid.NewContext(tenant.WithID(context.Background(), testOrg), h.requestID)
}

func (h *harness) hits() int  { return int(h.hitCount.Load()) }
func (h *harness) dials() int { return int(h.dialCount.Load()) }

func (h *harness) idempotencyKeys() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.keys...)
}

func (h *harness) verify(t *testing.T, token string) jwt.MapClaims {
	t.Helper()
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return h.public, nil },
		jwt.WithValidMethods([]string{"EdDSA"}))
	require.NoError(t, err)
	return claims
}

// count wraps a server's handler so the harness sees every request that really arrived, whatever the server is.
// The wrap happens before the first request, and the client's socket write orders it before the server's read.
func (h *harness) count(srv *httptest.Server) {
	inner := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.hitCount.Add(1)
		// Reading the body to its end starts net/http's background read, which is how a handler that only waits
		// (a hung App) learns that the client hung up; the inner handler reads the same bytes again.
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		h.mu.Lock()
		h.keys = append(h.keys, r.Header.Get("Idempotency-Key"))
		h.mu.Unlock()
		inner.ServeHTTP(w, r)
	})
}

type harnessSettings struct {
	cfg         config.CustomAppConfig
	realClock   bool
	resolver    fakeResolver
	refuseDials int32
	ownServer   bool
}

type harnessOption func(*harnessSettings)

func withMaxResponseBytes(limit int64) harnessOption {
	return func(s *harnessSettings) { s.cfg.MaxResponseBytes = limit }
}
func withMaxTimeout(limit time.Duration) harnessOption {
	return func(s *harnessSettings) { s.cfg.MaxTimeout = limit }
}
func withRealClock() harnessOption { return func(s *harnessSettings) { s.realClock = true } }

// withRefusingDialerThenServer refuses the first n dials, then dials a 200 server the harness starts (h.serverURL).
func withRefusingDialerThenServer(_ *testing.T, n int32) harnessOption {
	return func(s *harnessSettings) { s.refuseDials, s.ownServer = n, true }
}

func newHarnessWithResolver(t *testing.T, resolver map[string][]netip.Addr) *harness {
	t.Helper()
	return build(t, nil, func(s *harnessSettings) { s.resolver = resolver })
}

func newHarness(t *testing.T, srv *httptest.Server, opts ...harnessOption) *harness {
	t.Helper()
	return build(t, srv, opts...)
}

func build(t *testing.T, srv *httptest.Server, opts ...harnessOption) *harness {
	t.Helper()
	settings := harnessSettings{cfg: config.CustomAppConfig{
		MaxTimeout: 30 * time.Second, ConnectTimeout: 5 * time.Second, MaxResponseBytes: 1 << 20, MaxErrorBodyBytes: 64 << 10,
		MaxAttempts: 3, RetryBaseDelay: 200 * time.Millisecond, RetryMaxDelay: 2 * time.Second,
	}, resolver: fakeResolver{}}
	for _, opt := range opts {
		opt(&settings)
	}
	h := &harness{requestID: testRequestID, elapsed: testElapsed, toolLog: &fakeToolLog{}, logBuffer: &bytes.Buffer{}}
	if settings.ownServer {
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		t.Cleanup(srv.Close)
		h.serverURL = srv.URL
	}
	if srv != nil {
		h.count(srv)
		parsed, err := url.Parse(srv.URL)
		require.NoError(t, err)
		settings.cfg.PrivateAllowlist = []string{parsed.Host}
	}

	dialer := &countingDialer{count: &h.dialCount, real: net.Dialer{Timeout: settings.cfg.ConnectTimeout}}
	dialer.refuse.Store(settings.refuseDials)
	guarded, err := outbound.NewGuardedClientWith(appclient.GuardConfig(settings.cfg), settings.resolver, dialer)
	require.NoError(t, err)
	// The production chain (cmd/core newAppHTTPClient): the guarded transport inside Instrument, no client timeout.
	httpClient := &http.Client{Transport: outbound.Instrument(guarded.Transport, outbound.TargetApp, nil, true), CheckRedirect: guarded.CheckRedirect}

	raw, err := os.ReadFile(vectorPath)
	require.NoError(t, err)
	var vector vectorFile
	require.NoError(t, json.Unmarshal(raw, &vector))
	seed, err := base64.StdEncoding.DecodeString(vector.Keys[0].PrivateKeySeed)
	require.NoError(t, err)
	key := ed25519.NewKeyFromSeed(seed)
	h.public, _ = key.Public().(ed25519.PublicKey)
	signer := apptoken.NewAppTokenSigner(key, config.AppConfig{
		SigningKeyID: vector.Keys[0].Kid, TokenIssuer: "thomas-core", TokenAudience: "ragx", TokenTTL: time.Minute,
	}, time.Now, uuid.NewString)

	log, err := logging.NewLogger(h.logBuffer, "debug", "core-test", "test", nil)
	require.NoError(t, err)

	var options []appclient.Option
	if !settings.realClock {
		var reads int
		base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		now := func() time.Time {
			reads++
			return base.Add(time.Duration(reads-1) * testElapsed)
		}
		sleep := func(_ context.Context, d time.Duration) error {
			h.slept = append(h.slept, d)
			return nil
		}
		options = append(options, appclient.WithClock(now, func() float64 { return 1.0 }, sleep))
	}
	h.client = appclient.NewAppClient(settings.cfg, httpClient, signer, log, h.toolLog, options...)
	return h
}

func mustRead(r *http.Request) []byte {
	body, _ := io.ReadAll(r.Body)
	return body
}

// response is one scripted answer of sequenceServerWithHeaders.
type response struct {
	status  int
	headers map[string]string
}

func rawServer(t *testing.T, status int, contentType, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func jsonServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	return rawServer(t, status, "application/json", body)
}

func sequenceServer(t *testing.T, statuses []int) *httptest.Server {
	t.Helper()
	responses := make([]response, len(statuses))
	for i, status := range statuses {
		responses[i] = response{status: status}
	}
	return sequenceServerWithHeaders(t, responses)
}

// sequenceServerWithHeaders answers the scripted responses in order and repeats the last one if the script runs out.
func sequenceServerWithHeaders(t *testing.T, responses []response) *httptest.Server {
	t.Helper()
	var next atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		index := min(int(next.Add(1))-1, len(responses)-1)
		answer := responses[index]
		for name, value := range answer.headers {
			w.Header().Set(name, value)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer.status)
		if answer.status >= http.StatusBadRequest {
			_, _ = w.Write([]byte(`{"error":{"code":"APP_FAILED","message":"status ` + strconv.Itoa(answer.status) + `"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}
