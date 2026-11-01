# canonicaljson

Canonical-JSON SHA-256 shared by `chat/service.InputSHA256` (tool input audit and approval resume check) and
`platform/mcpx.Fingerprint` (MCP tool definition drift), so one algorithm decides "same JSON".

- `SHA256(value any) (string, error)` — marshal, decode with `UseNumber`, re-marshal (sorted keys, numbers as sent), hex SHA-256.
- Used by: `chat/service`, `platform/mcpx`. Depends on the standard library only.
- Errors are returned raw; each caller maps them to its own catalog code.
