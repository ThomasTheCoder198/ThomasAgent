# Tool sync

## Purpose

The one reconcile of a listed tool set against the stored `tools` rows of a source (R6), shared by the MCP registry sync
and the Composio refresh so the rug-pull rule lives once: new tools take the caller's default policy, a changed
fingerprint keeps the operator's policy and sets `needs_review`, a tool no longer listed is marked `missing`, and an
unchanged list writes nothing.

## Entry points

- `Reconcile(ctx, db, Params, []mcpx.Tool) (Result, error)`; run it inside the caller's transaction, after the (slow)
  `tools/list` call and under the source's row lock.
- `Params`: the `Store` (customapp tool repository), the source id and kind, `DefaultPolicy` (MCP annotation rule R5 or the
  Composio OD-2 table), an optional `Valid` name filter (Composio, R3) and the audit `Record` hook.
- `ActionDiscovered`, `ActionChanged`, `ActionMissing`: the audit actions both sources write.

## Dependencies

- `customapp/model`, `platform/mcpx` (fingerprint, tool types), catalog errors. No database access of its own.

## Run & test

`go test ./internal/customapp/toolsync/...`
