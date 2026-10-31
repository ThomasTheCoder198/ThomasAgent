# Custom App model

## Purpose

Domain types and rules of a Custom App manifest tool: `ToolDef`, `Manifest`, `Policy`, `FailureMode`, the model-visible tool name and the definition fingerprint. It has no I/O; persistence types (`App`, `AppVersion`, `Tool`, …) join it in task 3a.1-4.

## Entry points

- `ToolDef`, `Manifest` — what `manifest.Parse` returns, after defaults.
- `Policy` (`auto`, `ask`, `off`) and `DefaultPolicy(def)` — `readOnly` tools start as `auto`, anything else as `ask` (OD-2).
- `FailureMode` (`skip`, `abort`) — what a failed call does to the run.
- `ModelToolName(slug, tool)` / `ParseModelToolName(name)` — `app_<slug>_<tool>`; the slug has no `_` (R9), so the first `_` after the prefix splits it.
- `Fingerprint(def)` — hex sha256 of the definition's canonical JSON; a change in it re-evaluates an `auto` policy on activation (R16).

## Dependencies

- Uses: the standard library only.
- Used by: `customapp/manifest`, and later the registry service, the toolset builder and the App client.

## Run & test

```bash
cd backend-core
go test ./internal/customapp/model -count=1
```

## Conventions

`ToolDef` carries JSON tags because they define the fingerprint's canonical form; renaming a tag changes every stored fingerprint.

## Common failures

- Fingerprints differ for the "same" tool → a field was added to `ToolDef` → expected; activation re-checks `auto` policies once.
