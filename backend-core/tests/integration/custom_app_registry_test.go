package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const appsPath = "/apps"

func appPath(app appDetail) string { return appsPath + "/" + app.App.ID }

func activatePath(app appDetail, version string) string {
	return appPath(app) + "/versions/" + app.versionID(version) + "/activate"
}

func storedToolPolicies(t *testing.T, f *customAppFixture, appID string) map[string]string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT t.name, t.policy FROM tools t JOIN tool_sources s ON s.id = t.source_id WHERE s.app_id = $1`, appID)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, policy string
		require.NoError(t, rows.Scan(&name, &policy))
		out[name] = policy
	}
	require.NoError(t, rows.Err())
	return out
}

// The rows behind an upload: app, one source, the tools with their default policies, the version with the stored
// manifest, and the audit trail written by the signed-in owner (Step 12 evidence, as a test).
func TestCustomAppHTTP_UploadStoresRowsAndAuditTrail(t *testing.T) {
	f := newCustomAppFixture(t)
	app := decodeData[appDetail](t, f.post(t, "org-a", appsPath, map[string]any{"manifest": sampleManifest("1.0.0")}))
	require.Equal(t, "sample", app.App.Slug)
	require.NotNil(t, app.App.ActiveVersionID, "the first version is activated")
	require.Len(t, app.Versions, 1)
	require.True(t, app.Versions[0].Active)
	require.Len(t, app.Tools, 2)

	byName := map[string]int{}
	for i, tool := range app.Tools {
		byName[tool.Name] = i
		require.True(t, tool.InActiveVersion)
		require.False(t, tool.Public, "public is the operator's switch and starts off")
	}
	echo, note := app.Tools[byName["echo_time"]], app.Tools[byName["create_note"]]
	require.Equal(t, "app_sample_echo_time", echo.ModelName)
	require.Equal(t, "auto", echo.Policy, "readOnly defaults to auto (OD-2)")
	require.True(t, echo.ManifestPublic)
	require.True(t, echo.Idempotent, "idempotent defaults to readOnly")
	require.Equal(t, "ask", note.Policy)
	require.False(t, note.ManifestPublic)
	require.Equal(t, "skip", note.FailureMode)
	require.Equal(t, map[string]string{"echo_time": "auto", "create_note": "ask"}, storedToolPolicies(t, f, app.App.ID))

	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE app_id = $1 AND kind = 'app'`, app.App.ID))
	var sourceID string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT id::text FROM tool_sources WHERE app_id = $1`, app.App.ID).Scan(&sourceID))
	require.Equal(t, sourceID, app.SourceID)
	var baseURL, sha string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT base_url, manifest_sha256 FROM app_versions WHERE app_id = $1`, app.App.ID).Scan(&baseURL, &sha))
	require.Equal(t, "http://sample-app:8100", baseURL)
	require.Equal(t, sha, app.Versions[0].SHA256)

	// UUIDs are random and both events share a transaction timestamp; service tests pin call order.
	rows, err := f.pool.Query(t.Context(), `SELECT action, actor, target_type FROM audit_events WHERE tenant_id = $1 AND action LIKE 'app.%' ORDER BY action DESC`, f.orgs["org-a"])
	require.NoError(t, err)
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action, actor, target string
		require.NoError(t, rows.Scan(&action, &actor, &target))
		require.Equal(t, "user:"+f.ownerID.String(), actor)
		require.Equal(t, "app", target)
		actions = append(actions, action)
	}
	require.Equal(t, []string{"app.version.uploaded", "app.version.activated"}, actions)

	summaries := decodeData[[]appSummary](t, f.get(t, "org-a", appsPath))
	require.Equal(t, []appSummary{{ID: app.App.ID, Slug: "sample", ActiveVersion: "1.0.0", ToolCount: 2}}, summaries)
	require.JSONEq(t, `[]`, string(rawDataOf(t, f.get(t, "org-b", appsPath))), "an org without apps lists []")
}

