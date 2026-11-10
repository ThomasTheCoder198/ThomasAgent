# Eval service

## Purpose
Business rules of `core eval`: the runner (estimate, gate, loop, metrics, report), the judge, the estimator, the setup resume logic and the read-only budget gate.

Setup retries an existing failed file by id and never uploads a duplicate. A missing source or citation scores zero on the applicable judge metric, keeping paired item IDs stable. An unused fast route reports zero precision with `n: 0` so the set-level score remains finite. Budget-stopped reports use the comparator-rejected `e2e-incomplete` kind.

**Concurrency (6.1-9).** `scoreItems` runs at most `CORE_EVAL_CONCURRENCY` items at once (chat, judge and ledger reads of one item stay in one goroutine). Results are stored by input index, so `items`, `perItem` and `skipped` keep the set's order whichever item finishes first. The gate is still read before every chat turn and judge call; a budget stop ends dispatch, items in flight finish, items never started are `skipped_not_run` and the report is incomplete, so a stop can overshoot by at most the calls already in flight. `eval.max_run_usd` stays an estimate-time refusal.

**Provider retries (6.1-9).** An item whose chat ended in `PROVIDER_UNAVAILABLE`, `LLM_PROVIDER_UNREACHABLE`, `DEPENDENCY_TIMEOUT`, `RATE_LIMITED` or `RAGX_UNAVAILABLE` (`retryableChatCodes`; narrower than `platform/retry.IsRetryable`) is asked again from its first warm-up turn in a fresh conversation, up to `CORE_EVAL_ITEM_RETRIES` times, waiting `platform/retry.Backoff` (jitter, `ITEM_RETRY_BASE_DELAY`..`MAX_DELAY`) between attempts, then it is `error` and skipped. A failed attempt's ledger cost (its run id survives a failed stream) is reported as `cost.retryCostUsd`, apart from `perRunUsd` like warm-up. Judge failures are not retried.

**Degraded answers (R-8q).** A chat can finish although a tool call inside it failed (`tool-output-error`, e.g. kb_search with `RAGX_UNAVAILABLE`, which is how core reports a ragx 5xx such as a provider failure inside ragx search), and its answer is then built on less evidence. When the scored (final) turn carries a tool error with one of `retryableChatCodes`, the item is retried the same way (same `CORE_EVAL_ITEM_RETRIES` budget, fresh conversation, backoff; the attempt's cost goes to `cost.retryCostUsd`). Still degraded after the retries, it is `skipped_degraded` (outcome `errorCode` is the tool's code), never judged, listed in `skipped` and counted in `counts.skippedDegraded`; compare then drops it. Warm-up turns are not checked.

**Metric definitions (6.1-9, one place).** A metric's `perItem` score is the mean of the item's judge repeats (a retrieval metric has one value). `runs[r]` is the mean of repeat r over the same ids as `perItem`; an item that applies but was not judged (an answer with no source, no cited pair) is a zero in every run. `value` is the mean of `runs`, so it always equals the mean of `perItem`. B2 broke this: the runs skipped the zero-filled items (faithfulness runs averaged 0.716 while `value` was 0.632; citationPrecision runs `[1,1,1]` came from one item). Which judged metrics a category is scored on is the table `categoryUnscoredMetrics` (`metrics.go`): A1 (smalltalk) is not scored on faithfulness, answerCorrectness or citationPrecision (no judge call, no zero), only answerRelevance and the router's precision.

**Citations (6.1-9).** The model cites `[n]` (source S{n}) or `[n.k]` (block k of S{n}; `chat/service/prompt.go`, ragx `LABEL_FORMAT`). `citationPairs` reads both: `[n.k]` takes that block's text through the label `ParseStream` joins from the `kb_search` result, `[n]` all blocks of S{n}. Pairs are one answer line with all of its markers' evidence. The `--pairs-out` extractor is this same function.

An opt-in `RunInput.CitationPairsOut` collects cited pairs from scored A2/A6 turns after the report is built; the CLI writes them outside the content-free report for the Jev citation sweep.

`CandidateService` (6.1-7) copies an answered turn into `eval_candidates` from the stored conversation: it validates the label before any read, looks the run, conversation and messages up in the Inspector's order (a miss stops the lookup; an outage stays an outage), checks the session user owns the conversation, trims each text field to `CORE_EVAL_CANDIDATE_MAX_RUNES` and inserts inside one transaction. `CandidateExporter` turns an org's candidates into export lines.

## Entry points
- `candidate_service.go` (`CandidateService`: `Add`, `List`, `Delete`; consumer-declared `RunSource`, `ConversationSource`, `MessageSource`), `candidate_export_service.go` (`CandidateExporter`)
- `jev_sweep_service.go` (`JevSweepService`: `Sweep` routes each item once and evaluates all thresholds offline; `CitationAgreement` compares Jev with the judge per pair; both gate and ledger every Jev call and return nothing on a refusal), `runner_service.go`, `runner_loop.go`, `judge_jobs.go`, `metrics.go`, `report_builder.go`, `judge_service.go`, `estimator.go`, `setup_service.go`, `budget_gate.go`

## Dependencies
- Uses: `chat/service` (decider types), `eval/model`, `eval/repository` (judge spend), `usage/service` (ledger record, price lookup), `budget/model`, `llmprovider/model`, `platform/config`
- Used by: `cmd/core` (eval command)

## Run & test
```bash
cd backend-core
go test ./internal/eval/service -count=1
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14.

Judge independence checks cover the four core roles: chat.default, chat.fast, vision and decision. eval_judge remains a ledger-only label.
