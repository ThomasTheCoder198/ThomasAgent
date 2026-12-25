package service

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

const (
	publicKeyA   = "wk_AAAAAAAAAAAAAAAAAAAAAAAA"
	publicKeyB   = "wk_BBBBBBBBBBBBBBBBBBBBBBBB"
	allowedHost  = "http://127.0.0.1:8300"
	rejectedHost = "http://127.0.0.1:8301"
)

type widgetByKey struct {
	repository.WidgetRepo
	widgets map[string]model.Widget
	ctx     []context.Context
}

func (r *widgetByKey) GetByKey(ctx context.Context, _ postgres.DBTX, key string) (model.Widget, error) {
	r.ctx = append(r.ctx, ctx)
	w, ok := r.widgets[key]
	if !ok {
		return model.Widget{}, errors.ErrWidgetNotFound
	}
	return w, nil
}

type storedVisitor struct {
	visitor model.Visitor
	hash    []byte
}

type memoryVisitors struct {
	repository.VisitorRepo
	rows    map[string]*storedVisitor
	touched []string
}

func (m *memoryVisitors) Insert(_ context.Context, _ postgres.DBTX, v model.Visitor, hash []byte) (model.Visitor, error) {
	m.rows[v.ID] = &storedVisitor{visitor: v, hash: hash}
	return v, nil
}

func (m *memoryVisitors) GetWithCredential(_ context.Context, _ postgres.DBTX, wid uuid.UUID, id string, _ bool) (model.Visitor, []byte, error) {
	row, ok := m.rows[id]
	if !ok || row.visitor.WidgetID != wid {
		return model.Visitor{}, nil, errors.ErrVisitorNotFound
	}
	return row.visitor, row.hash, nil
}

func (m *memoryVisitors) Touch(_ context.Context, _ postgres.DBTX, _ uuid.UUID, id string) error {
	m.touched = append(m.touched, id)
	return nil
}

func (m *memoryVisitors) SetIdentity(_ context.Context, _ postgres.DBTX, _ uuid.UUID, id, name, email string) error {
	row, ok := m.rows[id]
	if !ok {
		return errors.ErrVisitorNotFound
	}
	row.visitor.Name, row.visitor.Email = &name, &email
	return nil
}

type scriptedLimiter struct {
	calls    []ratelimit.Limit
	identity []string
	verdict  ratelimit.Decision
	err      error
}

func (l *scriptedLimiter) Allow(_ context.Context, limit ratelimit.Limit, identity string) (ratelimit.Decision, error) {
	l.calls = append(l.calls, limit)
	l.identity = append(l.identity, identity)
	if l.err != nil {
		return ratelimit.Decision{}, l.err
	}
	if l.verdict == (ratelimit.Decision{}) {
		return ratelimit.Decision{Allowed: true}, nil
	}
	return l.verdict, nil
}

type countingMetrics struct{ sessions, limited []string }

func (m *countingMetrics) ObserveWidgetSession(outcome string) {
	m.sessions = append(m.sessions, outcome)
}
func (m *countingMetrics) ObserveWidgetRateLimited(limit string) {
	m.limited = append(m.limited, limit)
}

type erasedSelf struct {
	widget  uuid.UUID
	visitor string
	tenant  string
}

type selfEraser struct{ got *erasedSelf }

func (e selfEraser) EraseSelf(ctx context.Context, wid uuid.UUID, id string) error {
	org, _ := tenant.ID(ctx)
	*e.got = erasedSelf{widget: wid, visitor: id, tenant: org}
	return nil
}

type namedAgents struct{ prefix string }

func (n namedAgents) Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	org, _ := tenant.ID(ctx)
	return agentmodel.Agent{ID: id, Name: n.prefix + " " + org}, nil
}

type publicFixture struct {
	svc      PublicWidgetService
	widgets  *widgetByKey
	visitors *memoryVisitors
	limiter  *scriptedLimiter
	metrics  *countingMetrics
	erased   *erasedSelf
	tokens   VisitorTokens
	now      *time.Time
	widgetA  model.Widget
	widgetB  model.Widget
}

