# Scope keys

## Purpose
Names the input keys that carry an org or KB (`kbId`, `orgId`, `tenantId` and their snake-case forms). Core signs both into the App token, so neither a model nor a Custom App manifest may choose them. It owns only that rule; stripping and refusing live with the callers.

## Entry points
- `Is(key)` — case-insensitive match. `ragx.IsScopeKey` delegates to it (the chat run's input scrubber, `Caller.CallTool`), and `customapp/manifest` uses it to refuse a scope key in a tool's `properties` (R14).

## Dependencies
- Uses: the standard library only.
- Used by: `platform/ragx`, `customapp/manifest`.

## Run & test
```bash
cd backend-core
go test ./internal/platform/scopekey ./internal/platform/ragx ./internal/customapp/manifest -count=1
```

## Conventions
This is a separate package only to break an import cycle: `platform/ragx` imports `customapp/manifest` (to validate ragx's own manifest), which used to import `platform/ragx`.

## Common failures
- A new scope key is added here but a caller still lists its own → every caller must call `Is`, not copy the list.
