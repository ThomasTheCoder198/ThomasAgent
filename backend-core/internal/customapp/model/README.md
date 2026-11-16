# Custom App model

## Purpose

Domain types and rules of a Custom App: `ToolDef`, `Manifest`, `Policy`, `FailureMode`, the model-visible tool name and the definition fingerprint, plus the registry types (`App`, `AppVersion`, `Tool`, the `AppSummary`, `AppDetail` and `ToolView` views, `UploadInput`, `UploadResult`) and the tool-settings types (`tool_settings.go`). It has no I/O.

## Entry points

- `ToolDef`, `Manifest` — what `manifest.Parse` returns, after defaults.
- `Policy` (`auto`, `ask`, `off`) and `DefaultPolicy(def)` — `readOnly` tools start as `auto`, anything else as `ask` (OD-2).
- `FailureMode` (`skip`, `abort`) — what a failed call does to the run.
- `ModelToolName(slug, tool)` / `ParseModelToolName(name)` — `app_<slug>_<tool>`; the slug has no `_` (R9), so the first `_` after the prefix splits it.
- `Fingerprint(def)` — hex sha256 of the definition's canonical JSON; a change in it re-evaluates an `auto` policy on activation (R16).
- `App` (with `SourceID`, the id Agents enable), `AppVersion` (lists leave `Manifest` empty), `Tool` (the operator's row), `AppSummary`, `AppDetail` (`ActiveVersion()`), `ToolView` (`Def` is nil for a tool the active version dropped), `UploadInput`, `UploadResult` (`Created` false = idempotent repeat) — what `customapp/service` returns.
- `ToolUpdate`, `OfferedExternalTool` (an MCP tool an Agent may offer: server slug and name, original and model-visible name, stored schema, policy), `OfferedAppTool` (one tool an Agent may offer, with its active definition), `SourceState`, `AgentSources`, and for the tool-call history `ToolCallQuery`, `ToolCallRow` and `ToolCallPosition`; shared cursor encoding and page results live in `platform/pagination`.

## Dependencies

- Uses: the standard library only.
- Used by: `customapp/manifest`, the registry service, the toolset builder and the App client.

## Run & test

```bash
cd backend-core
go test ./internal/customapp/model -count=1
```

## Conventions

`ToolDef` carries JSON tags because they define the fingerprint's canonical form; renaming a tag changes every stored fingerprint. `Manifest` carries camelCase tags too: `json.Marshal(Manifest)` is the stored form of `app_versions.manifest`, which `List` reads (`manifest -> 'tools'`).

## Common failures

- Fingerprints differ for the "same" tool → a field was added to `ToolDef` → expected; activation re-checks `auto` policies once.

M3b 3b.2-3: `Tool` also carries `Kind` (`SourceKind`: `app|mcp|composio`), `NeedsReview` and `Missing`; it stays comparable, so the rich definition lives in `ExternalToolRow` (`Description`, `InputSchema`, `Annotations`, `ServerID`, `ServerSlug`) and `ToolView.External`. `ToolUpdate.Reviewed` confirms a changed MCP or Composio tool.
- `OfferedExternalTool.Toolkits` (3b.5-3): the org's enabled Composio toolkits, for the audit row of a Composio call; empty for MCP. A Composio tool has no server row (`ServerID` is its source id, `ServerSlug` `composio`). `ToolSourceRef.Toolkits` is the same for a call that never ran.

`source_options.go` defines source-option queries, stored-selection scope constants, metadata rows and unscoped per-kind counts. App active-version presence is nullable for external sources; external status is absent for Apps.
