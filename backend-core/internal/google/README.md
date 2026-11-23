# Google Drive integration

## Purpose
One Google connection per org (made by an operator) and the Google Docs and Sheets linked into its Knowledge Bases
(M5 5.4, R11). Core owns the OAuth tokens (vault) and the Drive metadata; ragx downloads the export and ingests it as a
new KB file version. It does not parse documents and never exposes a refresh token.

## Entry points
- `controller.GoogleController`: `GET/DELETE …/google/connection`, `POST …/google/oauth/start`,
  `GET …/google/picker-config`, and the session-only `GET /api/v1/google/oauth/callback` (org from the stored state;
  always redirects to `CORE_GOOGLE_CONNECTED_URL?status=connected` or `?status=error&code=<catalog code>`, an unknown or
  expired state included). The callback is reached through the web origin (`CORE_GOOGLE_REDIRECT_URL`).
- `controller.KBSourceController`: `GET/POST …/knowledge-bases/{kbId}/sources`, `POST …/sources/{id}/sync`,
  `DELETE …/sources/{id}`.
- `service.GoogleAuthService`: `Start`, `Callback`, `Connection`, `Disconnect`, `AccessToken`, `PickerConfig`.
  `AccessToken` refreshes inside `CORE_GOOGLE_REFRESH_SKEW` under a Redis lock; `invalid_grant` marks the connection
  `revoked` and every source `auth_required`; a reconnect puts those sources back to `ready`. A Drive 401 (a token Google
  refuses although its stored expiry has not passed) takes the same road through `RevokeAuthorization`, the one
  operation that records a confirmed loss of access, so `Connection` and `PickerConfig` stop offering the rejected
  token. Drive 403/404 stay `GOOGLE_FILE_NOT_SUPPORTED` (a scope or file problem, not a verdict on the grant). Scope is
  `drive.file` (+ email) with the Google Picker.
- `service.KBSourceService`: `Add` (Doc → `text/markdown`/`md`, Sheet → XLSX, anything else 422
  `GOOGLE_FILE_NOT_SUPPORTED`, same file twice in a KB 409 `KB_SOURCE_CONFLICT`; a failed first import leaves no row),
  `Delete` (the KB file stays), `Sync` (manual: imports even when `modifiedTime` is unchanged; done inside the request, 202).
- `service.SyncService.SyncDue` is the worker job `kb-sources.sync` (`cmd/core/kb_source_sync.go`), registered only when
  `CORE_GOOGLE_CLIENT_ID` and `_SECRET` are set. It compares Drive `modifiedTime` for up to `CORE_GOOGLE_SYNC_BATCH`
  sources, oldest sync first; deleting orgs and `auth_required` sources are skipped; one import at a time per org
  (Redis lock); a missing Drive file marks the source `failed` (`GOOGLE_FILE_NOT_SUPPORTED`) and keeps its KB file; a Drive
  outage changes nothing. Metric `core_google_sync_total{outcome}`.
- `client`: `OAuthClient` (PKCE S256, exchange, refresh, userinfo, revoke) and `DriveClient` (metadata, export URL).

## Dependencies
- Uses: vault (`secrets`), Redis (`redislock`), `internal/platform/ragx` (`Caller.ImportKBFile`, signed `kb:write` +
  `kb` claim), audit, `outbound` (target `google`, no `X-Request-Id`).
- Used by: `cmd/core` (`google.go`, `kb_source_sync.go`, routes).
- Config: `CORE_GOOGLE_*` ([config README](../platform/config/README.md)); secrets only in `.env`.
- Tables: `google_connections`, `google_oauth_states`, `kb_sources` (migration `20261122000003_google.sql`).

## Run & test
```bash
cd backend-core
go test ./internal/google/... ./internal/platform/config ./internal/platform/metrics -count=1
# Docker Desktop + testcontainers env (docs/superpowers/handoffs/owner-rules.md):
go test ./tests/integration -run "TestGoogle|TestAddSource|TestDeleteSource|TestSources_|TestSync_|TestAccessToken_|TestDisconnect_" -count=1 -p 1
```
No live Google: a fake token/userinfo/revoke/Drive server and a fake ragx.

## Conventions
- Tokens and URLs carrying them never reach logs, audit rows or error details (log-capture tests). The access token goes
  to ragx only in the JSON body of the import; the export URL carries none.
- A Drive 5xx/429/network error is `DEPENDENCY_TIMEOUT` (retryable), never "file not supported".
- `kb_sources.status` is `ready` once ragx accepted the import (202, file pending); ragx owns indexing progress.

## Common failures
- `GOOGLE_NOT_CONNECTED` with `details.reason = google_not_configured` → no OAuth client in `.env`;
  `google_picker_not_configured` → `CORE_GOOGLE_PICKER_API_KEY` / `_APP_ID` missing.
- Sources stuck in `auth_required` → the operator must reconnect Google (Settings → org → Google Drive).
