# sample-mcp/tests

## Purpose

Regression tests for the MCP server (Streamable HTTP, notes tools and optional OAuth).

## Entry points

- `test_oauth.py`.
- `test_server.py`.

## Dependencies

- Uses: pytest/httpx and the `sample_mcp` package with local auth/tool fixtures.
- Used by: `task test:sample-mcp` on the host. The runtime Docker image copies `src/` with production dependencies and does not include this test directory.

## Run & test

```bash
task lint:sample-mcp
task test:sample-mcp
```

## Conventions

Synthetic data only. The parent README documents startup, authentication and tool policy.
