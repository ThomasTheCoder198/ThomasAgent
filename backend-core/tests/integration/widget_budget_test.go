package integration

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

const (
	widgetBudgetCap   = 0.5
	widgetBudgetSpend = 0.6
)

func (w *widgetChatFixture) setCaps(t *testing.T, daily, visitorDaily any) {
	t.Helper()
	_, err := w.pool.Exec(context.Background(), `UPDATE widgets SET daily_usd = $2, visitor_daily_usd = $3 WHERE id = $1`, w.widgetID, daily, visitorDaily)
	require.NoError(t, err)
}

// seedSpend inserts one ledger row of cost USD for the widget and (optionally) a visitor, created at at.
func (w *widgetChatFixture) seedSpend(t *testing.T, visitor any, cost float64, at time.Time) {
	t.Helper()
	_, err := w.pool.Exec(context.Background(), `INSERT INTO llm_usage (call_key, tenant_id, provider, model_ref, role, cost_usd, cost_source, outcome, widget_id, visitor_id, created_at)
		VALUES ($1, $2, 'p', 'm', 'chat.default', $3, 'provider', 'success', $4, $5, $6)`, uuid.NewString(), testOrgID, cost, w.widgetID, visitor, at)
	require.NoError(t, err)
}

func (w *widgetChatFixture) blockedBody(t *testing.T, token string) (int, string) {
	t.Helper()
	res := w.send(t, context.Background(), token, widgetChatPath, w.body("", "xin chào"))
	defer res.Body.Close()
	return res.StatusCode, readBody(t, res)
}

func TestWidgetBudget_AVisitorOverTheirCapIsA402AndOnlyTheirs(t *testing.T) {
	w := newWidgetChatFixture(t)
	w.setCaps(t, nil, widgetBudgetCap)
	w.seedSpend(t, widgetFirstVisitor, widgetBudgetSpend, time.Now())

	status, body := w.blockedBody(t, "first")
	require.Equal(t, http.StatusPaymentRequired, status)
	require.Contains(t, body, "WIDGET_BUDGET_EXCEEDED")
	require.Contains(t, body, `"scope":"visitor"`)
	require.Equal(t, 0, countRows(t, w.pool, `SELECT count(*) FROM runs`), "a refused message starts no run")
	require.Equal(t, 0, countRows(t, w.pool, `SELECT count(*) FROM audit_events WHERE action = 'widget.budget_exceeded'`), "a visitor block is not an operator alert")
	require.Equal(t, []string{"visitor"}, w.blocked.seen())

	w.llm.Push(genkitxtest.Turn{Text: "ok"})
	other := w.send(t, context.Background(), "other", widgetChatPath, w.body("", "xin chào"))
	defer other.Body.Close()
	require.Equal(t, http.StatusOK, other.StatusCode, "the other visitor has spent nothing")
}

func TestWidgetBudget_TheWidgetCapBlocksEveryVisitorAndAlertsOncePerDay(t *testing.T) {
	w := newWidgetChatFixture(t)
	w.setCaps(t, widgetBudgetCap, nil)
	w.seedSpend(t, nil, widgetBudgetSpend, time.Now())

	for _, token := range []string{"first", "other"} {
		status, body := w.blockedBody(t, token)
		require.Equal(t, http.StatusPaymentRequired, status)
		require.Contains(t, body, `"scope":"widget"`)
	}
	require.Equal(t, []string{"widget"}, w.blocked.seen(), "two blocked requests count once")
	require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM audit_events WHERE action = 'widget.budget_exceeded' AND target_id = $1 AND tenant_id = $2 AND metadata->>'scope' = 'widget'`, w.widgetID.String(), testOrgID))
}

func TestWidgetBudget_YesterdaysSpendAndNullCapsDoNotBlock(t *testing.T) {
	w := newWidgetChatFixture(t)
	now := time.Now().UTC()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	w.seedSpend(t, widgetFirstVisitor, 100, startOfDay.Add(-time.Second))
	w.seedSpend(t, widgetFirstVisitor, 100, now)
	w.llm.Push(genkitxtest.Turn{Text: "ok"})

	res := w.send(t, context.Background(), "first", widgetChatPath, w.body("", "xin chào"))
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "NULL caps mean no cap")
	w.finish(t, res)
	w.waitForIdle(t, widgetFirstVisitor)

	w.setCaps(t, 150, nil) // 100 spent today, 100 more yesterday: under the cap
	w.llm.Push(genkitxtest.Turn{Text: "ok"})
	again := w.send(t, context.Background(), "first", widgetChatPath, w.body("", "lần nữa"))
	defer again.Body.Close()
	require.Equal(t, http.StatusOK, again.StatusCode, "yesterday's row is outside today's sum")
}
