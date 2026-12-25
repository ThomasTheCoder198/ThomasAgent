# App manifest

## Purpose

Parses and validates a Custom App manifest (YAML) into `appmodel.Manifest` plus a content hash. It owns the schema copy, the closed-schema rules, the deny loader and the size/time limits. It does not store anything: the registry service (task 3a.1-4) persists what `Parse` returns.

## Entry points

- `Parse(raw, Limits)` — returns the manifest with defaults applied, the hex sha256 of its canonical JSON, or `VALIDATION_FAILED` with `details.fields[]` (`field` is a JSON-pointer-like path such as `tools/0/timeoutMs`, `code` one of the `errors.FieldCode*` constants).
- `CompileInputSchema(schema)` — compiles one tool `inputSchema` with the deny loader; `Parse` uses it to reject a schema that does not compile, and the call path (3a.3-2) uses it to validate model input.
- `export_test.go` exposes the embedded schema (`SchemaJSON`) to the drift test against `contracts/app-manifest.schema.json`, and the deny loader's call count to the `$ref` test.
- `app-manifest.schema.json` — copied from `contracts/` by `task gen` and embedded; never edit it here.
- `closed.go` — the extra rules over each `inputSchema`; `limits.go` — `Limits` and the named constants (`maxSchemaDepth`, `defaultTimeoutMS`, field paths).

## Dependencies

- Uses: `santhosh-tekuri/jsonschema/v6`, `gopkg.in/yaml.v3`, `customapp/model`, `platform/outbound` (`ValidateStaticURL`), `platform/scopekey` (`Is`; it moved out of `platform/ragx` in 3a.4-2 so `ragx.KBManifest` can import this package), `internal/errors`.
- Used by: the App registry service (3a.1-4) and, for ragx's own manifest, `ragx.KBManifest` (3a.4-2, `RequireService: false`).

## Run & test

```bash
cd backend-core
go test ./internal/customapp/... -count=1
```

## Conventions

`Parse` runs these stages in order and stops at the first one that reports any field, returning all fields of that stage together:

1. Size: more than `Limits.MaxBytes` → `manifest` `TOO_LARGE`.
2. YAML: exactly one document, string keys only, no duplicate keys, no aliases → else `manifest` `INVALID`. The decoded value is marshalled to canonical JSON (map keys sorted); its sha256 is the hash, taken before defaults, so comments, key order and quoting do not change it.
3. Schema: the document is validated against the embedded schema. A `required` failure names the missing property (`REQUIRED`); everything else is `INVALID`.
4. Closed schemas (R14), per `tools/<i>/inputSchema`: every object schema has `additionalProperties: false`; `patternProperties` (any value) and any explicit `additionalProperties` other than `false` are rejected at every subschema (`NOT_CLOSED`). `propertyNames` and `unevaluatedProperties: false` remain allowed. `$ref` only `#/$defs/…`, no `$id`, no other `$schema` than 2020-12 (`REMOTE_REF`); depth ≤ 8 (`TOO_DEEP` at the root); no `kb_id`/`tenant_id`/`org_id` property (`SCOPE_KEY`); the root is `type: object`. Every subschema keyword is walked, including `$defs`, `anyOf`, `items` and `not`.
5. Compile: each `inputSchema` must compile alone (`INVALID`).
6. Tools: unique names (`DUPLICATE`), effective `timeoutMs` (including the 10000 ms default) ≤ `Limits.MaxTimeout`, route without `..` or `//` (the schema pattern alone allows both).
7. Service: required when `Limits.RequireService` (`REQUIRED`); `service.baseUrl` must pass `outbound.ValidateStaticURL` (`URL_NOT_ALLOWED`).
8. Defaults: `timeoutMs` 10000, `failureMode` skip, `readOnly` false, `idempotent` = `readOnly`, `public` false.

The compiler's loader refuses every URL and counts calls. A remote `$ref` is stopped by stage 4 before the compiler could ask for it, so the count stays zero (`LoaderCallsForTest`).

## Common failures

- `TestSchema_MatchesContract` fails → the contract schema changed → run `task gen`.
- A valid-looking schema is rejected with `NOT_CLOSED` → an object schema (including an `anyOf` branch or a `$defs` entry) lacks `additionalProperties: false`, declares another value for it, or contains `patternProperties`.
