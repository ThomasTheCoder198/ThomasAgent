# Base62

## Purpose

Draw unbiased random base62 strings from an `io.Reader`. Widget keys, visitor ids and MCP key secrets use it so the rejection-sampling rule lives in one place.

## Entry points

- `Random(random, n)`: `n` base62 characters; bytes at or above 248 are skipped so every character is equally likely.
- `Is(s)`: whether `s` has only base62 characters.

## Dependencies

- Uses: Go standard library only.
- Used by: `widget/model` (`NewPublicKey`, `NewVisitorID`), `mcpserver/model` (`NewSecret`).

## Run & test

```bash
cd backend-core
go test ./internal/platform/base62 -count=1
```

## Conventions

Pass `crypto/rand.Reader` in production; tests pass a fixed reader. The functions never log what they draw.
