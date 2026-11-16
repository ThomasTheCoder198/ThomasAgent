# Core stack

Core, migration and worker builds share a Go context plus named `widget-source`
(`widget/`) and `widget-contracts` (`frontend/lib/errors/`) contexts. The Node
stage installs the frozen Bun lock and runs esbuild before the Go embed step.
`docker compose ... build core` supplies these automatically. A standalone build
from the repository root uses:

```sh
docker build -f backend-core/Dockerfile --build-context widget-source=widget --build-context widget-contracts=frontend/lib/errors backend-core
```

Local Go builds without generated widget assets keep working but serve 503 for
widget assets; run `task widget:build` first for an operational widget listener.

## Purpose

Compose core, migration, outbox relay, Postgres, Redis, Prometheus, Grafana and VictoriaLogs. Ragx runs from `deploy/ragx`.

## Entry points

- `compose.yaml`, `.env.example`, `prometheus/prometheus.yml`, `grafana/provisioning/`.
- `victorialogs/Dockerfile` adds a health probe to the pinned upstream image.

## Dependencies

- Uses backend-core, Postgres, Redis, Prometheus, Grafana and VictoriaLogs.
- Used by `task up`, `task down` and `task smoke`.

## Run & test

```bash
cp deploy/core/.env.example deploy/core/.env
# Fill the secrets and owner bootstrap credentials in deploy/core/.env.
task up:obs
# task smoke also requires ragx and its obs profile.
task smoke
```

### Light by default: the `obs` profile and memory limits

`task up` starts core, its worker, Postgres and Redis only. VictoriaLogs, Prometheus and Grafana carry the compose
profile `obs`; start them with `task up:obs` when you want logs, metrics and dashboards. `task down` stops both sets.
`task up` sets `CORE_LOGS_OTLP_ENDPOINT` to empty for that run, so core does not try to ship logs to a VictoriaLogs
that is not running (running `docker compose up` by hand without the profile needs the same override).
Every service has a `mem_limit` (dev sizing, measured 2026-11-04 with an idle stack plus one PDF ingest):

| Service | Idle | `mem_limit` |
|---|---|---|
| core / core-worker | ~80 MiB each | 384m |
| postgres | ~40 MiB | 384m |
| redis | ~22 MiB | 128m |
| victorialogs (obs) | ~21 MiB | 256m |
| prometheus (obs) | ~64 MiB | 384m |
| grafana (obs) | ~277 MiB | 384m |

Core stack default profile: about 0.3 GiB; with `obs`: about 0.75 GiB. Both stacks together (core + ragx) are about
1.5 GiB default and 2.1 GiB with both `obs` profiles, against about 1.95 GiB before the profile split.
Docker Desktop's WSL VM keeps page cache after containers stop using it (a 15.6 GB `vmmemWSL` with 2 GB of
containers was measured). Cap it in `%USERPROFILE%\.wslconfig` (not managed by this repo):

```ini
[wsl2]
memory=6GB
swap=4GB
[experimental]
autoMemoryReclaim=gradual
sparseVhd=true
```

then run `wsl --shutdown` and restart Docker Desktop.

## Conventions

Non-secret core defaults live in `backend-core/internal/platform/config/config.yaml` and are embedded in the Go binary. `deploy/core/.env` contains secrets and deployment overrides. Compose passes it directly to `core`, `migrate` and `core-worker` with `env_file`. Compose derives only the database URL, Redis URL and local VictoriaLogs endpoint; the service environment takes precedence over values from `env_file`. Within core, process environment overrides a local dotenv file, which overrides `config.yaml`.

Generate `CORE_VAULT_MASTER_KEY` with `openssl rand -base64 32` and keep it stable to preserve access to encrypted provider keys. Generate a `CORE_AUTH_LOGIN_LIMITER_KEY` of at least 32 characters (for example `openssl rand -hex 32`). Set `CORE_AUTH_OWNER_EMAIL` and a `CORE_AUTH_OWNER_PASSWORD` of at least 12 characters before first startup. Production should set `CORE_ENV=prod` and `CORE_AUTH_COOKIE_SECURE=true` in `.env`. The core API, worker and migration commands load the same required config, so they all receive these secrets.

Core exports OTLP logs to VictoriaLogs and internal `/metrics` for Prometheus. A VictoriaLogs outage does not stop core. Grafana waits for Prometheus and VictoriaLogs. Migration is a one-shot gate for the API and relay. The `core-worker` runs relay/consumer/jobs and has a Compose healthcheck (`core healthcheck --target worker`); its internal listener serves health, readiness and metrics. Prometheus and VictoriaLogs bind host loopback only. `VL_RETENTION` and `PROMETHEUS_RETENTION` can override storage retention in Compose. Container log rotation follows Docker daemon defaults after removal of the Compose logging anchor.

