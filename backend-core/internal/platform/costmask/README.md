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

## Which money is hidden
- **Hidden without `usage.read`: spent or consumed money**, i.e. anything measured from the ledger: the run, step and `data-usage` costs, MCP key `spendTodayUsd`, widget `todaySpendUsd`, widget visitor `spendUsd`, and the `*Usd` costs of an eval report (that report is not served on any HTTP route today, so nothing is stripped at runtime).
- **Visible to anyone who can read the feature: configured limits**: `dailyCapUsd` (MCP key), `dailyUsd` and `visitorDailyUsd` (widget). They are settings a member with `*.update` must be able to edit.
- `Amount(v, see)` wraps a measured sum that is never unknown; `Mask(&v, see)` one that can be null. Controllers decide with `membermiddleware.SeesMoney(ctx)` (false only for a principal without `usage.read`). The admin's wire shape is unchanged: a visible `Cost` marshals as the plain number (or null) it was.
