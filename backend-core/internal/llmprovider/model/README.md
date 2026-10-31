# LLM provider model

## Purpose
Domain types of providers, models, capabilities and roles, plus the rules that belong to them. No I/O.

## Entry points
- `Provider`, `ProviderInput`, `StoredProvider`, `ProviderAccess` (`provider.go`)
- `LLMModel` (`CapabilitiesEdited`: the operator's edit that sync keeps), `LLMModelInput`, `FitsRole` (`llm_model.go`)
- `Capability` (`capability.go`); `Role`, `RequirementsForRole`, `CoreChatRoles`, `ResolvedModel`, `OrgRoleView`, `ResolvedSource*` (`role.go`)
- `RemoteModel` (`remote_model.go`), `SyncResult` (`sync_result.go`)

## Dependencies
- Uses: `github.com/google/uuid`
- Used by: every other llmprovider layer

## Run & test
```bash
cd backend-core
go build ./internal/llmprovider/model
```

## Conventions
`RoleEvalJudge` (`eval_judge`, M6 6.1-5) is a **ledger label** for `core eval` judge calls, not a registry role: `RequirementsForRole` returns nil for it and `CoreChatRoles` leaves it out, so it can never be assigned to a model or shown in Settings.

`StoredProvider` carries the vault reference and never leaves the service layer.
`ResolvedModel.ProviderTenantID` is the tenant that owns the provider key; the cost ledger and budget only count calls whose key owner is `tenant.PlatformID` (D6). Every caller that ledgers a call passes it as `LedgerCall.KeyOwnerTenantID`.

Core assigns only chat.default, chat.fast, vision and decision. RequirementsForRole rejects all other values, including embedding and rerank; model capabilities are unchanged.