Provider, login, Argon, HTTP, retry, stream and relay tuning lives in `config.yaml`; environment variables can override individual values. Trusted proxy headers default to disabled and must be configured together with trusted CIDRs. Provider private network exceptions require exact `host:port` entries. The [config module](../../backend-core/internal/platform/config/README.md) describes validation and precedence. Compose config tests use the example file without exposing local credentials.

### Traces

Core traces only the chat route: `POST /api/v1/orgs/{orgId}/chat` (API) → `chat.run` → `llm.call` / `tool.call` (worker, a child of the request's span through the job's `traceparent`). Export is off until you set, in `.env` (both `core` and `core-worker` read it):

```bash
CORE_TRACES_OTLP_ENDPOINT=http://host.docker.internal:6006/v1/traces
CORE_TRACES_API_KEY=   # a Phoenix system API key when PHOENIX_ENABLE_AUTH is on
```

Spans appear in Phoenix under project `thomas-core` (`CORE_TRACES_PROJECT`). Prompt and answer text are on spans only when `CORE_LLM_LOG_CONTENT=true`.

## Public widget listener (M7)
`core` also publishes host port `CORE_WIDGET_HOST_PORT` (default 8085) for the widget listener, which only runs when `CORE_WIDGET_ENABLED=true`. Turn it on with a scratch compose override that sets `CORE_WIDGET_ENABLED`, `CORE_WIDGET_TOKEN_KEY` and `CORE_WIDGET_LIMITER_KEY` (two random secrets of at least 32 characters); never edit `.env` for a test run.

## Agent MCP server listener
`core` also publishes host port `CORE_MCP_SERVER_HOST_PORT` (default 8086) for the MCP server listener, which only runs when `CORE_MCP_SERVER_ENABLED=true` (and needs `CORE_MCP_SERVER_LIMITER_KEY`, at least 32 characters, in `.env` or a scratch override; the worker needs the same key to meter tool calls). The endpoint of an Agent is `{CORE_MCP_SERVER_PUBLIC_ORIGIN}/mcp/v1/agents/{agentId}`. Where Windows reserves the default port (range 15611-16711 is excluded on some hosts), move both `CORE_MCP_SERVER_LISTEN_ADDR` and the host port to one free port.

## Optional reference Custom App

`task up:sample-app` builds and starts only the `sample-app` service (profile `sample-app`), on the core network at `sample-app:8100`; it does not start core or its dependencies and publishes no host port. The container runs as a non-root user with a read-only root filesystem, no capabilities and `no-new-privileges`.
The example environment includes `CORE_CUSTOM_APP_PRIVATE_ALLOWLIST=sample-app:8100` for development only. Existing local environments need that explicit deployment override for both core callers.
Upload `examples/sample-app/manifest.yaml` on the Tools page, copy the Audience UUID into the shell's `SAMPLE_APP_AUDIENCE`, and rerun `task up:sample-app` to recreate it. It verifies tokens through `http://core:8080/.well-known/jwks.json`.
Stop it with `docker compose -f deploy/core/compose.yaml --profile sample-app stop sample-app`.
See [the sample README](../../examples/sample-app/README.md) for local running, tests and the in-memory storage limitations.

## Common failures

- Startup fails when secrets or owner bootstrap credentials are missing or invalid.
- An empty custom `CORE_DATABASE_URL`/`CORE_REDIS_URL` in `.env` uses Compose's service URL; a host-run core needs reachable URLs in its environment.
- No spans in Phoenix: the endpoint must be the full `/v1/traces` URL, a 401 means `CORE_TRACES_API_KEY` is missing, and a run only exports after the `core-worker` has the same settings.
- An unavailable log backend leaves stdout logs available; check Docker's daemon log rotation settings for long-running deployments.

## Startup order and the App signing key

`core serve` refuses to start without an App signing key, so the core stack mounts one:

1. `task ragx:dev-key` writes `deploy/ragx/dev-app-signing-key.pem` and prints `RAG_CORE_PUBLIC_KEYS`.
2. Put the printed `RAG_CORE_PUBLIC_KEYS` in `deploy/ragx/.env`.
3. `task up:ragx`, then `task ragx:seed-dev`, then `task up`.

If the key file is missing, Docker mounts a directory in its place and core exits with `ErrAppSigningKeyInvalid`.
On Linux the distroless `nonroot` user (uid 65532) must be able to read the dev key: run
`chmod 0644 deploy/ragx/dev-app-signing-key.pem` (dev only; never relax a production key).
`CORE_RAGX_URL` defaults to `http://host.docker.internal:8090`; `CORE_APP_SIGNING_KEY_HOST_FILE` overrides the mounted file.

