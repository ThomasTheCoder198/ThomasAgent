package integration

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

func googleOAuthCallback(state, code string) googlemodel.OAuthCallback {
	return googlemodel.OAuthCallback{State: state, Code: code}
}

func requireGoogleCode(t *testing.T, err error, want errors.Code) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, want, errors.CodeOf(err), err.Error())
}

func (f *googleFixture) requireNoSecretsInLogs(t *testing.T) {
	t.Helper()
	for _, secret := range []string{googleAccessOne, googleRefreshOne, "synthetic-access-2", "client-secret", f.google.lastVerif} {
		if secret != "" {
			require.NotContains(t, f.logs.String(), secret)
		}
	}
}

func TestGoogleStart_StoresStateAndPKCE(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	authURL, err := f.auth.Start(f.ctx(googleOrg))
	require.NoError(t, err)
	q := mustQuery(t, authURL)
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, "offline", q.Get("access_type"))
	require.Equal(t, "client", q.Get("client_id"))
	require.Contains(t, q.Get("scope"), "drive.file")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM google_oauth_states WHERE state = $1 AND tenant_id = $2`, q.Get("state"), googleOrg))
	var cipherText []byte
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT s.ciphertext FROM secrets s JOIN google_oauth_states g ON g.code_verifier_secret_id = s.id WHERE g.state = $1`, q.Get("state")).Scan(&cipherText))
	require.NotEmpty(t, cipherText, "the verifier waits in the vault, encrypted")
	f.requireNoSecretsInLogs(t)
}

func mustQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	parsed, err := url.Parse(raw)
	require.NoError(t, err)
	return parsed.Query()
}

func TestGoogleCallback_SealsTokensAndEmail(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	authURL, err := f.auth.Start(f.ctx(googleOrg))
	require.NoError(t, err)
	state := mustQuery(t, authURL).Get("state")
	require.NoError(t, f.auth.Callback(f.callbackCtx(), googleOAuthCallback(state, "code")))

	require.NotEmpty(t, f.google.lastVerif, "the PKCE verifier reached the token endpoint")
	require.Equal(t, oauth2.S256ChallengeFromVerifier(f.google.lastVerif), mustQuery(t, authURL).Get("code_challenge"))
	var email, status string
	var access, refresh uuid.UUID
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT email, status, access_secret_id, refresh_secret_id FROM google_connections WHERE tenant_id = $1`, googleOrg).Scan(&email, &status, &access, &refresh))
	require.Equal(t, "operator@example.test", email)
	require.Equal(t, "connected", status)
	for _, id := range []uuid.UUID{access, refresh} {
		var cipherText []byte
		require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT ciphertext FROM secrets WHERE id = $1`, id).Scan(&cipherText))
		require.NotContains(t, string(cipherText), "synthetic")
	}
	require.Zero(t, f.count(t, `SELECT count(*) FROM google_oauth_states WHERE state = $1`, state), "the state is single use")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'google.connected'`))
	require.Zero(t, f.count(t, `SELECT count(*) FROM audit_events WHERE metadata::text LIKE '%synthetic%'`))
	token, err := f.auth.AccessToken(f.ctx(googleOrg))
	require.NoError(t, err)
	require.Equal(t, googleAccessOne, token)
	f.requireNoSecretsInLogs(t)
}

func TestGoogleCallback_UnknownOrExpiredStateFails(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	requireGoogleCode(t, f.auth.Callback(f.ctx(googleOrg), googleOAuthCallback("forged", "code")), errors.CodeGoogleOAuthFailed)

	authURL, err := f.auth.Start(f.ctx(googleOrg))
	require.NoError(t, err)
	state := mustQuery(t, authURL).Get("state")
	other := uuid.New()
	_, err = f.pool.Exec(t.Context(), `INSERT INTO users (id, tenant_id, email, password_hash, kind) VALUES ($1, 'default', 'x@test.local', 'x', 'platform_admin')`, other)
	require.NoError(t, err)
	stranger := authmiddleware.WithUser(context.Background(), authmodel.User{ID: other})
	requireGoogleCode(t, f.auth.Callback(stranger, googleOAuthCallback(state, "code")), errors.CodeGoogleOAuthFailed)
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM google_oauth_states WHERE state = $1`, state), "another user's attempt leaves the state alone")

	*f.clock = f.clock.Add(f.cfg.OAuthStateTTL + time.Second)
	requireGoogleCode(t, f.auth.Callback(f.ctx(googleOrg), googleOAuthCallback(state, "code")), errors.CodeGoogleOAuthFailed)
	require.Zero(t, f.count(t, `SELECT count(*) FROM google_oauth_states WHERE state = $1`, state), "an expired state is consumed")
	requireGoogleCode(t, f.auth.Callback(f.ctx(googleOrg), googleOAuthCallback(state, "code")), errors.CodeGoogleOAuthFailed)
	require.Zero(t, f.count(t, `SELECT count(*) FROM google_connections`))
}

