# Chat control

## Purpose
Delivers Stop and Steer to the worker that is running a chat run, on any replica (amendment W6, ruling PW-2b6). Both
are a Redis key plus a publish on the run's one control channel: the key survives a message nobody was listening for,
the publish wakes a listener at once. A worker holds one Redis subscription per run for both signals.

## Entry points
- `Bus.Stop(ctx, runID, until)` (`bus.go`): `SET run-stop:{runId} 1 EXAT until`, then `PUBLISH run-control:{runId}
  stop`. `until` is `deadline_at + finish timeout`. Idempotent; a time in the past is accepted (the key is gone at
  once).
- `Bus.IsStopped(ctx, runID)`: whether the key exists.
- `Bus.Steer(ctx, runID, text, maxPending, until)` (`steer.go`): a Lua script appends to the list `steer:{runId}` unless it
  already holds `maxPending` texts (`STEER_QUEUE_FULL`, a 429; the cap is checked in Redis, so every API replica shares it)
  and sets `PEXPIREAT until`, then publishes `steer` on the control channel. `until` is `deadline_at + finish timeout`; a
  time in the past is accepted and the text is gone at once. The caller proves the run is its own first (the service does,
  through the tenant-scoped `ActiveRun`); the key carries only the run id, like the stop key.
- `Bus.Subscribe(ctx, runID)` returns a `Subscription`: `Stopped()` fires once, on a published stop or when a key
  check finds the key; `Check(ctx)` reads the key (the executor calls it between steps and before each tool batch);
  `Steered()` carries one token while steer texts wait (one token covers however many); `DrainSteer(ctx)` takes every
  waiting text, oldest first, in one Lua call, so two drains never return the same text; `Close()` releases the Redis
  subscription.

## Dependencies
- Uses: go-redis, named catalog errors.
- Used by: `chat/worker` (subscribes), `chat/service` (the run drains steer; `ChatService.Stop`, `SteerService.Steer` push), `cmd/core` (wiring).

## Run & test
```bash
cd backend-core
go test ./internal/chat/control -count=1 -p 1      # Redis testcontainer
```

## Conventions
- **Subscribe first, then check the keys.** `Subscribe` waits for Redis to confirm the subscription before it reads the
  stop key and the length of the steer list, so a stop or steer sent before it is found by its key (a steer pushed while
  the job still waited for a worker puts a token in `Steered()` at once) and one sent after by the channel; none falls
  between. When Redis cannot answer the length check it wakes anyway; the drain then reports the failure.
- Keys and the channel are per run id, so a stop or steer never reaches a later run.
- A drain takes everything and deletes the list; the run adds each text as a user turn and emits `data-steer`. A text that
  is drained but never used (the run dies first) is lost; steer is best effort and a run never fails on it.
- Always `Close` the subscription (the worker does it when the run ends); an open one holds a Redis connection.

## Common failures
- `STEER_QUEUE_FULL` → `CORE_CHAT_STEER_MAX_PENDING` texts already wait → the run has not reached a step boundary yet; it
  drains between steps and once more after its answer, so retry shortly.
- A steer is accepted (202) but the answer ignores it → it arrived after the run's last look (it expires with the run) or
  the run had no step left (`CORE_CHAT_MAX_STEPS`) → the worker logs `chat steer applied` (`run_id`, `count`) when it uses one.
- Stop has no effect → the run's worker could not subscribe (the run then ends `RUN_INTERRUPTED`) or the run already
  ended → check the worker log for `chat run cannot start` with the run's `request_id`.
