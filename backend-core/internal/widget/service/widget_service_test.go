package service

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

const testOrg = "org-a"

type fakeRepo struct {
	widgets   map[uuid.UUID]model.Widget // by agent id
	conv      int
	spend     float64
	spendFrom time.Time
	locked    int
}

func (f *fakeRepo) GetByAgent(_ context.Context, _ postgres.DBTX, agentID uuid.UUID) (model.Widget, error) {
	w, ok := f.widgets[agentID]
	if !ok {
		return model.Widget{}, errors.ErrWidgetNotFound
	}
	return w, nil
}

func (f *fakeRepo) GetByAgentForUpdate(ctx context.Context, db postgres.DBTX, agentID uuid.UUID) (model.Widget, error) {
	f.locked++
	return f.GetByAgent(ctx, db, agentID)
}

func (f *fakeRepo) GetByKey(_ context.Context, _ postgres.DBTX, key string) (model.Widget, error) {
	for _, w := range f.widgets {
		if w.PublicKey == key {
			return w, nil
		}
	}
	return model.Widget{}, errors.ErrWidgetNotFound
}

func (f *fakeRepo) Insert(_ context.Context, _ postgres.DBTX, w model.Widget) (model.Widget, error) {
	w.TenantID, w.CreatedAt, w.UpdatedAt = testOrg, time.Unix(1, 0), time.Unix(1, 0)
	f.widgets[w.AgentID] = w
	return w, nil
}

func (f *fakeRepo) Update(_ context.Context, _ postgres.DBTX, w model.Widget) (model.Widget, error) {
	f.widgets[w.AgentID] = w
	return w, nil
}

func (f *fakeRepo) UpdateKey(_ context.Context, _ postgres.DBTX, id uuid.UUID, key string) (model.Widget, error) {
	for agentID, w := range f.widgets {
		if w.ID == id {
			w.PublicKey = key
			f.widgets[agentID] = w
			return w, nil
		}
	}
	return model.Widget{}, errors.ErrWidgetNotFound
}

func (f *fakeRepo) Delete(_ context.Context, _ postgres.DBTX, id uuid.UUID) error {
	for agentID, w := range f.widgets {
		if w.ID == id {
			delete(f.widgets, agentID)
			return nil
		}
	}
	return errors.ErrWidgetNotFound
}

func (f *fakeRepo) CountConversations(context.Context, postgres.DBTX, uuid.UUID) (int, error) {
	return f.conv, nil
}

func (f *fakeRepo) SpendSince(_ context.Context, _ postgres.DBTX, _ uuid.UUID, since time.Time) (float64, error) {
	f.spendFrom = since
	return f.spend, nil
}

type fakeAgents struct{ known map[uuid.UUID]bool }

func (f fakeAgents) Get(_ context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	if !f.known[id] {
		return agentmodel.Agent{}, errors.ErrAgentNotFound
	}
	return agentmodel.Agent{ID: id}, nil
}

type inlineTx struct{}

func (inlineTx) WithTransaction(_ context.Context, fn func(tx pgx.Tx) error) error { return fn(nil) }

type fakeAudit struct{ events []audit.Event }

func (f *fakeAudit) Record(_ context.Context, _ postgres.DBTX, e audit.Event) error {
	f.events = append(f.events, e)
	return nil
}

type fixture struct {
	svc    WidgetService
	repo   *fakeRepo
	audit  *fakeAudit
	agent  uuid.UUID
	ctx    context.Context
	now    time.Time
	random *bytes.Reader
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	agent := uuid.New()
	f := &fixture{repo: &fakeRepo{widgets: map[uuid.UUID]model.Widget{}}, audit: &fakeAudit{}, agent: agent,
		ctx: tenant.WithID(context.Background(), testOrg), now: time.Date(2026, 11, 4, 17, 30, 0, 0, time.FixedZone("x", 7*3600))}
	f.random = bytes.NewReader(bytes.Repeat([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23}, 8))
	f.svc = NewWidgetService(WidgetServiceParams{
		DB: nil, Tx: inlineTx{}, Widgets: f.repo, Agents: fakeAgents{known: map[uuid.UUID]bool{agent: true}}, Audit: f.audit,
		Cfg: config.WidgetConfig{PublicOrigin: "http://localhost:8085", DevHTTPHosts: []string{"localhost", "127.0.0.1"},
			MaxOrigins: 3, MaxGreetingRunes: 40, RetentionDefault: 90 * 24 * time.Hour},
		Random: f.random, Now: func() time.Time { return f.now },
	})
	return f
}

func input() model.WidgetInput {
	return model.WidgetInput{Enabled: true, AllowedOrigins: []string{"http://127.0.0.1:8300"}, CitationVisibility: model.CitationSnippet,
		IdentityForm: model.IdentityOff, Greeting: "Xin chào", Locale: model.LocaleVI}
}

func TestPut_FirstCallCreatesWithAKeyAndTheConfiguredRetention(t *testing.T) {
	f := newFixture(t)
	view, err := f.svc.Put(f.ctx, f.agent, input())
	require.NoError(t, err)
	require.True(t, model.IsPublicKey(view.Widget.PublicKey))
	require.Equal(t, 90, view.Widget.RetentionDays)
	require.Equal(t, model.EmbedSnippet("http://localhost:8085", view.Widget.PublicKey), view.EmbedSnippet)
	require.Len(t, f.audit.events, 1)
	require.Equal(t, "widget.created", f.audit.events[0].Action)
	require.Equal(t, "widget", f.audit.events[0].TargetType)
	require.Equal(t, view.Widget.ID.String(), f.audit.events[0].TargetID)
}