func TestAccessToken_RefreshesBeforeExpiry(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.google.setExpiresIn(30) // inside the 60s skew from the start
	f.connect(t, googleOrg)
	token, err := f.auth.AccessToken(f.ctx(googleOrg))
	require.NoError(t, err)
	require.Equal(t, "synthetic-access-2", token)
	require.Equal(t, 1, f.google.refreshCount())
	again, err := f.auth.AccessToken(f.ctx(googleOrg))
	require.NoError(t, err)
	require.Equal(t, token, again)
	require.Equal(t, 1, f.google.refreshCount(), "a fresh token is not refreshed again")
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, googleOrg), "the replaced access secret left the vault")
	f.requireNoSecretsInLogs(t)
}

func TestAccessToken_InvalidGrantRevokes(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.google.setExpiresIn(30)
	f.connect(t, googleOrg)
	f.google.set(googleDocID, driveFile{Name: "Doc", MIME: docMIME, Modified: time.Now()})
	f.google.setRefreshFail(true)
	_, err := f.auth.AccessToken(f.ctx(googleOrg))
	requireGoogleCode(t, err, errors.CodeGoogleAuthRequired)
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM google_connections WHERE status = 'revoked'`))
	_, err = f.auth.AccessToken(f.ctx(googleOrg))
	requireGoogleCode(t, err, errors.CodeGoogleAuthRequired)
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'google.revoked'`), "the second call does not touch Google again")
	view, err := f.auth.Connection(f.ctx(googleOrg))
	require.NoError(t, err)
	require.Equal(t, googlemodel.ConnectionRevoked, view.Status)
	f.requireNoSecretsInLogs(t)
}

func TestDisconnect_RevokesAndDeletesSecrets(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	_, err := f.auth.Start(f.ctx(googleOrg)) // a pending authorization goes too
	require.NoError(t, err)
	require.NoError(t, f.auth.Disconnect(f.ctx(googleOrg)))
	require.Equal(t, []string{googleRefreshOne}, f.google.revoked, "Google is told to forget the refresh token")
	require.Zero(t, f.count(t, `SELECT count(*) FROM google_connections`))
	require.Zero(t, f.count(t, `SELECT count(*) FROM google_oauth_states`))
	require.Zero(t, f.count(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, googleOrg))
	require.NoError(t, f.auth.Disconnect(f.ctx(googleOrg)), "disconnecting twice is fine")
	_, err = f.auth.AccessToken(f.ctx(googleOrg))
	requireGoogleCode(t, err, errors.CodeGoogleNotConnected)
	f.requireNoSecretsInLogs(t)
}

func TestGoogleRoutes_DisabledWithoutClientID(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{unconfigured: true})
	res := send(f.router, http.MethodPost, "/api/v1/orgs/org-a/google/oauth/start", "", nil)
	require.Equal(t, http.StatusConflict, res.Code, res.Body.String())
	require.Contains(t, res.Body.String(), "GOOGLE_NOT_CONNECTED")
	require.Contains(t, res.Body.String(), "google_not_configured")
	res = send(f.router, http.MethodGet, "/api/v1/orgs/org-a/google/connection", "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	data := dataOf(t, res)
	require.Equal(t, false, data["configured"])
	require.Equal(t, "none", data["status"])
	res = send(f.router, http.MethodGet, "/api/v1/orgs/org-a/google/picker-config", "", nil)
	require.Equal(t, http.StatusConflict, res.Code)
}

