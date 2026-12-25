# Widget model

`visitor.go` defines `Visitor`, `VisitorPage`, `VisitorConversation`, and `VisitorTranscript`. Transcript messages retain stored parts and metadata for the operator view; JSON mapping lives in `dto`.

## Purpose
Domain types and rules of the widget registry. No I/O.

## Entry points
- `Widget`, `WidgetInput`, `WidgetView`, `InputLimits` (`widget.go`); `NormalizeInput` validates and normalises; `ChangedFields` names the differing settings for audit; `EmbedSnippet`.
- `NormalizeOrigin` (`origin.go`): the one origin form the allowlist stores (R3).
- `NewPublicKey`, `IsPublicKey` (`key.go`): the `wk_` + 24 base62 key (R4), drawn without modulo bias by `platform/base62`.

## Dependencies
- Uses: `chat/model` (source-id prefix, metadata key), `chat/uistream`, `conversation/model`, `platform/base62`, `platform/ragx`, named catalog errors, `github.com/google/uuid`, the existing `golang.org/x/net/idna` dependency
- Used by: `widget/repository`, `widget/service`, `widget/dto`, `widget/controller`

## Run & test
```bash
cd backend-core
go test ./internal/widget/model -count=1
```

## Conventions
Errors name a field or an origin index, never a submitted value. Caps use `float64`, like the budget code, with decimal half-away-from-zero rounding to the `numeric(12,4)` scale before storage. Normalising a stored cap again leaves it unchanged.

IDN hosts are lower-cased and converted to ASCII punycode, matching browser origin serialization and CSP sources. Unicode and punycode entries therefore de-duplicate to the same exact origin.

## Visitors and tokens (M7 7.3-1)
`visitor_identity.go`: `NewVisitorID` / `IsVisitorID` (`vis_` + 22 base62, drawn by `platform/base62`), `NewCredential` (32 random bytes, base64url), `HashCredential` / `CredentialMatches` (SHA-256, constant-time compare), `NormalizeIdentity` (name 1-100 runes, bare email at most 254 runes), `VisitorClaims`, `PublicConfig`, `SessionInput`, `Session`.

## Request logging metadata

`request_widget.go` keeps a server-resolved widget id in request-local atomic storage for the access log. It grants no authority; tenant and visitor claims remain separate.


`FilterPart(uistream.Part, CitationVisibility)` is the shared R9 allowlist for encoder chunks and stored parts. `FilterMessages` projects copies, preserving only runId metadata. Snippet citations omit fileId/blockIds; viewer citations retain them. Unknown parts and approval states fail closed. Run `go test ./internal/widget/model`.

`FilterFrame(frame, visibility)` is the live twin of `FilterMessages`: it decodes one encoded stream chunk, runs `FilterPart`, and drops `[DONE]`, non-JSON and refused parts. The golden `chat/uistream/testdata/kb-run.widget.sse` is `kb-run.sse` after this filter. `FindSource` / `SourceRef` / `SourcePreview` back the viewer preview.
