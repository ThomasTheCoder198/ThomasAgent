# genkitx

## Purpose

Pins Genkit and verifies the provider behavior required by the M2 agent run loop with local contract fixtures. The registry builds chat and decision models, maps provider errors, and extracts usage; its tests use local provider fixtures.

## Entry points

- `NewModelRegistry` (`registry.go`) caches one OpenRouter chat instance per endpoint, or one compatible chat/decision instance per provider and key version.
- `ChatModel.Options` applies the requested output token cap to every chat kind (OpenRouter, OpenAI-compatible, Anthropic `max_tokens`, Google `maxOutputTokens`).
- Chat kinds: `openrouter`, `openai`/`openai_compatible`/`ollama` (compat), `anthropic` and `google`. Anthropic uses the Genkit Anthropic plugin; the stored base URL may be `https://api.anthropic.com/v1` or an Anthropic-compatible gateway such as `https://token-plan-sgp.xiaomimimo.com/anthropic`, and `AnthropicEndpoint` drops a trailing `/v1` because the SDK adds `/v1/messages`. Google uses `googlegenai`; `GoogleEndpoint` splits `…/v1beta` into host and API version. Keys come only from the provider row (a missing key is rejected before any request, so no environment variable is ever used), instances are cached per key version, and every plugin uses the guarded outbound HTTP client (the Google SDK has no retry option here, so it makes one attempt). `azure` stays `kind_not_supported`: it needs a deployment name and api-version the provider row does not carry. The `decision` role is OpenRouter-only: `Decision` rejects every other kind.
- `genkitxtest.NewAnthropicServer` / `NewGoogleServer` — scripted Anthropic Messages and Gemini generateContent fixtures (JSON and SSE, tool calls, usage).
- `ToAppError` (`errors.go`) maps Genkit and provider failures to catalog errors; `UsageOf` (`usage.go`) extracts tokens and reported cost.
- `contract_test.go` — checks provider key isolation, streamed tool requests and reasoning, tool response messages, and System One decisions.
- `genkitxtest.NewOpenAIServer` and `genkitxtest.NewDecisionsServer` — scripted provider fixtures for core tests.

## Dependencies

- Uses: `github.com/firebase/genkit/go` at `v1.13.2-0.20261015143913-59ba69c57cb1`, OpenAI Go v1.8.2, and the core request ID context.
- Used by: `llmprovider/service` model probes and later M2 runtime tests.

The Genkit pseudo-version pins a main-branch commit because the latest tag does not include the System One plugin required by the OpenRouter Decisions API.

## Run & test

```bash
cd backend-core
go test ./internal/platform/genkitx/... -count=1
```

## Conventions

A Genkit bump must keep `contract_test.go` green. `genkitxtest` is test support only.

`WithAttempts` + `CountAttempts` (transport wrapper) count the HTTP attempts of one model call, so retries show in `llm.call`. The Settings model Test uses a second registry with no retry budget (`ClientContainer.ProbeRegistry`): one Test is one attempt, bounded only by `CORE_LLM_PROBE_TIMEOUT`.

## Common failures

- A contract test fails after a bump → read the pinned module source and check the provider wire shape; do not patch the run loop around it.

## Image parts (M5 5.3-1)

All four chat adapters send an `ai.NewMediaPart` with a `data:` URL: compat and OpenRouter as an OpenAI `image_url` part, Anthropic as an `image` block with a base64 `source`, Google as `inlineData`. `image_parts_test.go` records each request body from the fixture servers (`TestCompatOAI_SendsImageURLPart`, `TestAnthropic_SendsImageBlock`, `TestGoogle_SendsInlineData`), so no provider kind needs an image fallback and `chat/service.nativeImages` checks only the policy and the `vision` capability. If a Genkit bump or a new kind loses image support, `nativeImages` must start refusing that kind and this paragraph must say so.
