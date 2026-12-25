# MCP model

## Purpose
Domain types of an MCP server and the rules that need no I/O: field validation, the merged-state check of a patch, and the model-visible tool name.

## Entry points
- `OAuthMetadata`, `OAuthClient`, `OAuthClientPatch` (`oauth.go`, 3b.4-1): what discovery learned, the stored client (`NeedsClient`) and the write-only PATCH fields.
- `RefreshCandidate` (`refresh_candidate.go`): trusted database tenant and server ID for the worker's cross-tenant candidate read.
- `Server`, `ServerInput`, `ServerPatch`, `AuthKind` (`none|header|oauth`), `Status` (`unknown|ok|unreachable|auth_required|error`) (`server.go`).
- `NormalizeInput`, `Server.Apply` (patch merged onto the stored server; reports whether the endpoint or credentials changed, which resets `status` to `unknown`), `ValidateHeaderName`, `ValidateURLShape`.
- `ModelToolName(slug, toolName, taken)` (`naming.go`): `mcp_<slug>_<tool>`, R3. `ModelToolNames(slug, names)` (`tool.go`) names every tool of one server in byte order, so a list and a PATCH settle a collision the same way.
- `IsServerDown` (R8: the failures that drop a server from the rest of a run).
- `DefaultPolicy` (R5), `StatusForError` (probe failure → status and catalog code), `TestResult`, `ServerDetail`, `StatusUpdate` (`tool.go`).

## Dependencies
- Uses: `internal/errors`, `customapp/model` (`Policy`, `ToolView`), `platform/mcpx` (`Transport`, `ToolAnnotations`), `platform/outbound` (`IsSupportedScheme`)
- Used by: `mcp/service`, `mcp/repository`, `mcp/dto`

## Run & test
```bash
cd backend-core
go test ./internal/mcp/model -count=1
```

## Conventions
- The table allows a header name exactly when `auth_kind='header'`, so a patch is validated as the merged state: moving to another kind drops the name, moving to `header` needs one.
- Header names are token characters, at most 64, never `Host`, `Cookie`, `Content-Length`, `Transfer-Encoding`, `Connection` or `Mcp-Session-Id` (compared case-insensitively).
- `ModelToolName` sanitizes (lower-case, `[a-z0-9_]`, runs collapsed, ends trimmed); an empty result, a name over 64 characters or a name already in `taken` is cut and suffixed with `_` plus the first 6 hex of sha256 of the original name. `taken` is read, never written.
- The SSRF policy is not here: it needs the configured allowlist and lives in the service.
- `OAuthState`, `OAuthToken`, `OAuthTokenSet`, `AuthorizationRequest`, `TokenExchange`, `OAuthCallback` (`oauth.go`, 3b.4-2): the pending authorization, the stored token references, what a token endpoint answered and the inputs of the authorization URL, the code exchange and the callback.
- `TokenRefresh` and `OAuthToken.Expired/NeedsRefresh` (`oauth.go`, 3b.4-3): the refresh request and the expiry rules the OAuth service applies.
