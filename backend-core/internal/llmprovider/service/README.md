# LLM provider service

## Purpose
Business rules and transactions: provider CRUD and key rotation, manual models, catalog sync, role assignment (platform and per-org) and resolution.

## Entry points
- `ProviderService` (`provider_service.go`)
- `LLMModelService` (`llm_model_service.go`): manual models and `UpdateCapabilities` (capability edit, audited `model.update`, refuses edits that break an assigned role; it locks the model row `FOR UPDATE` before reading the roles, because role assignment only holds `FOR SHARE` and share locks do not conflict with each other)
- `ModelSyncService` (`model_sync_service.go`): OpenRouter and Google; `forCore` trims a Google list to chat models and counts the rest as skipped (ruling F2a3-1)
- `RoleService` (`role_service.go`)
- `OrgRoleService` (`org_role_service.go`): list, assign and clear the org's chat-role overrides; audited as `model_role.assign_org` / `model_role.clear_org`
- `ResolveService` (`resolve_service.go`): role (org → platform → decision→chat.fast) or Agent-pinned model → model with its decrypted key and `KeyVersion`, for the M2 agent runtime; no HTTP route. `RoleService.ClearRole` clears a platform role (idempotent, audited)
- `ModelProbeService` (`model_probe_service.go`): bounded chat or decision call for the Settings Test button, logged as one `llm.call` and put on the cost ledger (role `probe`, key `probe:{uuid}`, no run, tenant `default`, `KeyOwnerTenantID` from the resolved model). The ledger write uses the request's context without its cancellation, so a probe that timed out is still recorded; a failed write is logged once (`model probe ledger write failed`) and never fails the Test. `NewModelProbeService(resolver, models, calls, ledger, timeout, log)`; a nil ledger records nothing.
- `ResolveService` also sets `ResolvedModel.ProviderTenantID` (the platform tenant until BYOK), which every ledgered call passes as its key owner (D6).
- Audit action names (`audit_events.go`)

## Dependencies
- Uses: `llmprovider/repository`, `llmprovider/client`, `platform/vault`, `platform/audit`, `platform/postgres`
- Used by: `llmprovider/controller`, `cmd/core`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/llmprovider/service -count=1
```

## Conventions
Each file holds one `XService` interface, its `XServiceImpl` and `NewXService`. Mutations and their audit rows share `postgres.WithTransaction`.

Role assignment and clearing validate against the core set (chat.default, chat.fast, vision, decision) before database access. Removed roles return VALIDATION_FAILED. Resolution still falls back from decision to chat.fast; an unassigned chat.default has no fallback.
