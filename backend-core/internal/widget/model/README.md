# Widget model

`visitor.go` defines `Visitor`, `VisitorPage`, `VisitorConversation`, and `VisitorTranscript`. Transcript messages retain stored parts and metadata for the operator view; JSON mapping lives in `dto`.

## Purpose
Domain types and rules of the widget registry. No I/O.

## Entry points
- `Widget`, `WidgetInput`, `WidgetView`, `InputLimits` (`widget.go`); `NormalizeInput` validates and normalises; `ChangedFields` names the differing settings for audit; `EmbedSnippet`.
- `NormalizeOrigin` (`origin.go`): the one origin form the allowlist stores (R3).
- `NewPublicKey`, `IsPublicKey` (`key.go`): the `wk_` + 24 base62 key (R4), drawn without modulo bias.

## Dependencies
- Uses: named catalog errors, `github.com/google/uuid`, the existing `golang.org/x/net/idna` dependency
- Used by: `widget/repository`, `widget/service`, `widget/dto`, `widget/controller`

## Run & test
```bash
cd backend-core
go test ./internal/widget/model -count=1
```

## Conventions
Errors name a field or an origin index, never a submitted value. Caps use `float64`, like the budget code, with decimal half-away-from-zero rounding to the `numeric(12,4)` scale before storage. Normalising a stored cap again leaves it unchanged.

IDN hosts are lower-cased and converted to ASCII punycode, matching browser origin serialization and CSP sources. Unicode and punycode entries therefore de-duplicate to the same exact origin.