func newPublicFixture(t *testing.T) *publicFixture {
	t.Helper()
	now := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	f := &publicFixture{
		visitors: &memoryVisitors{rows: map[string]*storedVisitor{}}, limiter: &scriptedLimiter{}, metrics: &countingMetrics{},
		erased: &erasedSelf{}, now: &now,
	}
	f.widgetA = model.Widget{ID: uuid.New(), AgentID: uuid.New(), TenantID: "org-a", PublicKey: publicKeyA, Enabled: true,
		AllowedOrigins: []string{allowedHost}, CitationVisibility: model.CitationSnippet, IdentityForm: model.IdentityOff, Greeting: "Xin chào", Locale: "vi"}
	f.widgetB = model.Widget{ID: uuid.New(), AgentID: uuid.New(), TenantID: "org-b", PublicKey: publicKeyB, Enabled: true,
		AllowedOrigins: []string{allowedHost}, CitationVisibility: model.CitationSnippet, IdentityForm: model.IdentityOff, Locale: "vi"}
	f.widgets = &widgetByKey{widgets: map[string]model.Widget{publicKeyA: f.widgetA, publicKeyB: f.widgetB}}
	cfg := tokenConfig()
	cfg.DevHTTPHosts = []string{"localhost", "127.0.0.1"}
	cfg.SessionPerIPPerMinute = 10
	f.tokens = NewVisitorTokens(cfg, func() time.Time { return now }, uuid.NewString)
	f.svc = NewPublicWidgetService(PublicWidgetServiceParams{
		Tx: inlineTx{}, Widgets: f.widgets, Visitors: f.visitors, Agents: namedAgents{prefix: "Trợ lý A"},
		Tokens: f.tokens, Limiter: f.limiter, Eraser: selfEraser{got: f.erased}, Metrics: f.metrics, Cfg: cfg,
		Random: bytes.NewReader(bytes.Repeat([]byte{3, 9, 27, 81, 100, 150, 200, 250}, 64)), Now: func() time.Time { return now },
	})
	return f
}

func (f *publicFixture) put(w model.Widget) {
	f.widgets.widgets[w.PublicKey] = w
}

func (f *publicFixture) session(visitor, credential, origin string) (model.Session, error) {
	return f.svc.CreateSession(context.Background(), model.SessionInput{Key: publicKeyA, ClientIP: "203.0.113.9", ParentOrigin: origin, VisitorID: visitor, Credential: credential})
}

func TestCreateSession_NewVisitorGetsCredentialAndToken(t *testing.T) {
	f := newPublicFixture(t)
	s, err := f.session("", "", allowedHost)
	require.NoError(t, err)
	require.True(t, model.IsVisitorID(s.VisitorID))
	require.NotEmpty(t, s.Credential)
	require.Equal(t, f.now.Add(15*time.Minute), s.ExpiresAt)
	require.False(t, s.RequiresIdentity)
	claims, err := f.tokens.Verify(s.Token)
	require.NoError(t, err)
	require.Equal(t, model.VisitorClaims{TenantID: "org-a", WidgetID: f.widgetA.ID, AgentID: f.widgetA.AgentID, VisitorID: s.VisitorID, ParentOrigin: allowedHost, SessionID: claims.SessionID}, claims)
	require.NotEqual(t, uuid.Nil, claims.SessionID, "a session without pageSessionId still gets a fresh sid")
	stored := f.visitors.rows[s.VisitorID]
	require.Equal(t, model.HashCredential(s.Credential), stored.hash, "only the hash is stored")
	require.Equal(t, "org-a", stored.visitor.TenantID)
	require.Equal(t, []string{"created"}, f.metrics.sessions)
	require.Equal(t, []string{"203.0.113.9"}, f.limiter.identity)
	require.Equal(t, ratelimit.Limit{Name: LimitSessionPerIP, Max: 10, Window: time.Minute}, f.limiter.calls[0])
}

func TestCreateSession_ResumeKeepsTheVisitorAndNeverReturnsTheCredential(t *testing.T) {
	f := newPublicFixture(t)
	first, err := f.session("", "", allowedHost)
	require.NoError(t, err)
	again, err := f.session(first.VisitorID, first.Credential, "HTTP://127.0.0.1:8300")
	require.NoError(t, err)
	require.Equal(t, first.VisitorID, again.VisitorID)
	require.Empty(t, again.Credential)
	require.Equal(t, []string{first.VisitorID}, f.visitors.touched)
	require.Equal(t, []string{"created", "resumed"}, f.metrics.sessions)
}

