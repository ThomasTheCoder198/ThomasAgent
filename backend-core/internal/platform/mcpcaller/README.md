# MCP caller context

## Purpose

Carry the verified MCP key (and the Agent it opens) alongside trusted tenant context for MCP requests and worker runs. The key owns the conversations and runs of channel `mcp`, the way a signed-in user owns app conversations and a visitor owns widget ones.

## Entry points

- `With` / `From`: attach/read the key id and agent id; `From` is false when the key id is empty.

## Dependencies

- Uses: Go standard library and `github.com/google/uuid`.
- Used by: conversation repositories and the chat store (owner), the chat worker (restores it from the job), the chat service (puts it in ctx for `ChannelMCP`).

## Run & test

```bash
cd backend-core
go test ./internal/platform/mcpcaller -count=1
```

## Conventions

The MCP key authentication supplies the identity; the worker restores it from the trusted job. Never take it from a model or request body. Owner order everywhere is MCP key, then visitor, then user. `visitorctx` is separate and unchanged.
