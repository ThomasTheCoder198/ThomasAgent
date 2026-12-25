# sample-mcp/src/sample_mcp

## Purpose

Runnable reference implementation of the MCP server (Streamable HTTP, notes tools and optional OAuth).

## Entry points

- `notes.py`: `Note`, `Notes`.
- `oauth.py`: `pkce_challenge`, `OAuthServer`, `OAuthBearer`.
- `server.py`: `Settings`, `HeaderAuth`, `structured_result`, `tool_error`, `create_app`.

## Dependencies

- Uses: The reference integration package and its pinned Python dependencies.
- Used by: Root sample integration tasks and its Docker image.

## Run & test

```bash
task lint:sample-mcp
task test:sample-mcp
```

## Conventions

Synthetic data only. The parent README documents startup, authentication and tool policy.
