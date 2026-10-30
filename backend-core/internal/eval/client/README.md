# Eval client

## Purpose
Calls to outside APIs and SDKs: core's own HTTP API as a black box, the SSE stream parser, ragx's KB and file API through core's forwarder, the Genkit judge call.

`KBClient.RetryFile` requeues an existing failed ragx file by id during a setup rerun, preserving its sha256 identity.

`ParseStream` joins each source's blocks by `blockId` with the `kb_search` result and keeps both the text and the `[n.k]` label (`Source.BlockTexts`, `BlockLabels`) so the runner can resolve `[n.k]` citations (6.1-9). A stream that ends in an `error` part returns the error together with a `Turn` holding only the run id (as does `ChatClient.Ask`), so the runner can count a failed chat's cost. Each `tool-output-error` part's catalog code is kept in `Turn.ToolErrorCodes` (the stream still finishes); the runner retries a turn degraded by a retryable one (R-8q).

## Entry points
- `ChatClient` (`chat_client.go`), `ParseStream` (`stream.go`), `KBClient` (`kb_client.go`), `GenkitGenerator` (`genkit_generator.go`)

## Dependencies
- Uses: `platform/ragx`, `platform/genkitx`, `appproxy/model` (scopes), `auth/util` (CSRF header), `eval/model`, `eval/service` (generator types)
- Used by: `cmd/core` (eval command)

## Run & test
```bash
cd backend-core
go test ./internal/eval/client -count=1
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14.
