package service

import (
	"context"
	stderrors "errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	budgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

var errBoom = stderrors.New("boom")

type platformCheck struct{ err error }

func (p platformCheck) CheckDaily(context.Context) error { return p.err }

type spendFake struct {
	widget, visitor           float64
	widgetSince, visitorSince time.Time
	widgetCalls, visitorCalls int
}

func (s *spendFake) SpendSince(_ context.Context, _ postgres.DBTX, _ uuid.UUID, since time.Time) (float64, error) {
	s.widgetCalls++
	s.widgetSince = since
	return s.widget, nil
}

func (s *spendFake) VisitorSpendSince(_ context.Context, _ postgres.DBTX, _ uuid.UUID, _ string, since time.Time) (float64, error) {
	s.visitorCalls++
	s.visitorSince = since
	return s.visitor, nil
}

type onceGate struct {
	seen map[string]time.Duration
	err  error
}

func (g *onceGate) First(_ context.Context, key string, ttl time.Duration) (bool, error) {
	if g.err != nil {
		return false, g.err
	}
	if _, ok := g.seen[key]; ok {
		return false, nil
	}
	g.seen[key] = ttl
	return true, nil
}

type auditSpy struct{ events []audit.Event }

func (a *auditSpy) Record(_ context.Context, _ postgres.DBTX, e audit.Event) error {
	a.events = append(a.events, e)
	return nil
}

type blockedMetrics struct{ scopes []string }

func (m *blockedMetrics) ObserveWidgetBudgetBlocked(scope string) { m.scopes = append(m.scopes, scope) }

type budgetFixture struct {
	svc      WidgetBudget
	platform *platformCheck
	spend    *spendFake
	gate     *onceGate
	audit    *auditSpy
	metrics  *blockedMetrics
	widget   model.Widget
	now      time.Time
}

func capOf(v float64) *float64 { return &v }

func newBudgetFixture(t *testing.T) *budgetFixture {
	t.Helper()
	f := &budgetFixture{platform: &platformCheck{}, spend: &spendFake{}, gate: &onceGate{seen: map[string]time.Duration{}},
		audit: &auditSpy{}, metrics: &blockedMetrics{}, now: time.Date(2026, 11, 9, 10, 30, 0, 0, time.UTC),
		widget: model.Widget{ID: uuid.New(), AgentID: uuid.New(), TenantID: "org-a"}}
	f.svc = NewWidgetBudget(WidgetBudgetParams{
		Platform: f.platform, Widgets: f.spend, Visitors: f.spend, Gate: f.gate, Audit: f.audit, Metrics: f.metrics,
		Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return f.now },
	})
	return f
}

func (f *budgetFixture) check() error {
	return f.svc.Check(tenant.WithID(context.Background(), "org-a"), f.widget, "vis_1")
}

func scopeOf(t *testing.T, err error) string {
	t.Helper()
	require.ErrorIs(t, err, errors.ErrWidgetBudgetExceeded)
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	return app.Details[budgetmodel.DetailScope].(string)
}

func TestWidgetBudget_NullCapsAndLowSpendPass(t *testing.T) {
	f := newBudgetFixture(t)
	f.spend.widget, f.spend.visitor = 1000, 1000
	require.NoError(t, f.check())
	require.Zero(t, f.spend.widgetCalls, "a NULL cap must not cost a query")
	require.Zero(t, f.spend.visitorCalls)

	f.widget.DailyUSD, f.widget.VisitorDailyUSD = capOf(2000), capOf(2000)
	require.NoError(t, f.check())
	require.Empty(t, f.metrics.scopes)
}

func TestWidgetBudget_PlatformAndOrgBlocksKeepTheirScope(t *testing.T) {
	for _, scope := range []string{model.BudgetScopePlatform, model.BudgetScopeOrg} {
		f := newBudgetFixture(t)
		f.platform.err = errors.ErrBudgetDailyExceeded.WithDetails(map[string]any{"scope": scope, "spentUsd": 5.0})
		err := f.check()
		require.Equal(t, scope, scopeOf(t, err))
		var app *errors.AppError
		require.ErrorAs(t, err, &app)
		require.NotContains(t, app.Details, "spentUsd", "the visitor-facing error must not leak spend figures")
		require.Equal(t, []string{scope}, f.metrics.scopes)
		require.Len(t, f.audit.events, 1)
		require.Equal(t, "widget.budget_exceeded", f.audit.events[0].Action)
		require.Zero(t, f.spend.widgetCalls, "the platform/org check comes first")
	}
}