func TestCreateSession_WrongCredentialsAreOneError(t *testing.T) {
	f := newPublicFixture(t)
	first, err := f.session("", "", allowedHost)
	require.NoError(t, err)
	foreign := "vis_bbbbbbbbbbbbbbbbbbbbbb"
	f.visitors.rows[foreign] = &storedVisitor{visitor: model.Visitor{ID: foreign, WidgetID: f.widgetB.ID}, hash: model.HashCredential("x")}
	for name, c := range map[string][2]string{
		"wrong secret":      {first.VisitorID, "nope"},
		"unknown visitor":   {"vis_zzzzzzzzzzzzzzzzzzzzzz", first.Credential},
		"malformed id":      {"bad", first.Credential},
		"id only":           {first.VisitorID, ""},
		"credential only":   {"", first.Credential},
		"other widget's id": {foreign, "x"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.session(c[0], c[1], allowedHost)
			require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)
		})
	}
	require.Contains(t, f.metrics.sessions, "rejected")
	require.Empty(t, f.visitors.touched)
}

func TestCreateSession_OriginAndWidgetChecks(t *testing.T) {
	f := newPublicFixture(t)
	for _, origin := range []string{rejectedHost, "", "not a url", "javascript:alert(1)", "http://127.0.0.1:8300/path"} {
		_, err := f.session("", "", origin)
		require.ErrorIs(t, err, errors.ErrWidgetOriginNotAllowed, origin)
	}
	require.Empty(t, f.visitors.rows, "a rejected origin creates no visitor")

	empty := f.widgetA
	empty.AllowedOrigins = []string{}
	f.put(empty)
	_, err := f.session("", "", allowedHost)
	require.ErrorIs(t, err, errors.ErrWidgetOriginNotAllowed, "an empty allowlist embeds nowhere")

	off := f.widgetA
	off.Enabled = false
	f.put(off)
	_, err = f.session("", "", allowedHost)
	require.ErrorIs(t, err, errors.ErrWidgetNotFound)

	_, err = f.svc.CreateSession(context.Background(), model.SessionInput{Key: "wk_unknown", ClientIP: "203.0.113.9", ParentOrigin: allowedHost})
	require.ErrorIs(t, err, errors.ErrWidgetNotFound)
	require.Contains(t, f.metrics.sessions, "rejected")
}

func TestCreateSession_RateLimitComesFirstAndCarriesRetryAfter(t *testing.T) {
	f := newPublicFixture(t)
	f.limiter.verdict = ratelimit.Decision{RetryAfter: 1500 * time.Millisecond}
	_, err := f.svc.CreateSession(context.Background(), model.SessionInput{Key: "wk_unknown", ClientIP: "203.0.113.9", ParentOrigin: allowedHost})
	require.ErrorIs(t, err, errors.ErrRateLimited, "even an unknown key spends the IP's budget")
	app := errors.ToAppError(err)
	require.EqualValues(t, 2, app.Details[ratelimit.DetailRetryAfterSeconds], "rounded up to whole seconds")
	require.Equal(t, []string{LimitSessionPerIP}, f.metrics.limited)
	require.Empty(t, f.widgets.ctx, "no widget lookup after a refusal")
	require.Equal(t, []string{"rejected"}, f.metrics.sessions)

	f.limiter.verdict, f.limiter.err = ratelimit.Decision{}, errors.ErrInternalError
	_, err = f.session("", "", allowedHost)
	require.ErrorIs(t, err, errors.ErrRateLimited, "a limiter outage fails closed with the public retry contract")
	require.EqualValues(t, 60, errors.ToAppError(err).Details[ratelimit.DetailRetryAfterSeconds])
	require.Empty(t, f.widgets.ctx, "an outage must not proceed to storage")
}

