# ThomasAgent

Self-hosted AI workspace for one operator and many tenants: chat grounded in a Knowledge Base, with citations and tools through Custom Apps, MCP and Composio.

## Modules

- [backend-core](backend-core/README.md): Go API, agent runtime, tools, jobs and public widget listener.
- [ragx](ragx/README.md): Python RAG API, ingest worker and its own model registry/admin UI.
- [frontend](frontend/README.md): Next.js operator console; core design system: [ifixai.ai-design.md](ifixai.ai-design.md).
- [widget](widget/README.md): public embed loader/frame and operator preview bundle.
- [contracts](contracts/README.md): shared schemas, error catalogs and generated clients.
- [deploy](deploy/README.md): separate core and ragx Compose stacks, with optional observability profiles.
- [examples](examples/README.md): reference Custom App, MCP server and cross-site widget hosts.

Product: `PRODUCT.md`. Agent rules: `AGENTS.md` and `frontend/AGENTS.md`.
Design spec: `docs/superpowers/specs/2026-10-03-thomasagent-design.md`; plans and handoffs: `docs/superpowers/`.
The ragx admin UI follows `DESIGN.md` and `.impeccable/surfaces/ragx-ui.md`.

## Quick start

Install the pinned Go, Node, Bun, uv and Task tools and run Docker Desktop with Linux containers.
Install frontend dependencies with `npm ci` in `frontend/` and widget dependencies with `bun install --frozen-lockfile` in `widget/`.

```bash
cp deploy/core/.env.example deploy/core/.env
cp deploy/ragx/.env.example deploy/ragx/.env
# Fill credentials and stable vault keys before starting either stack.
task ragx:dev-key   # copy printed RAG_CORE_PUBLIC_KEYS into deploy/ragx/.env
task up:ragx        # ragx API/worker, Postgres, Redis, MinIO and Qdrant
task ragx:seed-dev  # offline embedding role needed for dev org provisioning
task up            # core API/worker, migrations, Postgres and Redis
task web:dev       # separate terminal; builds Widget preview, then starts Next.js
```

Use `task up:obs` for core's VictoriaLogs, Prometheus and Grafana, and `task up:ragx:obs` for Phoenix.
The default starts disable the corresponding telemetry exporters. `task smoke` requires both observability profiles and both stacks: it probes Grafana, VictoriaLogs, Prometheus and Phoenix as well as health, authentication and upload. Core calls ragx; ragx never calls core.
Org settings carry a monotonic `settingsVersion`. Ragx HTTP keep-alive (75 seconds by default) must exceed core's ragx idle timeout (60 seconds).

## Development checks

```bash
task gen                 # after shared-contract changes; install contracts tooling with npm ci first
task lint
task test
task web:dev:mock         # host frontend plus fake core
task widget:build        # embed assets before a direct Go build
task widget:preview      # only the console preview bundle
task test:sample-mcp     # separate from the aggregate test task
task lint:sample-app
task lint:sample-mcp
```

`task up:sample-app` and `task up:sample-mcp` start the reference integrations on the core network.
`task widget:host` and `task widget:host:blocked` serve cross-site examples on ports 8300 and 8301.
`task down` and `task down:ragx` stop their stacks while preserving named volumes; `task down:sample-mcp` removes only the reference MCP server.

Local Go tests omit the race detector; Linux CI runs it. `task test:core` serializes packages with a 90-minute per-package timeout because integration tests create isolated Docker fixtures. Override with `CORE_TEST_TIMEOUT=120m` on slower hosts. Never run overlapping full Go suites.
