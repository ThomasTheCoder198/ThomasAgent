# Reference integrations

## Purpose

Runnable examples of the ThomasAgent App contract. These are references for App authors, separate from product code.
The MCP reference server exercises external-tool discovery, approval policies and declarative results.

## Entry points

- [sample-app](sample-app/README.md): JWKS token verification, a read-only clock tool and an approval-gated note tool.
- [widget-host](widget-host/README.md): allowed and blocked cross-site widget embedding pages.
- [sample-mcp](sample-mcp/README.md): Streamable HTTP and optional SSE, header auth, synthetic notes and toolset changes.

## Dependencies

- Uses the developer contract in [contracts/app-contract.md](../contracts/app-contract.md).
- Called by core after an operator uploads a manifest and enables the App for an Agent.

## Run & test

```bash
task test:sample-app
task lint:sample-app
task up:sample-app
task test:sample-mcp
task lint:sample-mcp
task up:sample-mcp
task down:sample-mcp
```

## Conventions

Keep examples small and self-contained. The sample manifest has a drift test against the contract example.

## Common failures

- Tool calls return 401: check the App's configured audience and core's reachable JWKS endpoint.
