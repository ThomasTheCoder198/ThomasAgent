# Sample Custom App

## Purpose

A reference implementation of the [App contract](../../contracts/app-contract.md).
`echo_time` returns UTC time and a short note. `create_note` creates an in-memory note and deduplicates retries by the signed organization and `Idempotency-Key`.

## Entry points

- `src/sample_app/main.py`: `create_app(settings, jwks_fetcher=None)` and the Uvicorn `app`.
- `auth.py`: `TokenVerifier`, caching EdDSA verification keys fetched through core's JWKS.
- `POST /tools/echo_time`, `POST /tools/create_note`: authenticated tool routes.
- `GET /healthz`: status and note count; `GET /metrics`: request counts, errors by status and accumulated duration.
- `manifest.yaml`: copy of the contract example, checked by a drift test.

## Dependencies

Python 3.13, uv, FastAPI, PyJWT/cryptography and pydantic-settings. Uvicorn serves HTTP.
Core calls this App; it fetches only core's public JWKS and makes no model calls.
PyYAML and httpx are test-only dependencies.

## Run & test

From this folder:

```bash
uv sync --frozen
export SAMPLE_APP_JWKS_URL=http://localhost:8080/.well-known/jwks.json
export SAMPLE_APP_ISSUER=thomas-core
export SAMPLE_APP_AUDIENCE=unset
uv run uvicorn sample_app.main:app --host 0.0.0.0 --port 8100 --log-level info
```

On PowerShell use `$env:SAMPLE_APP_AUDIENCE = '<Audience UUID>'` instead of `export`.
For the Compose reference URL `http://sample-app:8100`, run from the repo root:

```bash
task up:sample-app
```

Ensure the dev core configuration has `CORE_CUSTOM_APP_PRIVATE_ALLOWLIST=sample-app:8100` (dev only).
Upload `manifest.yaml` on the org's Tools page. Copy its **Audience** (core's App UUID, not the manifest slug `sample`) into `SAMPLE_APP_AUDIENCE` in your shell and run `task up:sample-app` again to recreate the container with the new audience. Restart the local Uvicorn process when changing local environment values.
Enable the App for an Agent. `echo_time` defaults to `auto`; `create_note` defaults to `ask` and runs only after approval.
For a host process, a core container needs a reachable host address in a new manifest version; the supplied manifest targets Compose DNS.

```bash
uv run pytest -q
uv run ruff check .
uv run ruff format --check .
uv run mypy src
```

The equivalent root tasks are `task test:sample-app` and `task lint:sample-app`. `task test` includes this suite.
Stop only the sample after checking it:

```bash
docker compose -f deploy/core/compose.yaml --profile sample-app stop sample-app
```

## Conventions

The verifier checks `EdDSA`, `typ=thomas-app+jwt`, issuer, audience, required claims, a maximum 60-second lifetime, issued-at skew and the exact route scope.
It caches JWKS for `SAMPLE_APP_JWKS_CACHE_SECONDS` (default 300). An unknown `kid` triggers one refresh, limited to once per kid per minute and to 16 distinct kids per minute (the `kid` is read before the signature is checked). `aud` must be exactly the App id string.
`SAMPLE_APP_LEEWAY_SECONDS` defaults to 10 and may be lowered to 0. The JWKS GET has a five-second timeout.
The default issuer is `thomas-core`; the default audience `unset` is a deployment placeholder and must be replaced with the Tools page UUID before use.
No dotenv file is loaded. Explicit Settings constructor values override environment values, then typed defaults apply.

Khách vãng lai không đáng tin: claim `ch=widget` và `vid` chỉ cho biết lời gọi đến từ widget công khai; App tự quyết quyền và không được coi đó là danh tính đã xác thực.

The sample accepts any verified nonempty `oid` and scopes deduplication by it; real Apps need their own organization authorization mapping.
Notes and deduplication records are process-local and lost on restart; run one worker. A production App needs durable, tenant-scoped idempotency storage.
Input objects reject extra fields. No token, visitor id, note text or title is logged. Request logs include `request_id` and `duration_ms`; metrics use bounded route and status labels.

## Common failures

- 401 `UNAUTHORIZED`: wrong Audience/issuer/scope, expired token, unknown key or unreachable/malformed JWKS. Publish a new key before signing with it.
- 400 `VALIDATION_FAILED`: unexpected fields, input outside manifest limits or missing/invalid 64-character lowercase hexadecimal `Idempotency-Key` for `create_note`.
- Core refuses `sample-app:8100`: set the exact private allowlist entry for development, then restart the affected core processes.
- Note count returns to zero: the process restarted; storage is deliberately in memory.
- The profile does not start core and publishes no host port. Health checks and tool calls use the Compose network.
