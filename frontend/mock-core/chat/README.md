# mock-core/chat

## Purpose

Synthetic chat stream handlers and scenarios for the standalone fake core.

## Entry points

- `external-sources.ts`: `runExternalSources`.
- `handler.ts`: `resetRuns`, `chat`, `stopRun`, `steerMock`.
- `mcp.ts`: `runMcp`.
- `scenarios.ts`: `SCENARIO`, `COMPACTED_TURNS`, `FAILURE_CODE`, `RUN_CAP_CODE`, `failureCodeOf`, `scenarioOf`.
- `script.ts`: `SteerDrain`, `RunOptions`, `runPhaseOne`, `runFailure`, `runCapStop`, `Resume`.
- `widgets.ts`: `runWidgets`, `runConnectRefresh`.
- `writer.ts`: `Writer`, `RunClock`, `streamReasoning`, `streamText`, `startTool`, `finishTool`.

## Dependencies

- Uses: The parent feature and shared platform helpers.
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- mock-core/chat
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