func TestWidgetBudget_OtherPlatformErrorsPassThrough(t *testing.T) {
	f := newBudgetFixture(t)
	f.platform.err = errBoom
	require.ErrorIs(t, f.check(), errBoom)
	require.Empty(t, f.metrics.scopes)
}

func TestWidgetBudget_WidgetCapComparesTodaysSpend(t *testing.T) {
	f := newBudgetFixture(t)
	f.widget.DailyUSD = capOf(1)
	f.spend.widget = 0.99
	require.NoError(t, f.check())
	f.spend.widget = 1
	require.Equal(t, model.BudgetScopeWidget, scopeOf(t, f.check()))
}

func TestWidgetBudget_VisitorCapComesAfterWidgetCap(t *testing.T) {
	f := newBudgetFixture(t)
	f.widget.DailyUSD, f.widget.VisitorDailyUSD = capOf(10), capOf(0.0001)
	f.spend.widget, f.spend.visitor = 11, 1
	require.Equal(t, model.BudgetScopeWidget, scopeOf(t, f.check()))
	f.spend.widget = 1
	require.Equal(t, model.BudgetScopeVisitor, scopeOf(t, f.check()))
}

func TestWidgetBudget_DayIsTheUTCDayWhateverZoneTheClockReports(t *testing.T) {
	f := newBudgetFixture(t)
	f.widget.DailyUSD, f.widget.VisitorDailyUSD = capOf(1), capOf(1)
	plus7 := time.FixedZone("UTC+7", 7*60*60)
	f.now = time.Date(2026, 11, 10, 6, 0, 0, 0, plus7) // 23:00 UTC on the 9th
	require.NoError(t, f.check())
	want := time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	require.True(t, want.Equal(f.spend.widgetSince), f.spend.widgetSince.String())
	require.True(t, want.Equal(f.spend.visitorSince))
}

func TestWidgetBudget_AlertFiresOncePerWidgetScopeDayForPlatformOrgWidget(t *testing.T) {
	f := newBudgetFixture(t)
	f.widget.DailyUSD = capOf(1)
	f.spend.widget = 2
	for range 2 {
		require.Equal(t, model.BudgetScopeWidget, scopeOf(t, f.check()))
	}
	require.Equal(t, []string{model.BudgetScopeWidget}, f.metrics.scopes, "two blocked requests, one alert")
	require.Len(t, f.audit.events, 1)
	require.Equal(t, f.widget.ID.String(), f.audit.events[0].TargetID)
	require.Equal(t, "widget", f.audit.events[0].TargetType)
	require.Equal(t, model.BudgetScopeWidget, f.audit.events[0].Metadata["scope"])
	// The TTL runs to the end of the UTC day: 13h30m after 10:30.
	for _, ttl := range f.gate.seen {
		require.Equal(t, 13*time.Hour+30*time.Minute, ttl)
	}

	f.now = f.now.Add(14 * time.Hour) // next day: a new key
	require.Equal(t, model.BudgetScopeWidget, scopeOf(t, f.check()))
	require.Len(t, f.audit.events, 2)
}

func TestWidgetBudget_VisitorBlocksOnlyCountInTheMetric(t *testing.T) {
	f := newBudgetFixture(t)
	f.widget.VisitorDailyUSD = capOf(1)
	f.spend.visitor = 2
	for range 3 {
		require.Equal(t, model.BudgetScopeVisitor, scopeOf(t, f.check()))
	}
	require.Equal(t, []string{"visitor", "visitor", "visitor"}, f.metrics.scopes)
	require.Empty(t, f.audit.events)
	require.Empty(t, f.gate.seen)
}

func TestWidgetBudget_AnUnavailableGateStillBlocksAndSkipsTheAlert(t *testing.T) {
	f := newBudgetFixture(t)
	f.widget.DailyUSD = capOf(1)
	f.spend.widget = 2
	f.gate.err = errBoom
	require.Equal(t, model.BudgetScopeWidget, scopeOf(t, f.check()))
	require.Empty(t, f.audit.events)
}