### Exposing the App token keys (OD-1)

`GET /.well-known/jwks.json` is public (no session) and serves core's App-token public keys as an RFC 7517 JWK Set, with `Cache-Control: public, max-age=CORE_APP_JWKS_MAX_AGE`. A Custom App verifies the tokens core sends by fetching it, so in production the reverse proxy in front of core must forward `/.well-known/jwks.json` to core and be reachable from every App host. It carries public keys only. An App that cannot fetch it can pin a key instead: the Tools page lists the keys (`GET /api/v1/apps/signing-keys`, session).

### Xoay khoá ký App token

Rotate the App-token signing key without invalidating the tokens in flight (tokens live `CORE_APP_TOKEN_TTL`, at most 60 s) and without Apps losing their trust: the JWKS lists the new key first and keeps the old one for one overlap window.

1. Generate the new key and note its public half: `uv run --directory ragx python ../scripts/app_token_dev.py keygen --out <new-key.pem> --kid <new-kid>` (`task ragx:dev-key` is the dev form: fixed path, kid `dev-1`). It prints `RAG_CORE_PUBLIC_KEYS={"<new-kid>":"<base64>"}`. Take the old key's public half from the old `RAG_CORE_PUBLIC_KEYS`, or from `GET /api/v1/apps/signing-keys` (`publicKey`, standard base64) before you change anything.
2. **Prepublish before switching the signer.** Keep the old signing key and kid active, add `<new kid>=<new public key>` to `CORE_APP_PREVIOUS_PUBLIC_KEYS` (preserving any existing overlap keys), and restart core. Despite its name, this setting can publish a future verification key. Check the public JWKS contains both kids and wait at least the **previously served** `CORE_APP_JWKS_MAX_AGE` after every core replica serves both keys. This lets cached old-only JWKS documents expire before any new-key token is issued. Core refuses to start on malformed entries.
3. **First** add the new key to ragx: `RAG_CORE_PUBLIC_KEYS` must hold both the old and the new kid, then restart ragx. ragx holds a pinned copy, so core must not sign with a kid ragx does not know yet. Apps that pin a key (rather than fetch the JWKS) must add the new key now too.
4. Set `CORE_APP_PREVIOUS_PUBLIC_KEYS=<old kid>=<old public key>` (preserving other overlap keys), `CORE_APP_SIGNING_KEY_FILE` (mount the new PEM) and `CORE_APP_SIGNING_KEY_ID=<new kid>`. Restart core and `core-worker`, which signs the tool calls. Tokens now carry the new kid and the JWKS lists the new key first and the old key second. Use a distinct kid for every signing key.
5. After `CORE_APP_TOKEN_TTL` plus `CORE_APP_JWKS_MAX_AGE`, measured from when the **last old-key signer** stopped, drop the old key from both places: remove its entry from `CORE_APP_PREVIOUS_PUBLIC_KEYS` and from ragx's `RAG_CORE_PUBLIC_KEYS`, then restart core, core-worker and ragx. Retain any unrelated overlap keys. Check `GET /.well-known/jwks.json` no longer lists the retired kid.

Check at any step: `curl -s https://<core host>/.well-known/jwks.json` shows the kids Apps will trust.

`core-worker` owns the outbox relay, periodic cleanup and the `chat.runs` consumer that executes chat runs (several replicas may run; each run executes under a lease, at most once). Its readiness also needs the consumer group to exist. Its internal `CORE_WORKER_ADDR` endpoint serves health, readiness and metrics; Prometheus scrapes it on port 9465. The chat run loop calls ragx tools, so `core-worker` gets the same `CORE_RAGX_URL` and app signing key mount as `core`.

## Platform Composio credential (2026-11-05)

Set the secret `CORE_COMPOSIO_API_KEY` in the process environment or deployment `.env`; never put it in `config.yaml`. Compose loads it through `env_file`. Rename a legacy `COMPOSIO_API_KEY` variable to `CORE_COMPOSIO_API_KEY`; no alias is added. Restart core and its worker after rotation. The API and UI never accept or return this key. `configured` (and the compatibility `hasKey` flag) reports platform key presence; missing configuration returns `COMPOSIO_NOT_CONFIGURED` for toolkit/session/account operations.

Connected accounts and sessions remain org-scoped with `user_id = thomas-org-<tenant_id>` from trusted context. Saving toolkits creates the org connection. Deleting it leaves the platform credential intact. Migration `20261105000001_composio_platform_key.sql` discards old Composio sources/connections and their vault secrets; down restores only the old schema, never discarded credentials. Re-select org toolkits after migrating.
