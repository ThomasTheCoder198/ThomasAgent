# Ragx stack

## Purpose
Runs ragx with its own Postgres (metadata), Redis (jobs), Qdrant, MinIO and authenticated Phoenix, separate from the core stack (observability spec §8). Phoenix receives ragx traces and stores them in SQLite on `phoenix-data`; UI and OTLP HTTP use port 6006.

## Entry points
- `compose.yaml` starts bootstrap, API and worker processes with Postgres, Redis, Qdrant and MinIO.
- `.env.example` documents required credentials and deployment settings; non-secret runtime defaults live in `ragx/src/thomas_ragx/platform/config.yaml`.

## Dependencies
- Uses: ragx Docker image, Qdrant, MinIO and Phoenix.
- Used by: `task up:ragx` and `task down:ragx`.

## Run & test
```bash
cp -n deploy/ragx/.env.example deploy/ragx/.env
# Fill secrets before startup, then add the public key printed by the next command.
task ragx:dev-key
task up:ragx
task ragx:seed-dev
curl -fsS http://localhost:8090/healthz
# Optional tracing: task up:ragx:obs
# Then check http://localhost:6006/healthz and sign in as admin@localhost.
task down:ragx
```

### Light by default: the `obs` profile and memory limits

`task up:ragx` does not start Phoenix and runs with `RAG_OTLP_ENDPOINT` empty, so ragx builds no span exporter and
logs no export errors. `task up:ragx:obs` adds Phoenix (compose profile `obs`) and exports spans to it; `task down:ragx`
stops both. Every service has a `mem_limit` (dev sizing, measured 2026-11-04, idle plus one PDF ingest; the worker
peaked at about 430 MiB and nothing was OOM-killed):

| Service | Measured | `mem_limit` |
|---|---|---|
| ragx-api | ~365-415 MiB | 768m |
| ragx-worker | ~360-430 MiB | 1g |
| ragx-bootstrap (one-shot) | n/a | 512m |
| ragx-postgres | ~35-50 MiB | 384m |
| ragx-redis | ~14-29 MiB | 128m |
| qdrant | ~75-370 MiB | 768m |
| minio | ~105-145 MiB | 256m |
| phoenix (obs) | ~455-590 MiB | 768m |

The WSL VM page-cache cap (`.wslconfig`) is described in `deploy/core/README.md`.

### What Phoenix shows

Phoenix (project `thomas-ragx`) holds only the RAG/LLM flow. HTTP request spans (`rag.http.request`) exist for `/v1/*`
only: no span for `/healthz`, `/readyz`, `/ui/*` or static files, and FastAPI's own built-in request and
dependency/endpoint/serialization spans are switched off. Retrieval appears as `rag.tool.kb_search` ->
`rag.retrieval.search` -> `sparse_encode` / `hybrid_query` / `rerank`; embedding and summary/figure LLM calls are the
LiteLLM spans (`CreateEmbeddings`, completions) with prompt, tokens and latency; ingest has worker job spans.

## Conventions
The compose project is `thomas-ragx`; it shares no network with core. `ragx-bootstrap`, `ragx-api` and `ragx-worker` read `.env` directly through `env_file`; Compose only derives topology-specific URLs and shared MinIO/Phoenix credentials. Ragx never calls core. Core calls ragx with App tokens; ragx trusts the keys in `RAG_CORE_PUBLIC_KEYS`. `ragx-postgres` and `ragx-redis` publish no host port. `ragx-bootstrap` runs migrations, buckets and the Qdrant check; `ragx-worker` has a heartbeat-file healthcheck. `RAGX_POSTGRES_PASSWORD` must be hex (it is embedded in `RAG_DATABASE_URL`). Losing `RAG_VAULT_MASTER_KEY` makes stored provider keys unreadable. `task ragx:seed-dev` binds the embedding role to an offline dev model; KBs created before a real role is set keep that model, so set the real embedding role in `/ui` before creating KBs you keep. The admin UI at `http://localhost:8090/ui` is the only browser-facing ragx surface: bootstrap creates its single account once from `RAG_ADMIN_EMAIL` / `RAG_ADMIN_INITIAL_PASSWORD` (≥ 12 characters; later changes to these variables do nothing), and behind HTTPS set `RAG_UI_COOKIE_SECURE=true`. `RAG_OTLP_ENDPOINT` defaults to `http://phoenix:6006`; an explicitly empty value disables export. Ragx has no startup dependency on Phoenix and keeps serving if tracing is unavailable.
Bootstrap explicitly sets an empty `RAG_OTLP_ENDPOINT`: it still logs its work and creates local spans, but does not send startup spans to Phoenix before Phoenix is ready. The API retains the configured Phoenix exporter.

