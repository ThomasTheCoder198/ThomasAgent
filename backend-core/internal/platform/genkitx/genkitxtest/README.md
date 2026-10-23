# Genkit test fixtures

## Purpose
Scripted OpenAI-compatible and System One HTTP servers for core tests.

## Entry points
- `NewOpenAIServer`, `Turn`, `ToolCall`, `Request` script chat calls and inspect requests.
- `NewDecisionsServer` scripts decision answers, failures (`Fail`), slow answers (`Hold`) and a reported `usage.cost` (`ReportCost`).
- `OnRequest` (both servers) runs a hook for each request after it is recorded and before the answer is written: read state at the moment the provider is called, or block until a channel opens to order concurrent answers. The hook gets the request context, so a blocked hook must also wait on `ctx.Done()`.
- `Turn.Cost` makes a chat turn report `usage.cost` like OpenRouter; nil leaves it out like a provider that does not price calls.

## Dependencies
- Uses: Go `httptest`.
- Used by: `genkitx` and chat tests.

## Run & test
```bash
cd backend-core && go test ./internal/platform/genkitx/...
```

## Conventions
One turn or answer is consumed per successful request. An empty queue answers 500; `Hold` (a `Turn` field, or `DecisionsServer.Hold` for every request) returns on client cancellation.

## Common failures
- Unexpected 500: push enough turns or answers before the call.