// Review Focus 5: a fingerprint is compared as stored against as stored, so a rollback never reads a phantom change,
// and activation never widens a policy.
func TestCustomAppHTTP_RollbackKeepsFingerprintsAndNeverWidensPolicy(t *testing.T) {
	f := newCustomAppFixture(t)
	app := decodeData[appDetail](t, f.post(t, "org-a", appsPath, map[string]any{"manifest": sampleManifest("1.0.0")}))
	fingerprint := func() map[string]string {
		rows, err := f.pool.Query(t.Context(), `SELECT t.name, t.fingerprint FROM tools t JOIN tool_sources s ON s.id = t.source_id WHERE s.app_id = $1`, app.App.ID)
		require.NoError(t, err)
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var name, value string
			require.NoError(t, rows.Scan(&name, &value))
			out[name] = value
		}
		return out
	}
	original := fingerprint()

	// The fingerprint of a definition reloaded from the stored jsonb equals the one computed at upload.
	var stored []byte
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT manifest FROM app_versions WHERE app_id = $1`, app.App.ID).Scan(&stored))
	var manifest appmodel.Manifest
	require.NoError(t, json.Unmarshal(stored, &manifest))
	for _, def := range manifest.Tools {
		got, err := appmodel.Fingerprint(def)
		require.NoError(t, err)
		require.Equal(t, original[def.Name], got, def.Name)
	}

	// 2.0.0 makes echo_time stateful: auto → ask, audited. Rolling back to 1.0.0 keeps ask.
	changed := strings.Replace(sampleManifest("2.0.0"), "    readOnly: true\n", "", 1)
	v2 := decodeData[appDetail](t, f.post(t, "org-a", appsPath, map[string]any{"manifest": changed, "activate": true}))
	require.Equal(t, "ask", storedToolPolicies(t, f, app.App.ID)["echo_time"])
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.policy.changed' AND tenant_id = $1`, f.orgs["org-a"]))
	require.NotEqual(t, original["echo_time"], fingerprint()["echo_time"])
	require.Equal(t, original["create_note"], fingerprint()["create_note"], "an untouched tool keeps its fingerprint")

	res := f.post(t, "org-a", activatePath(v2, "1.0.0"), nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, "ask", storedToolPolicies(t, f, app.App.ID)["echo_time"], "a rollback never makes a policy more permissive")
	require.Equal(t, original, fingerprint(), "the stored fingerprints follow the active version")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.policy.changed' AND tenant_id = $1`, f.orgs["org-a"]),
		"the rollback changed nothing to audit")
	rolledBack := decodeData[appDetail](t, res)
	require.True(t, rolledBack.Versions[len(rolledBack.Versions)-1].Active, "1.0.0 is the oldest version and is active again")
}

