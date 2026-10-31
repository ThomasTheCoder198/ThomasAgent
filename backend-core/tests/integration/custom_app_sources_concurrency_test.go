package integration

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCustomAppHTTP_ConcurrentSourceReplacementKeepsOneWholeSet(t *testing.T) {
	f := newCustomAppFixture(t)
	first := f.upload(t, "org-a", appManifest("first", "1.0.0", "t0", "t1"))
	second := f.upload(t, "org-a", appManifest("second", "1.0.0", "t0", "t1"))
	agent := f.seedAgent(t, "org-a")
	ctx := t.Context()
	// Pause inserts so both replacements have started before either can commit.
	_, err := f.pool.Exec(ctx, `CREATE FUNCTION pause_source_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM pg_advisory_xact_lock(31501); RETURN NEW; END $$;
		CREATE TRIGGER pause_source_insert BEFORE INSERT ON agent_tool_sources
		FOR EACH ROW EXECUTE FUNCTION pause_source_insert()`)
	require.NoError(t, err)
	gate, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = gate.Rollback(ctx) }()
	_, err = gate.Exec(ctx, `SELECT pg_advisory_xact_lock(31501)`)
	require.NoError(t, err)
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, source := range []string{first.SourceID, second.SourceID} {
		go func() {
			results <- f.do(http.MethodPut, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{source}}, f.headers)
		}()
	}
	require.Eventually(t, func() bool {
		var waiting int
		err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		return err == nil && waiting >= 2
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, gate.Commit(ctx))
	for range 2 {
		res := <-results
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	}
	stored := decodeData[agentToolSources](t, f.get(t, "org-a", sourcesPath(agent)))
	require.Len(t, stored.SourceIDs, 1, "concurrent PUTs must never merge their requested sets")
	require.Contains(t, []string{first.SourceID, second.SourceID}, stored.SourceIDs[0])
	require.Equal(t, customAppMaxTools, stored.ToolCount)
}

func TestCustomAppHTTP_SourceEnableWaitsForDeleteAndRejectsDeletedApp(t *testing.T) {
	f := newCustomAppFixture(t)
	app := f.upload(t, "org-a", appManifest("deleting", "1.0.0", "t0"))
	agent := f.seedAgent(t, "org-a")
	ctx := t.Context()
	deleting, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = deleting.Rollback(ctx) }()
	// Hold the same app lock and state change as SoftDelete before enabling begins.
	_, err = deleting.Exec(ctx, `UPDATE apps SET deleted_at = now() WHERE id = $1`, app.App.ID)
	require.NoError(t, err)
	results := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		results <- f.do(http.MethodPut, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{app.SourceID}}, f.headers)
	}()
	var res *httptest.ResponseRecorder
	require.Eventually(t, func() bool {
		select {
		case res = <-results:
			return true
		default:
		}
		var waiting int
		err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		return err == nil && waiting > 0
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, deleting.Commit(ctx))
	if res == nil {
		res = <-results
	}
	require.Equal(t, http.StatusNotFound, res.Code, res.Body.String())
	requireErrorCode(t, res, "APP_NOT_FOUND")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM agent_tool_sources WHERE agent_id = $1`, agent))
}