func TestPut_LaterCallUpdatesAndKeepsTheKey(t *testing.T) {
	f := newFixture(t)
	first, err := f.svc.Put(f.ctx, f.agent, input())
	require.NoError(t, err)
	in := input()
	in.Greeting, in.Enabled = "Hello, a secret greeting", false
	days := 30
	in.RetentionDays = &days
	second, err := f.svc.Put(f.ctx, f.agent, in)
	require.NoError(t, err)
	require.Equal(t, first.Widget.PublicKey, second.Widget.PublicKey)
	require.Equal(t, first.Widget.ID, second.Widget.ID)
	require.Equal(t, 30, second.Widget.RetentionDays)
	require.Len(t, f.audit.events, 2)
	event := f.audit.events[1]
	require.Equal(t, "widget.updated", event.Action)
	require.Equal(t, []string{"enabled", "greeting", "retentionDays"}, event.Metadata["changed"])
	for _, value := range event.Metadata {
		require.NotContains(t, value, "secret greeting", "the audit row carries field names, never the greeting")
	}
}

func TestPut_AnUpdateWithoutRetentionKeepsTheStoredValue(t *testing.T) {
	f := newFixture(t)
	in := input()
	days := 7
	in.RetentionDays = &days
	_, err := f.svc.Put(f.ctx, f.agent, in)
	require.NoError(t, err)
	in.RetentionDays = nil
	view, err := f.svc.Put(f.ctx, f.agent, in)
	require.NoError(t, err)
	require.Equal(t, 7, view.Widget.RetentionDays)
}

func TestPut_UnknownAgentIsAgentNotFoundAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Put(f.ctx, uuid.New(), input())
	require.ErrorIs(t, err, errors.ErrAgentNotFound)
	require.Empty(t, f.repo.widgets)
	require.Empty(t, f.audit.events)
}

func TestPut_BadOriginWritesNothing(t *testing.T) {
	f := newFixture(t)
	in := input()
	in.AllowedOrigins = []string{"https://*.x.com"}
	_, err := f.svc.Put(f.ctx, f.agent, in)
	require.ErrorIs(t, err, errors.ErrWidgetOriginInvalid)
	require.Empty(t, f.repo.widgets)
	require.Empty(t, f.audit.events)
}

func TestGet_ReportsTodaysSpendFromTheStartOfTheUTCDay(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Put(f.ctx, f.agent, input())
	require.NoError(t, err)
	f.repo.spend = 1.25
	view, err := f.svc.Get(f.ctx, f.agent)
	require.NoError(t, err)
	require.InDelta(t, 1.25, view.TodaySpendUSD, 1e-9)
	require.Equal(t, time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), f.repo.spendFrom, "17:30 at +07:00 is 10:30 UTC the same day")
}

func TestGet_NoWidgetIsWidgetNotFound(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Get(f.ctx, f.agent)
	require.ErrorIs(t, err, errors.ErrWidgetNotFound)
}

func TestRotateKey_ReplacesTheKeyAndAudits(t *testing.T) {
	f := newFixture(t)
	created, err := f.svc.Put(f.ctx, f.agent, input())
	require.NoError(t, err)
	rotated, err := f.svc.RotateKey(f.ctx, f.agent)
	require.NoError(t, err)
	require.NotEqual(t, created.Widget.PublicKey, rotated.Widget.PublicKey)
	require.True(t, model.IsPublicKey(rotated.Widget.PublicKey))
	require.Equal(t, "widget.key_rotated", f.audit.events[len(f.audit.events)-1].Action)
	for _, value := range f.audit.events[len(f.audit.events)-1].Metadata {
		require.NotContains(t, value, rotated.Widget.PublicKey)
	}
}

func TestRotateKey_NoWidgetIsWidgetNotFound(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.RotateKey(f.ctx, f.agent)
	require.ErrorIs(t, err, errors.ErrWidgetNotFound)
}

func TestDelete_ReportsTheRemovedConversationsAndAudits(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Put(f.ctx, f.agent, input())
	require.NoError(t, err)
	f.repo.conv = 3
	removed, err := f.svc.Delete(f.ctx, f.agent)
	require.NoError(t, err)
	require.Equal(t, 3, removed)
	require.Empty(t, f.repo.widgets)
	last := f.audit.events[len(f.audit.events)-1]
	require.Equal(t, "widget.deleted", last.Action)
	require.Equal(t, 3, last.Metadata["removedConversations"])
	_, err = f.svc.Delete(f.ctx, f.agent)
	require.ErrorIs(t, err, errors.ErrWidgetNotFound)
}

func TestEveryOperationRefusesThePlatformTenantAndAMissingOne(t *testing.T) {
	f := newFixture(t)
	for _, ctx := range []context.Context{tenant.WithID(context.Background(), tenant.PlatformID), context.Background()} {
		_, err := f.svc.Put(ctx, f.agent, input())
		require.Error(t, err)
		_, err = f.svc.Get(ctx, f.agent)
		require.Error(t, err)
		_, err = f.svc.RotateKey(ctx, f.agent)
		require.Error(t, err)
		_, err = f.svc.Delete(ctx, f.agent)
		require.Error(t, err)
	}
	require.Empty(t, f.repo.widgets)
	_, err := f.svc.Get(tenant.WithID(context.Background(), tenant.PlatformID), f.agent)
	require.ErrorIs(t, err, errors.ErrWidgetNotFound)
}
