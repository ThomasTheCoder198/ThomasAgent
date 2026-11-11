# sample-app/tests

## Purpose

Regression tests for the Custom App contract (JWT verification, clock and notes tools).

## Entry points

- `conftest.py`: `KeyRing`, `ring`, `client`, `call`.

## Dependencies

- Uses: pytest/httpx and the `sample_app` package with local auth/tool fixtures.
- Used by: `task test:sample-app` on the host. The runtime Docker image copies `src/` with production dependencies and does not include this test directory.

## Run & test

```bash
task lint:sample-app
task test:sample-app
```

## Conventions

Synthetic data only. The parent README documents startup, authentication and tool policy.