func TestGoogleRoutes_CallbackRedirectsToThePopupPage(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	res := send(f.router, http.MethodPost, "/api/v1/orgs/org-a/google/oauth/start", "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	state := mustQuery(t, dataOf(t, res)["authorizationUrl"].(string)).Get("state")

	res = send(f.router, http.MethodGet, "/api/v1/google/oauth/callback?state="+state+"&code=c", "", nil)
	require.Equal(t, http.StatusFound, res.Code, res.Body.String())
	require.Equal(t, googleConnected+"?status=connected", res.Header().Get("Location"))

	res = send(f.router, http.MethodGet, "/api/v1/google/oauth/callback?state=forged&code=c", "", nil)
	require.Equal(t, http.StatusFound, res.Code)
	require.Equal(t, googleConnected+"?code=GOOGLE_OAUTH_FAILED&status=error", res.Header().Get("Location"))

	res = send(f.router, http.MethodGet, "/api/v1/orgs/org-a/google/picker-config", "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	picker := dataOf(t, res)
	require.Equal(t, googleAccessOne, picker["accessToken"])
	require.Equal(t, "picker-key", picker["apiKey"])
	require.NotContains(t, res.Body.String(), googleRefreshOne)
	res = send(f.router, http.MethodDelete, "/api/v1/orgs/org-a/google/connection", "", nil)
	require.Equal(t, http.StatusNoContent, res.Code)
}

// --- KB sources (5.4-2) ---

func (f *googleFixture) addDoc(t *testing.T, id, name, mime string) (googlemodel.KBSource, error) {
	t.Helper()
	f.google.set(id, driveFile{Name: name, MIME: mime, Modified: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)})
	return f.sources.Add(f.ctx(googleOrg), f.kb, id)
}

func TestAddSource_ImportsADocAsMarkdown(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	source, err := f.addDoc(t, googleDocID, "Chính sách", docMIME)
	require.NoError(t, err)
	require.Equal(t, googlemodel.SourceReady, source.Status)
	require.NotNil(t, source.FileID)
	require.Equal(t, googlemodel.KindGoogleDoc, source.Kind)
	calls := f.importCalls()
	require.Len(t, calls, 1)
	body := f.importBody(t, calls[0])
	require.Equal(t, "md", body["extension"])
	require.Equal(t, googleAccessOne, body["accessToken"])
	require.Contains(t, body["sourceUrl"], "mimeType=text%2Fmarkdown")
	require.NotContains(t, body["sourceUrl"], googleAccessOne, "the export URL carries no token")
	require.Equal(t, f.kb.String(), calls[0].claims["kb"])
	require.Equal(t, googleOrg, calls[0].claims["oid"])
	f.requireNoSecretsInLogs(t)
	require.Zero(t, f.count(t, `SELECT count(*) FROM audit_events WHERE metadata::text LIKE '%synthetic%'`))
}

func TestAddSource_ImportsASheetAsXLSX(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	source, err := f.addDoc(t, googleSheetID, "Bảng giá", sheetMIME)
	require.NoError(t, err)
	require.Equal(t, googlemodel.KindGoogleSheet, source.Kind)
	require.Equal(t, "xlsx", f.importBody(t, f.importCalls()[0])["extension"])
}

func TestAddSource_RefusesOtherMimeTypes(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	_, err := f.addDoc(t, googleSlidesID, "Slides", slidesMIME)
	requireGoogleCode(t, err, errors.CodeGoogleFileNotSupported)
	require.Empty(t, f.importCalls())
	require.Zero(t, f.count(t, `SELECT count(*) FROM kb_sources`))
	res := send(f.router, http.MethodPost, "/api/v1/orgs/org-a/knowledge-bases/"+f.kb.String()+"/sources", `{"driveFileId":"slides-1"}`, nil)
	require.Equal(t, http.StatusUnprocessableEntity, res.Code, res.Body.String())
}

func TestAddSource_DuplicateIs409(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	_, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	path := "/api/v1/orgs/org-a/knowledge-bases/" + f.kb.String() + "/sources"
	res := send(f.router, http.MethodPost, path, `{"driveFileId":"doc-1"}`, nil)
	require.Equal(t, http.StatusConflict, res.Code, res.Body.String())
	require.Contains(t, res.Body.String(), "KB_SOURCE_CONFLICT")
	require.Len(t, f.importCalls(), 1, "the second add is refused before any import is paid for")
	res = send(f.router, http.MethodPost, path, `{}`, nil)
	require.Equal(t, http.StatusBadRequest, res.Code)
}

func TestAddSource_FailedImportLeavesNoSource(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	f.ragx.setResponder(ragxError(http.StatusNotFound, "KB_NOT_FOUND"))
	_, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.Error(t, err)
	require.Zero(t, f.count(t, `SELECT count(*) FROM kb_sources`), "the operator can retry")
}

func TestAddSource_NeedsAConnection(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	_, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	requireGoogleCode(t, err, errors.CodeGoogleNotConnected)
}

func TestDeleteSource_KeepsTheKBFile(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	source, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	before := len(f.ragx.calls())
	path := "/api/v1/orgs/org-a/knowledge-bases/" + f.kb.String() + "/sources/" + source.ID.String()
	require.Equal(t, http.StatusNoContent, send(f.router, http.MethodDelete, path, "", nil).Code)
	require.Equal(t, before, len(f.ragx.calls()), "ragx is not asked to delete the file")
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodDelete, path, "", nil).Code)
	page, err := f.sources.List(f.ctx(googleOrg), f.kb, pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Empty(t, page.Items)
}

