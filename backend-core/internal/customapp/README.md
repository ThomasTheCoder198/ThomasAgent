# Custom Apps

## Purpose

Owns the Custom App domain in core: manifests, immutable versions, tools and per-Agent enablement (M3a). This task set has delivered the contract copy, the model types and the manifest validator; the registry (repository, service, controller) is completed in task 3a.1-4.

## Entry points

- `manifest/` — schema copy and `manifest.Parse`: YAML to a validated, defaulted `appmodel.Manifest` plus content hash.
- `model/` — manifest and policy types, model-visible tool names, fingerprints.
- Later in M3a: `repository/`, `service/`, `controller/`, `dto/` (3a.1-4/5) and `client/` (3a.2-4).

## Dependencies

- Uses: `contracts/` (schema, error codes), `platform/outbound` (static URL check), `platform/ragx` (scope keys).
- Used by: the registry and tool runtime in later M3a tasks.

## Run & test

From the repository root:

```bash
task gen
task test:contracts
cd backend-core && go test ./internal/customapp/... -count=1
```

## Common failures

- Generated schema is stale → edit the source in `contracts/` and run `task gen`.
