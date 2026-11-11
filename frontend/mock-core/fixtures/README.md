# mock-core/fixtures

## Purpose

Synthetic agents, inspector, failed-job and document fixtures for fake-core flows.

## Entry points

- `agents.ts`: `AgentSeed`, `agentSeeds`.
- `dead-letters.ts`: `CORE_SOURCE`, `INGEST_SOURCE`, `PURGE_SOURCE`, `SOURCES`, `seededDeadLetters`, `SEEDED_INGEST_COUNTS`.
- `inspector.ts`: `RUN_START`, `RUN_DURATION_MS`, `CHAT_MODEL`, `KB_TOOLS_OFFERED`, `SEARCH_TRACE_ID`, `READ_TRACE_ID`.
- `refund-policy.ts`: `KB`, `DOC_2026`, `DOC_2024`, `previews`, `citations`, `refundScript`.

## Dependencies

- Uses: The parent feature and shared platform helpers.
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
