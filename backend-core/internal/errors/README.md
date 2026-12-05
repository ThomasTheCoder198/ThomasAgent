# errors

## Purpose
Owns the Go application's centralized error definitions and per-call errors.
Codes, HTTP statuses, retryability and VI/EN messages come from `contracts/errors.yaml`.
HTTP serialization and boundary logging belong to `platform/httpx` and callers.

## Entry points
- `FieldError`, `FieldCodeRequired` and `FieldCodeInvalid` supply validation field details without submitted values. `FieldErrors` reports several `{field, code}` pairs in the same details shape (the manifest validator returns every field of a failing stage at once). `FieldConflict` and `FieldCodeTaken` report a unique value that already exists (`CONFLICT` with the same details shape). The Custom App manifest and tool-settings codes (`FieldCodeNotClosed`, `FieldCodeRemoteRef`, `FieldCodeScopeKey`, `FieldCodeTooDeep`, `FieldCodeTooLarge`, `FieldCodeDuplicate`, `FieldCodeURLNotAllowed`, `FieldCodeNotPublicInManifest`, `FieldCodeTooManyTools`, `FieldCodeApprovalMissing`, `FieldCodeNotSupportedForSource`) are field-level only, not catalog codes.
- Generated `errors.go`: `ErrNotFound`, other named errors, `Code` constants and `LookupDefinition`.
- `ErrAppCallInvalid` is the internal cause of a Custom App caller bug (invalid request id, invalid idempotency key or org/context mismatch); the client returns it under `ErrInternalError` before sending anything.
- `internal_causes.go`: internal causes for vault, tenant, App-token signing and HTTP stream/decoder operations. `ErrRunParked` (3a.3-2; the loop's signal that a run waits for a tool approval, never an outcome of its own), `ErrEval*` (M6 6.1-5) are the causes of `core eval` (judge not configured or not independent, budget refused, truncated stream, setup incomplete, usage, not set up, missing credentials, changed set); the subcommand prints them, none is an HTTP code, and a refusal carries its reason in the wrapped message (`fmt.Errorf("%w: reason", ErrEvalBudgetRefused)`). These are not public HTTP codes; a boundary normalizes them to a catalog error.
- Identity/LLM provider definitions include authentication, provider/model lookup, capability, synchronization, and conflict errors. `INTERNAL_TOKEN_INVALID` is registered but currently unused (the `/internal` service-token route was removed in M1.2).
- External tools (M3b): `MCP_SERVER_NOT_FOUND`, `MCP_SERVER_SLUG_TAKEN`, `MCP_UNAVAILABLE`, `MCP_AUTH_REQUIRED`, `MCP_DESTINATION_REJECTED`, `MCP_TOOL_FAILED`, `MCP_RESPONSE_INVALID`, `MCP_OAUTH_FAILED`, `COMPOSIO_NOT_CONFIGURED`, `COMPOSIO_UNAVAILABLE`, `COMPOSIO_REJECTED` and `TOOL_NEEDS_REVIEW`. The generator spells the `MCP` and `OAuth` words in Go casing (`ErrMCPOAuthFailed`).
- Public widget (M7): `WIDGET_NOT_FOUND`, `WIDGET_ORIGIN_NOT_ALLOWED`, `WIDGET_ORIGIN_INVALID`, `WIDGET_ALREADY_EXISTS`, `WIDGET_BUDGET_EXCEEDED` (details `scope`: platform, org, widget or visitor), `VISITOR_TOKEN_INVALID`, `VISITOR_IDENTITY_REQUIRED`, `VISITOR_NOT_FOUND` and `VISITOR_RUN_IN_PROGRESS`. The visitor-facing messages are polite and name no internals.
- `ErrorDefinition`: explicit `HTTPStatus`, `Retryable`, `MessageVI` and `MessageEN` metadata.
- `ErrNotFound.WithCause(err)`, `.WithDetails(details)` and `.WithMessage(message)` construct fresh `*AppError` values.
- `ToAppError` and `CodeOf`: find wrapped application errors and normalizes named errors; unknown causes become INTERNAL_ERROR.
- `CodeFromErrorText(text)`: recovers the catalog code from the text of an `AppError` (`CODE` or `CODE: cause`, what a DLQ keeps); text that does not start with a cataloged code is `INTERNAL_ERROR`, so a stored message never becomes a code.
- `Normalize(error) error`: preserves nil when a service returns the `error` interface, then normalizes non-nil causes to the catalog.
- `HTTPStatus`, `Retryable`, `LocalizedMessage` and `LangFromHeader`: policy and localization for boundaries.

## Dependencies
- Uses: generated contracts and the Go standard library.
- Used by: HTTP boundaries, retry, command startup and domain services.

## Run & test
```bash
task gen
cd backend-core
go test ./internal/errors ./internal/platform/httpx ./internal/platform/retry -count=1
```

## Conventions
See the [shared naming glossary](../../../docs/glossary.md) for terms used across services.
Keep this package imported as `errors`. In files needing both error packages,
import the standard library as `stderrors "errors"`; use `stderrors.Is` and
`stderrors.As` for matching and `errors.ErrNotFound` for application definitions.

```go
import "github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"

return errors.ErrNotFound
// Preserve the cause for the caller's boundary log.
return errors.ErrProviderUnavailable.WithCause(err)
```
Named errors are typed constants, so a request cannot mutate a shared error.
`WithCause`, `WithMessage` and `WithDetails` return fresh values; details maps are copied shallowly.
Standard `stderrors.Is` matches application codes and still traverses causes.
Standard `stderrors.As` can normalize a named error into `*AppError`; `ToAppError` uses the same behavior.
Generated lookup uses an immutable switch rather than a mutable package-wide map.
Unknown codes retain their code but use INTERNAL_ERROR status, retryability and messages.
Never edit generated `errors.go` manually or log here; log once at the caller's boundary. Declare new named internal causes in this package, not inside a domain package. Callers use `errors.Err...` directly.

## Common failures
- Missing named error: add its definition to `contracts/errors.yaml` and run `task gen`.
- Import name conflict: alias the standard library package to `stderrors` when both are needed.
- A custom 5xx message must remain private: serialize via `httpx.WriteError`.

UNSUPPORTED_MEDIA_TYPE maps strict JSON content-type failures to HTTP 415. Cancellation while waiting for password-hash capacity uses retryable DEPENDENCY_TIMEOUT; retry cancellation uses PROVIDER_UNAVAILABLE and retains the context cause.

`ErrWidgetRequestIncomplete` is the internal cause for a malformed core-created widget chat request.

`ErrAttachmentGateMismatch` is the internal cause for an attachment gate that returns a different number of canonical files than the message names.


## Organization deletion

ORG_NOT_DELETABLE protects the platform tenant; ORG_DELETING fences organization-scoped work during asynchronous hard deletion. Definitions are generated from contracts/errors.yaml.


## Organization restore window (2026-11-14)

Restore catalog codes: ORG_NAME_TAKEN (409) and ORG_RESTORE_CONFLICT (409), generated from contracts/errors.yaml.

- `FieldForbidden(field)` (RBAC B6): `FORBIDDEN` (403) whose `details.fields` names the field only the platform admin may send (`modelId` on chat, `modelOverrides` on agents), in the same shape as `FieldError` with code `FORBIDDEN`.