func TestCustomAppHTTP_RejectsForeignVersionsBadIDsAndHugeBodies(t *testing.T) {
	f := newCustomAppFixture(t)
	one := decodeData[appDetail](t, f.post(t, "org-a", appsPath, map[string]any{"manifest": sampleManifest("1.0.0")}))
	other := strings.Replace(sampleManifest("1.0.0"), "id: sample\n", "id: other\n", 1)
	two := decodeData[appDetail](t, f.post(t, "org-a", appsPath, map[string]any{"manifest": other}))
	require.NotEqual(t, one.App.ID, two.App.ID)

	res := f.post(t, "org-a", appPath(one)+"/versions/"+two.versionID("1.0.0")+"/activate", nil)
	require.Equal(t, http.StatusNotFound, res.Code, "another app's version is not this app's")
	requireErrorCode(t, res, "APP_VERSION_NOT_FOUND")
	res = f.post(t, "org-a", appPath(one)+"/versions/"+uuid.NewString()+"/activate", nil)
	requireErrorCode(t, res, "APP_VERSION_NOT_FOUND")
	res = f.post(t, "org-a", appPath(one)+"/versions/not-a-uuid/activate", nil)
	requireErrorCode(t, res, "APP_VERSION_NOT_FOUND")
	res = f.get(t, "org-a", appsPath+"/not-a-uuid")
	require.Equal(t, http.StatusNotFound, res.Code)
	requireErrorCode(t, res, "APP_NOT_FOUND")
	requireErrorCode(t, f.get(t, "org-a", appsPath+"/"+uuid.NewString()), "APP_NOT_FOUND")

	huge := strings.Repeat("# padding\n", customAppManifestMax/len("# padding\n")+1000) + sampleManifest("9.9.9")
	res = f.post(t, "org-a", appsPath, map[string]any{"manifest": huge})
	require.Equal(t, http.StatusRequestEntityTooLarge, res.Code)
	requireErrorCode(t, res, "PAYLOAD_TOO_LARGE")
	res = f.post(t, "org-a", appsPath, map[string]any{"manifest": sampleManifest("1.0.0"), "unknown": true})
	require.Equal(t, http.StatusBadRequest, res.Code, "the request body is closed")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM app_versions WHERE app_id = $1`, one.App.ID), "nothing was stored by a refused request")
}

// A deleted app is hidden and leaves every Agent, but its versions and tool rows stay; its slug starts a new app.
func TestCustomAppHTTP_DeleteDetachesAgentsAndFreesTheSlug(t *testing.T) {
	f := newCustomAppFixture(t)
	orgA := f.orgs["org-a"]
	app := decodeData[appDetail](t, f.post(t, "org-a", appsPath, map[string]any{"manifest": sampleManifest("1.0.0")}))
	agentID := uuid.New()
	_, err := f.pool.Exec(t.Context(), `INSERT INTO agents (id, tenant_id, name, kb_id) VALUES ($1, $2, 'A', $3)`, agentID, orgA, uuid.New())
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), `INSERT INTO agent_tool_sources (tenant_id, agent_id, source_id) VALUES ($1, $2, $3)`, orgA, agentID, app.SourceID)
	require.NoError(t, err)

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", appPath(app)).Code)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM agent_tool_sources`))
	require.Equal(t, 2, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1`, app.SourceID), "tool rows stay for the audit trail")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM app_versions WHERE app_id = $1`, app.App.ID))
	require.Equal(t, http.StatusNotFound, f.delete(t, "org-a", appPath(app)).Code, "a second delete is not found")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM audit_events WHERE action = 'app.deleted' AND target_id = $1`, app.App.ID))

	again := f.post(t, "org-a", appsPath, map[string]any{"manifest": sampleManifest("1.0.0")})
	require.Equal(t, http.StatusCreated, again.Code, "the slug of a deleted app is free")
	require.NotEqual(t, app.App.ID, decodeData[appDetail](t, again).App.ID)
}

// The service looks the slug up first; the unique index answers the race it cannot see (Review Focus 4).
func TestCustomAppRepo_ALiveDuplicateSlugIsTakenAndTenantsAreSeparate(t *testing.T) {
	f := newCustomAppFixture(t)
	repo := customapprepository.NewAppRepo()
	ctxA, ctxB := orgContext(f.orgs["org-a"]), orgContext(f.orgs["org-b"])
	first := appmodel.App{ID: uuid.New(), Slug: "dup", Name: "One"}
	_, err := repo.Insert(ctxA, f.pool, first)
	require.NoError(t, err)

	_, err = repo.Insert(ctxA, f.pool, appmodel.App{ID: uuid.New(), Slug: "dup", Name: "Two"})
	require.Equal(t, errors.CodeConflict, errors.CodeOf(err))
	fields := errors.ToAppError(err).Details["fields"].([]map[string]string)
	require.Equal(t, []map[string]string{{"field": "id", "code": "TAKEN"}}, fields)

	_, err = repo.Insert(ctxB, f.pool, appmodel.App{ID: uuid.New(), Slug: "dup", Name: "Other org"})
	require.NoError(t, err, "the same slug in another org is another app")

	_, err = repo.FindLiveBySlug(context.Background(), f.pool, "dup")
	require.ErrorIs(t, err, errors.ErrMissingTenant, "no tenant in ctx, no query")
}

func TestCustomAppRepo_UpsertCannotChangeAnotherTenantTool(t *testing.T) {
	f := newCustomAppFixture(t)
	app := decodeData[appDetail](t, f.post(t, "org-b", appsPath, map[string]any{"manifest": sampleManifest("1.0.0")}))
	repo := customapprepository.NewToolRepo()
	ctxB := orgContext(f.orgs["org-b"])
	original, err := repo.Get(ctxB, f.pool, uuid.MustParse(app.Tools[0].ID))
	require.NoError(t, err)
	foreign := original
	foreign.ID = uuid.New()
	foreign.Policy = appmodel.PolicyOff
	foreign.Public = true
	foreign.Fingerprint = "foreign fingerprint"
	_, err = repo.Upsert(orgContext(f.orgs["org-a"]), f.pool, foreign)
	require.ErrorIs(t, err, errors.ErrToolNotFound)
	stored, err := repo.Get(ctxB, f.pool, original.ID)
	require.NoError(t, err)
	require.Equal(t, original, stored)

	updated, err := repo.Upsert(ctxB, f.pool, foreign)
	require.NoError(t, err)
	require.Equal(t, original.ID, updated.ID, "an owned tool keeps its identity")
	require.Equal(t, appmodel.PolicyOff, updated.Policy)
}

// SourceOfTool is what a closed approval's audit row uses to name the App behind a tool (R20): the live App, its active
// version and the manifest tool name; nothing for another org's tool or after the App is deleted.
func TestCustomAppRepo_SourceOfToolNamesTheLiveAppOnlyInItsOwnOrg(t *testing.T) {
	f := newCustomAppFixture(t)
	app := f.upload(t, "org-a", sampleManifest("1.0.0"))
	repo := customapprepository.NewToolRepo()
	tool := uuid.MustParse(app.toolID("create_note"))

	ref, found, err := repo.SourceOfTool(orgContext(f.orgs["org-a"]), f.pool, tool)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, app.App.ID, ref.AppID.String())
	require.Equal(t, "1.0.0", ref.AppVersion)
	require.Equal(t, "create_note", ref.ToolName)

	_, found, err = repo.SourceOfTool(orgContext(f.orgs["org-b"]), f.pool, tool)
	require.NoError(t, err)
	require.False(t, found, "another org's tool id names nothing")

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", appPath(app)).Code)
	_, found, err = repo.SourceOfTool(orgContext(f.orgs["org-a"]), f.pool, tool)
	require.NoError(t, err)
	require.False(t, found, "a deleted App is not named")
}
