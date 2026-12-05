# Membership client

## Purpose
Calls from the membership domain to outside systems. Today: `SentMarker`, the Redis claim that makes the invitation email job idempotent by outbox id.

## Entry points
- `client.NewSentMarker(redis)`; `service.InviteEmailHandler` uses `Claim`, `Complete` and `Release`.

## Dependencies
- Uses: Redis. Used by: `service/invite_email_handler.go`, `cmd/core/invite_email.go`.

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestInviteEmail -p 1 -count=1
```

## Conventions
- **Claim, then confirm.** A plain "seen" flag set before sending would drop the mail when SMTP fails and the entry is redelivered. `Claim` is `SET NX` with a lease (`sending`), `Complete` stores `sent` for the invitation lifetime, `Release` deletes the claim after a failed attempt. A crash mid-send frees the claim after the lease. Redis SETNX was chosen over a table because the jobs package has no per-message idempotency of its own and the key is short-lived.
- Residual risk: a crash between the SMTP accept and `Complete` can send one duplicate after the lease; losing an invitation was judged worse.
