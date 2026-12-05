# costmask

## Purpose
Server-side money redaction for RBAC (spec §5.5, plan D12). A member without `usage.read` must never receive a `costUsd`; the server omits it, the UI does not merely hide it.

## Public API
- `Cost{USD *float64, Hidden bool}`: a response field type. With `json:"costUsd,omitzero"` a hidden cost drops the key; a visible one marshals as the amount, or `null` when nothing was priced (the admin's wire shape is unchanged). `Mask(usd, seeMoney)` builds it.
- `StripFrame(frame)`: a chat `FrameFilter` that removes `costUsd` from the `data-usage` chunk of the live SSE and passes every other chunk through unchanged. An unreadable usage chunk is dropped.
- `StripParts(parts)`: the same for a stored message's parts (history reads).

## Dependencies
Standard library only.

## Run & test
```bash
cd backend-core && go test ./internal/platform/costmask -count=1
```

## Conventions
- Callers decide with `principal.Can(permission.UsageRead)` (the admin always can). With no principal (worker, widget visitor, MCP key) nothing is masked here: those callers have their own filters.