func TestCreateSession_IdentityRequiredFlow(t *testing.T) {
	f := newPublicFixture(t)
	w := f.widgetA
	w.IdentityForm = model.IdentityRequired
	f.put(w)
	first, err := f.session("", "", allowedHost)
	require.NoError(t, err)
	require.True(t, first.RequiresIdentity)
	claims, err := f.tokens.Verify(first.Token)
	require.NoError(t, err)
	require.NoError(t, f.svc.SetIdentity(context.Background(), claims, "Lan Anh", "lan@example.com"))
	again, err := f.session(first.VisitorID, first.Credential, allowedHost)
	require.NoError(t, err)
	require.False(t, again.RequiresIdentity)

	w.IdentityForm = model.IdentityOptional
	f.put(w)
	fresh, err := f.session("", "", allowedHost)
	require.NoError(t, err)
	require.False(t, fresh.RequiresIdentity, "optional never blocks")
}

func TestSetIdentity_ValidatesAndStoresTrimmed(t *testing.T) {
	f := newPublicFixture(t)
	s, err := f.session("", "", allowedHost)
	require.NoError(t, err)
	claims, err := f.tokens.Verify(s.Token)
	require.NoError(t, err)
	err = f.svc.SetIdentity(context.Background(), claims, "  ", "lan@example.com")
	require.ErrorIs(t, err, errors.ErrValidationFailed)
	require.NoError(t, f.svc.SetIdentity(context.Background(), claims, " Lan ", "lan@example.com"))
	require.Equal(t, "Lan", *f.visitors.rows[s.VisitorID].visitor.Name)
}

func TestAuthenticate(t *testing.T) {
	f := newPublicFixture(t)
	s, err := f.session("", "", allowedHost)
	require.NoError(t, err)
	claims, err := f.svc.Authenticate(context.Background(), publicKeyA, s.Token)
	require.NoError(t, err)
	require.Equal(t, s.VisitorID, claims.VisitorID)

	_, err = f.svc.Authenticate(context.Background(), publicKeyB, s.Token)
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid, "widget A's token on widget B's key")
	_, err = f.svc.Authenticate(context.Background(), "wk_unknown", s.Token)
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)
	_, err = f.svc.Authenticate(context.Background(), publicKeyA, "junk")
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid)

	rotated := f.widgetA
	rotated.PublicKey = "wk_CCCCCCCCCCCCCCCCCCCCCCCC"
	delete(f.widgets.widgets, publicKeyA)
	f.put(rotated)
	_, err = f.svc.Authenticate(context.Background(), publicKeyA, s.Token)
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid, "the old key is dead")
	_, err = f.svc.Authenticate(context.Background(), rotated.PublicKey, s.Token)
	require.NoError(t, err, "the widget id still matches, so a token survives a rotation on the new key")

	off := rotated
	off.Enabled = false
	f.put(off)
	_, err = f.svc.Authenticate(context.Background(), off.PublicKey, s.Token)
	require.ErrorIs(t, err, errors.ErrVisitorTokenInvalid, "disabled widget")
}

func TestConfig_ReturnsTheVisitorVisibleSubsetWithTheAgentName(t *testing.T) {
	f := newPublicFixture(t)
	cfg, err := f.svc.Config(context.Background(), publicKeyA)
	require.NoError(t, err)
	require.Equal(t, "Trợ lý A org-a", cfg.AgentName, "the Agent is read in the widget's own tenant")
	require.Equal(t, "Xin chào", cfg.Greeting)
	require.Equal(t, model.CitationSnippet, cfg.CitationVisibility)
	off := f.widgetA
	off.Enabled = false
	f.put(off)
	_, err = f.svc.Config(context.Background(), publicKeyA)
	require.ErrorIs(t, err, errors.ErrWidgetNotFound)
	_, err = f.svc.Config(context.Background(), "nonsense")
	require.ErrorIs(t, err, errors.ErrWidgetNotFound)
}

func TestEraseSelf_UsesTheTokensTenantAndVisitor(t *testing.T) {
	f := newPublicFixture(t)
	claims := sampleClaims()
	require.NoError(t, f.svc.EraseSelf(context.Background(), claims))
	require.Equal(t, erasedSelf{widget: claims.WidgetID, visitor: claims.VisitorID, tenant: "org-a"}, *f.erased)
}
