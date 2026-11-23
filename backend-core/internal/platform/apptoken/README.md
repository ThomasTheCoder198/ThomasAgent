# App token

## Purpose
Signs the per-call App token core sends to ragx and to Custom Apps (spec §3, §6.1): EdDSA, `typ thomas-app+jwt`, 60 s. It does not make the calls; `internal/platform/ragx` and the Custom App client do.

## Entry points
- `NewAppTokenSigner`, `Signer.Issue` and `Signer.Sign`: build one token per call. `Issue` also returns the `jti` (`Issued{Token, ID}`) so callers can log the call without the token.
- `LoadSigningKey`: reads the PKCS#8 PEM key from `CORE_APP_SIGNING_KEY` or `CORE_APP_SIGNING_KEY_FILE`.
- `PublicKey{ID, Key}`, `Signer.PublicKeys()` and `ParsePreviousPublicKeys(raw)`: the keys a verifier needs. `PublicKeys` lists the current key (derived from the signing key, kid `CORE_APP_SIGNING_KEY_ID`) first, then the keys of `CORE_APP_PREVIOUS_PUBLIC_KEYS` (`kid=base64std,kid=base64std`, the value encoding of ragx's `RAG_CORE_PUBLIC_KEYS`) in config order; a repeated kid is listed once and the current key wins. The result is a copy. `customapp/controller` serves it as the JWKS.
- `ScopeOrgProvision`, `ScopeKBRead`, `ScopeKBWrite`, `ScopeJobsAdmin`: one scope per call. `ScopeJobsAdmin` (`jobs:admin`) covers ragx's `/v1/jobs/*` (dead letters, ingest summary); its token carries `oid` and no `kb`.
- `ToolScope(name)` produces the `tool:<name>` scope for signed tool calls (ragx and Custom Apps).
- `Claims` optional fields for Custom Apps: `Audience` (the App's id; empty = the configured audience, ragx), `Channel` (`ChannelApp`, `ChannelWidget` or `ChannelMCP`), `AgentID` and `VisitorID`. Payload field order: `iss, aud, oid, kb, ch, aid, vid, scp, rid, jti, iat, exp`; `kb`, `ch`, `aid`, `vid` are omitted when empty, so a ragx token without them is byte-identical to before.

## Dependencies
- Uses: `golang-jwt/jwt/v5`, `config.AppConfig`, `requestid`, `tenant`.
- Used by: `internal/platform/ragx`, whose `Caller` signs one token per call to ragx.

## Run & test
```bash
cd backend-core
go test ./internal/platform/apptoken/... -count=1
```

## Conventions
- `oid` comes only from trusted tenant context, and the platform tenant can never be signed.
- `Issue` refuses (`ErrInternalError` caused by `ErrAppTokenClaimsInvalid`) an unknown channel, a `VisitorID` without `ChannelWidget` or `ChannelMCP` (or either of them without one; for `mcp` it is the MCP key id as a UUID string), and an `AgentID` that is not a canonical UUID. `ch=widget` and `vid` only say that the call came from the public widget; the App decides what that identity may do.
- `rid` must equal the `X-Request-Id` sent with the call (the ragx client takes both from one context value).
- The payload is byte-identical to `contracts/app-token.json` (`valid[]`, ragx tokens, and `customApp[]`, Custom App tokens). The header is compared as JSON, because golang-jwt sorts header keys.
- Keys are PKCS#8 PEM, from a value or a mounted file. Errors never contain key material.
- `ParsePreviousPublicKeys` is strict: a blank value is no keys, but an entry without `=`, with an empty kid, with a bad base64 value, with a value that is not 32 bytes, or an empty entry (`a=…,,b=…`) is `ErrAppPreviousPublicKeysInvalid`, naming the entry's kid or position and never a key. `cmd/core` calls it at startup (`initClientContainer`), so a typo stops `serve`, `worker` and `eval`; `NewAppTokenSigner` (signature unchanged) publishes no previous keys when handed an invalid value. `config` cannot call it (import cycle), so the config check covers `CORE_APP_JWKS_MAX_AGE` only.

## Common failures
- `ErrAppSigningKeyMissing` at startup → set `CORE_APP_SIGNING_KEY_FILE` (dev: `deploy/ragx/dev-app-signing-key.pem` from `task ragx:dev-key`).
- ragx answers 401 `APP_TOKEN_INVALID` (`unknown_kid`) → `CORE_APP_SIGNING_KEY_ID` is not in ragx's `RAG_CORE_PUBLIC_KEYS`.

## Conversation claim `cv` (M5 5.2)

`Claims.ConversationID` is written as the payload's first field `cv` (the order of `contracts/app-token.json`) when set, and refused unless it is the lower-case canonical UUID. New scopes: `ScopeAttachmentRead` (`attachment:read`), `ScopeAttachmentWrite` (`attachment:write`), `ScopeAttachmentSearch` (`tool:attachment_search`). `TestSign_MatchesTheSharedVector` also signs the vector's `attachment[]` cases byte for byte.