func TestSources_AreTenantScoped(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	source, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	page, err := f.sources.List(f.ctx("org-b"), f.kb, pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Empty(t, page.Items)
	requireGoogleCode(t, f.sources.Delete(f.ctx("org-b"), f.kb, source.ID), errors.CodeKbSourceNotFound)
	requireGoogleCode(t, f.sources.Sync(f.ctx("org-b"), f.kb, source.ID), errors.CodeKbSourceNotFound)
	requireGoogleCode(t, f.sources.Delete(f.ctx(googleOrg), uuid.New(), source.ID), errors.CodeKbSourceNotFound)
}

// --- periodic sync (5.4-3) ---

func (f *googleFixture) modify(id string, modified time.Time) {
	f.google.mu.Lock()
	defer f.google.mu.Unlock()
	file := f.google.files[id]
	file.Modified = modified
	f.google.files[id] = file
}

func TestSync_UnchangedModifiedTimeDoesNothing(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	_, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	imported, err := f.sync.SyncDue(f.ctx(googleOrg))
	require.NoError(t, err)
	require.Zero(t, imported)
	require.Len(t, f.importCalls(), 1)
}

func TestSync_ChangedFileImportsANewVersion(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	source, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	changed := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	f.modify(googleDocID, changed)
	imported, err := f.sync.SyncDue(context.Background()) // the job has no tenant: it scopes each source itself
	require.NoError(t, err)
	require.EqualValues(t, 1, imported)
	calls := f.importCalls()
	require.Len(t, calls, 2)
	require.Equal(t, f.importBody(t, calls[0])["name"], f.importBody(t, calls[1])["name"], "same name: ragx makes it the next version")
	var modified time.Time
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT modified_time FROM kb_sources WHERE id = $1`, source.ID).Scan(&modified))
	require.True(t, modified.Equal(changed))
	require.True(t, strings.HasPrefix(calls[1].header.Get("X-Request-Id"), "job_"), "a job's import is signed with a job request id")
	f.requireNoSecretsInLogs(t)
}

func TestSync_RevokedTokenStopsAndFlags(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.google.setExpiresIn(30)
	f.connect(t, googleOrg)
	_, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	_, err = f.addDoc(t, googleSheetID, "Sheet", sheetMIME)
	require.NoError(t, err)
	f.google.setRefreshFail(true)
	*f.clock = f.clock.Add(2 * time.Hour) // the stored token is long expired
	imported, err := f.sync.SyncDue(context.Background())
	require.NoError(t, err)
	require.Zero(t, imported)
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM kb_sources WHERE status = 'auth_required' AND error_code = 'GOOGLE_AUTH_REQUIRED'`))
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM google_connections WHERE status = 'revoked'`))
	// No retry storm: flagged sources are not candidates, so a second run never calls Google.
	refreshes := f.google.refreshCount()
	imported, err = f.sync.SyncDue(context.Background())
	require.NoError(t, err)
	require.Zero(t, imported)
	require.Equal(t, refreshes, f.google.refreshCount())
	// Reconnecting brings the sources back.
	f.google.setRefreshFail(false)
	f.google.setExpiresIn(3600)
	f.connect(t, googleOrg)
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM kb_sources WHERE status = 'ready' AND error_code IS NULL`))
	f.requireNoSecretsInLogs(t)
}

