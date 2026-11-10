# LLM provider repository

## Purpose
SQL for providers, models and role assignments. Pure data access: every method takes the pool or the service transaction.

## Entry points
- `ProviderRepo` (`provider_repository.go`)
- `LLMModelRepo` (`llm_model_repository.go`): the sync upsert keeps capabilities when `capabilities_edited`; `UpdateCapabilities` is the operator's edit; `GetModelForShare` (role assignment) and `GetModelForUpdate` (capability edit) take conflicting row locks so the two serialize; `PriceFor` reads one model's input and output price (USD per million tokens) for a tenant passed explicitly (the cost ledger passes `tenant.PlatformID`), and a missing model or a NULL price is `ok=false`
- `RoleRepo` (`role_repository.go`): `RolesUsingModel` lists the roles any tenant pinned to a model

## Dependencies
- Uses: `llmprovider/model`, `platform/postgres`, `platform/tenant`
- Used by: `llmprovider/service`

## Run & test
```bash
cd backend-core
go build ./internal/llmprovider/repository
```

## Conventions
Every method scopes rows by the tenant in ctx; covered by the service tests against real Postgres. `RoleRepo` also has `…In` methods that take the tenant explicitly: resolution under an org reads the org's rows and the platform's in one request.

## Model snapshot ordering
`ListModels` uses `display_name COLLATE "C", id`, including its keyset predicate. This makes cached Go comparisons and PostgreSQL fallback pages share bytewise display-name ordering independently of database locale. The cache service walks this same tenant-scoped query in bounded batches to populate complete selectable snapshots.

## Edited fields and provider values (P-4)
`models.edited_fields` lists the fields the operator really changed (`displayName`, `capabilities`, `contextWindow`, `inputPricePerMTok`, `outputPricePerMTok`); the sync upsert keeps those and refreshes the rest. `models.provider_values` (jsonb) holds what the provider last published; `ResetModelFields` copies it back and clears the marks (`POST /api/v1/models/{id}/reset`, synced models only).
