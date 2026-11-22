# App-token test vector

## Purpose

Builds the deterministic App-token test vector (`contracts/app-token.json`) that core's signer and ragx's verifier both test against. `valid[]` holds ragx tokens (`aud=ragx`; the last one, `ragx tool call with channel`, carries `ch` and `aid` to prove ragx ignores claims it does not read). `customApp[]` holds Custom App tokens (`aud` = the App's id, `ch`, `aid`, and `vid` on the widget and MCP ones: the visitor id, or the MCP key id as a UUID); ragx never reads that key. `customAppInvalid[]` holds correctly signed tokens with `ch` `widget` or `mcp` but no `vid`; every verifier must reject them as `missing_claim`.

## Entry points

- `Build` — constructs the vector cases.
- `Render` — emits the exact JSON file content.
- `cmd/apptokengen` — writes the vector during `task gen`.

## Dependencies

- Uses: standard library only.
- Used by: `task gen`, ragx tests (Task 4), and core signer tests (M1.2).

## Run & test

```bash
go test ./internal/apptoken/... -count=1
```

## Conventions

Payload field order is `iss, aud, oid, kb, ch, aid, vid, scp, rid, jti, iat, exp`, the same as core's signer. Existing entries keep their order and bytes; add new ones at the end. Keys come from SHA-256 of a fixed label, so the file never changes unless the code does. The private seed is test-only and must never be used outside tests. Reason strings are the contract for rejection logging.

## Common failures

- Stale vector → run `task gen`.

M5 attachment contracts: `chat-attachment.json` defines limits and dotted extensions shared with KB upload. App-token `attachment[]` and `attachmentInvalid[]` hold the cv UUID and required-conversation vectors separately from legacy verifier cases until attachment support lands. Scopes: `attachment:read`, `attachment:write`, `tool:attachment_search`. Core attachment and Google operations carry `x-status: planned`; remove it when each route is registered. AgentCreate and AgentPatch accept attachmentPolicy; AgentInput names the shared input contract.