`PHOENIX_SECRET` and `PHOENIX_ADMIN_SECRET` must each have at least 32 characters, a digit and a lowercase letter, and must differ. In dev, `RAG_PHOENIX_API_KEY` equals the admin secret. Production uses a Phoenix system API key instead; remove the admin secret after replacing the ragx key.

`PHOENIX_DEFAULT_ADMIN_INITIAL_PASSWORD` sets the password only when the initial admin account is created. Without an override, Phoenix defaults to `admin`; change it on first login. Later password changes use the UI, not the environment. `RAG_TRACE_CONTENT=false` keeps instrumentor inputs/outputs hidden; enable it only for deliberate debugging/eval. Logs stay as stdout JSON: `docker compose --env-file deploy/ragx/.env -f deploy/ragx/compose.yaml logs ragx-api`.

`QDRANT_HOST_PORT` defaults to 6333 and changes only the published host port. On Windows with reserved ports, use an available value such as 16333 in the local `.env`. Qdrant remains on port 6333 inside the stack.

`PHOENIX_HOST_PORT` defaults to 6006; Windows may require 16006 in the local `.env`. Internal OTLP and healthchecks remain on 6006. Set core's `GRAFANA_PHOENIX_URL` to the browser-accessible Phoenix URL when overriding the host port; smoke reads the local port automatically.

Ragx's API is called only by core: 8090 is published in dev for core and the smoke, and is never public in production. MinIO's 9000 is the one browser-facing origin; `MINIO_API_CORS_ALLOW_ORIGIN` (default `http://localhost:3000`) is the frontend origin allowed to call it, set in `compose.yaml` because MinIO has no config file.

File bytes go from the browser to MinIO through presigned URLs, so ragx must sign for an address the browser can reach: `RAG_S3_PUBLIC_ENDPOINT` is that origin (dev `http://localhost:9000`; production an HTTPS origin in front of MinIO/S3). Ragx never connects to it. `RAG_S3_REGION` (default `us-east-1`) is the signing region, set explicitly so signing makes no network call. `RAG_UPLOAD_URL_TTL` (15 min) and `RAG_DOWNLOAD_URL_TTL` (60 s) are ISO 8601 durations when set in `.env` (`PT15M`, `PT60S`); their YAML defaults are seconds. Defaults live in `ragx/src/thomas_ragx/platform/config.yaml`.

`RAG_DATALAB_API_KEY` (secret, `.env` only, optional) enables Datalab Convert for PDF, images, DOCX and PPTX; without it ingest parses locally and marks files `degraded`. The per-file upload cap is 50 MB. **Owner action (ruling A8):** Datalab's SDK has no zero-data-retention option, so ragx relies on the account default and sends `skip_cache=true` (`RAG_DATALAB_SKIP_CACHE`, default true) because a server-side result cache may itself count as retention. Before promising privacy to a customer, confirm the account's retention and cache behaviour with Datalab; set `RAG_DATALAB_SKIP_CACHE=false` only if the cache is acceptable.

Core-only smoke skips ragx only when its API container is absent. An existing ragx API with a failing health endpoint makes smoke fail, including a stopped or crashed API.

Named volumes preserve data; container log rotation follows Docker daemon defaults. Bootstrap is a one-shot gate; the API image provides its healthcheck.

## Common failures
- Bootstrap fails: inspect MinIO/Qdrant health and compose logs.
- Bootstrap fails on migrations: inspect ragx-postgres health and check `RAGX_POSTGRES_PASSWORD` against the existing volume.
- Smoke returns 401 `APP_TOKEN_INVALID`: check that `RAG_CORE_PUBLIC_KEYS` contains the dev key's kid.
- Published port unavailable: set `QDRANT_HOST_PORT` to an available host port.
- Phoenix port unavailable: set `PHOENIX_HOST_PORT` and align core's `GRAFANA_PHOENIX_URL`.
- Phoenix volume permission error with a nonroot image: initialize only that volume once with `docker run --rm -v thomas-ragx_phoenix-data:/mnt/data alpine chown -R 65532:65532 /mnt/data`. The pinned image currently runs as root and needs no initialization.
- Rejected traces: check the Phoenix auth settings and ragx API key; an export failure does not fail API requests.
