# Reference Custom Apps

## Purpose

Runnable examples of the ThomasAgent App contract. These are references for App authors, separate from product code.

## Entry points

- [sample-app](sample-app/README.md): JWKS token verification, a read-only clock tool and an approval-gated note tool.

## Dependencies

- Uses the developer contract in [contracts/app-contract.md](../contracts/app-contract.md).
- Called by core after an operator uploads a manifest and enables the App for an Agent.

## Run & test

```bash
task test:sample-app
task lint:sample-app
task up:sample-app
```

## Conventions

Keep examples small and self-contained. The sample manifest has a drift test against the contract example.

## Common failures

- Tool calls return 401: check the App's configured audience and core's reachable JWKS endpoint.