func TestSync_DriveRejectingAValidLookingTokenRevokesTheConnection(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	_, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	f.google.setDriveStatus(http.StatusUnauthorized) // the stored token is unexpired locally, Google refuses it
	imported, err := f.sync.SyncDue(context.Background())
	require.NoError(t, err)
	require.Zero(t, imported)
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM google_connections WHERE status = 'revoked'`))
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM kb_sources WHERE status = 'auth_required' AND error_code = 'GOOGLE_AUTH_REQUIRED'`))
	view, err := f.auth.Connection(f.ctx(googleOrg))
	require.NoError(t, err)
	require.Equal(t, googlemodel.ConnectionRevoked, view.Status)
	_, err = f.auth.PickerConfig(f.ctx(googleOrg))
	requireGoogleCode(t, err, errors.CodeGoogleAuthRequired)
	f.requireNoSecretsInLogs(t)
}

func TestAddSource_DriveRejectingTheTokenRevokesTheConnection(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	f.google.set(googleDocID, driveFile{Name: "Doc", MIME: docMIME, Modified: time.Now()})
	f.google.setDriveStatus(http.StatusUnauthorized)
	_, err := f.sources.Add(f.ctx(googleOrg), f.kb, googleDocID)
	requireGoogleCode(t, err, errors.CodeGoogleAuthRequired)
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM google_connections WHERE status = 'revoked'`))
	_, err = f.auth.PickerConfig(f.ctx(googleOrg))
	requireGoogleCode(t, err, errors.CodeGoogleAuthRequired)
}

func TestSync_MissingDriveFileFailsTheSource(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	source, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	f.google.mu.Lock()
	delete(f.google.files, googleDocID)
	f.google.mu.Unlock()
	_, err = f.sync.SyncDue(context.Background())
	require.NoError(t, err)
	var status, code string
	var fileID *uuid.UUID
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT status, error_code, file_id FROM kb_sources WHERE id = $1`, source.ID).Scan(&status, &code, &fileID))
	require.Equal(t, "failed", status)
	require.Equal(t, "GOOGLE_FILE_NOT_SUPPORTED", code)
	require.NotNil(t, fileID, "the KB file is kept")
	require.Len(t, f.importCalls(), 1)
}

func TestSync_SkipsDeletingOrgs(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	_, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	f.modify(googleDocID, time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC))
	_, err = f.pool.Exec(t.Context(), `UPDATE organizations SET ragx_status = 'deleting' WHERE id = $1`, googleOrg)
	require.NoError(t, err)
	imported, err := f.sync.SyncDue(context.Background())
	require.NoError(t, err)
	require.Zero(t, imported)
	require.Len(t, f.importCalls(), 1)
}

func TestSync_ManualSyncRoute202(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	source, err := f.addDoc(t, googleDocID, "Doc", docMIME)
	require.NoError(t, err)
	path := "/api/v1/orgs/org-a/knowledge-bases/" + f.kb.String() + "/sources/" + source.ID.String() + "/sync"
	res := send(f.router, http.MethodPost, path, "", nil)
	require.Equal(t, http.StatusAccepted, res.Code, res.Body.String())
	require.Len(t, f.importCalls(), 2, "a manual sync imports even when modifiedTime is unchanged")
	res = send(f.router, http.MethodPost, "/api/v1/orgs/org-a/knowledge-bases/"+f.kb.String()+"/sources/"+uuid.NewString()+"/sync", "", nil)
	require.Equal(t, http.StatusNotFound, res.Code)
}

func TestSync_ImportsOfOneOrgAreSerialized(t *testing.T) {
	f := newGoogleFixture(t, googleOptions{})
	f.connect(t, googleOrg)
	var inFlight, peak int
	var mu = make(chan struct{}, 1)
	f.ragx.setResponder(func(w http.ResponseWriter, r *http.Request) {
		mu <- struct{}{}
		inFlight++
		peak = max(peak, inFlight)
		<-mu
		time.Sleep(100 * time.Millisecond)
		mu <- struct{}{}
		inFlight--
		<-mu
		f.importResponder(w, r)
	})
	done := make(chan error, 2)
	for _, id := range []string{googleDocID, googleSheetID} {
		go func() {
			mime := docMIME
			if id == googleSheetID {
				mime = sheetMIME
			}
			_, err := f.addDoc(t, id, id, mime)
			done <- err
		}()
	}
	require.NoError(t, <-done)
	require.NoError(t, <-done)
	require.Equal(t, 1, peak, "one import at a time per org")
}
