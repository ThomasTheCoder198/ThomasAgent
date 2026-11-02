# Sample MCP server

## Purpose

A self-contained external-tool reference with synthetic in-memory notes. Restarting the process clears them.
It exercises discovery, approval policies, tool errors, schema review and declarative table results without LLM calls.

## Entry points

- `src/sample_mcp/server.py:create_app` — Uvicorn app factory; Streamable HTTP `/mcp` and health `/healthz`.
- `src/sample_mcp/notes.py:Notes` — one memory store per app instance.
- `src/sample_mcp/oauth.py:OAuthServer` - the in-process authorization server of `SAMPLE_MCP_AUTH=oauth` (metadata, dynamic registration, auto-approving authorize, token with PKCE and rotating refresh) and `OAuthBearer`, the middleware that answers 401 with the RFC 9728 challenge. State is in memory: a restart revokes every client and token.
- Optional legacy SSE `/sse` and its POST endpoint `/messages/` share the same tools and store.

## Dependencies

Official Python SDK `mcp==2.3.0`, Starlette, Pydantic Settings and Uvicorn; no database or core calls.
The pinned SDK renamed `FastMCP` to `MCPServer` and Python model fields to snake_case; wire fields stay camelCase.
See the [official migration guide](https://py.sdk.modelcontextprotocol.io/uk/migration/).
Core connects on the default core Compose network at `http://sample-mcp:8200/mcp`.

## Run & test

From the repository root:

```bash
task test:sample-mcp
task lint:sample-mcp
task up:sample-mcp
curl http://localhost:8200/healthz
task down:sample-mcp
```

Only this service starts. The shutdown task removes only this example's container, preserving shared services and volumes.
For a host run, from `examples/sample-mcp`:

```bash
uv run uvicorn sample_mcp.server:create_app --factory --host 127.0.0.1 --port 8200 --no-access-log
```

## Configuration and conventions

Typed `Settings` defaults are overridden by process environment; this example never loads dotenv files.
For containers, pass these variables using a scratch Compose override's `sample-mcp.environment` mapping.

| Variable | Default | Meaning |
| --- | --- | --- |
| `SAMPLE_MCP_AUTH` | `none` | `none`, `header` (requires `X-Api-Key` on every transport request) or `oauth` (Bearer token from the built-in authorization server) |
| `SAMPLE_MCP_PUBLIC_URL` | `http://sample-mcp:8200` | OAuth mode: the issuer and resource origin the metadata names; core must reach exactly this URL, so use the service name inside Compose and the host URL for a host run |
| `SAMPLE_MCP_TOKEN_TTL` | `60` | OAuth mode: access token lifetime in seconds (short on purpose, to test refresh) |
| `SAMPLE_MCP_API_KEY` | empty | Required nonempty key for header mode; health remains public |
| `SAMPLE_MCP_SSE` | `0` | Set `1` to expose legacy SSE alongside Streamable HTTP |
| `SAMPLE_MCP_TOOLSET` | `v1` | `v2` changes `search_notes`' description and adds `export_notes` |

| Tool | Input | Behavior / annotation |
| --- | --- | --- |
| `get_time` | `{}` | Current UTC as text JSON and structured content; read-only |
| `search_notes` | `{query}` | Case-insensitive title substring search; read-only |
| `add_note` | `{title}` | Creates a UUID note; no hints, so core defaults to `ask` |
| `delete_note` | `{id}` | Deletes a note or returns a tool error; destructive |
| `fail` | `{}` | Always `isError: true` |
| `table_demo` | `{}` | Synthetic `structuredContent.ui` table; read-only |
| `export_notes` | `{}` | All notes, only in v2; read-only |

Successful tools return identical JSON data in text and `structuredContent`. Failed tools use MCP `isError`.
Streamable HTTP is stateless with JSON responses; send `Accept: application/json, text/event-stream`.
The SDK owns the protocol lifecycle; the app lifespan starts its HTTP session manager.
SSE has a full SDK client initialize/list/call regression test, including header authentication.
This local example has no tenant identity or persistence. Core owns tenancy, approval and destination guarding.
No inputs, note contents or header values are added to logs; Uvicorn access logging is disabled.

## Common failures

- Core rejects this private destination: set `CORE_MCP_PRIVATE_ALLOWLIST=sample-mcp:8200` in a scratch core override.
  The commented example lives in `deploy/core/.env.example`; do not broaden the allowlist.
- HTTP 401: supply the configured `X-Api-Key` on all MCP requests, including SSE's POST endpoint.
- Startup validation fails: check auth/toolset values and that header mode has a key. OAuth is reserved for task 3b.4-1.
- `/sse` returns 404: enable `SAMPLE_MCP_SSE=1`.
- Notes disappear: this example intentionally keeps them only in process memory.
