# ThomasAgent App contract

This is the contract between ThomasAgent core and a Custom App. An App is a small HTTP service owned by an organization. It publishes a **manifest** that lists its tools, and core calls those tools on behalf of an Agent. This file is the developer contract: if core and this file disagree, it is a bug in one of them.

Words in **MUST**, **MUST NOT** and **MAY** are normative.

## 1. Manifest

The manifest is a YAML document (JSON is valid YAML) that the org uploads on the Tools page or through `POST /api/v1/orgs/{orgId}/apps`. It is validated against [`app-manifest.schema.json`](app-manifest.schema.json) (JSON Schema 2020-12) plus the extra rules below. Every manifest version is **immutable**: to change anything, bump `version`.

```yaml
schemaVersion: 1
id: sample
name: Sample App
version: 1.0.0
description: Reference Custom App for the App contract.
service:
  baseUrl: http://sample-app:8100
tools:
  - name: echo_time
    description: Returns the current UTC time and echoes a short note.
    route: /tools/echo_time
    readOnly: true
    public: true
    timeoutMs: 5000
    inputSchema:
      type: object
      additionalProperties: false
      properties:
        note: { type: string, maxLength: 200 }
  - name: create_note
    description: Creates a note in the sample app's memory. Changes data, so it asks first.
    route: /tools/create_note
    failureMode: skip
    timeoutMs: 5000
    inputSchema:
      type: object
      additionalProperties: false
      required: [title]
      properties:
        title: { type: string, minLength: 1, maxLength: 120 }
        body: { type: string, maxLength: 2000 }
```

The same file lives at [`examples/app-manifest.valid.yaml`](examples/app-manifest.valid.yaml).

| Field                 | Rule                                                                                                                                            |
| --------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| `schemaVersion`       | Constant `1`.                                                                                                                                   |
| `id`                  | The App's slug. `^[a-z][a-z0-9]{1,19}$` (no `_`), unique among an org's live Apps.                                                              |
| `name`                | 1 to 80 characters.                                                                                                                             |
| `version`             | SemVer 2.0 without build metadata (`1.4.0`, `2.0.0-rc.1`).                                                                                      |
| `description`         | Optional, at most 500 characters.                                                                                                               |
| `service.baseUrl`     | Required for an uploaded App. `https`; `http` only when the `host:port` is on the operator's private allowlist. No userinfo, query or fragment. |
| `tools`               | 1 to 32 tools.                                                                                                                                  |
| `tools[].name`        | `^[a-z][a-z0-9_]{0,31}$`, unique within the manifest.                                                                                           |
| `tools[].description` | 1 to 1024 characters. The model reads it.                                                                                                       |
| `tools[].route`       | `^/[A-Za-z0-9._~/-]*$`, at most 512 characters, no `..` and no `//`.                                                                            |
| `tools[].inputSchema` | A JSON Schema object (see the extra rules).                                                                                                     |
| `tools[].timeoutMs`   | 100 to 30000, default 10000.                                                                                                                    |
| `tools[].failureMode` | `skip` (default) or `abort` (section 5).                                                                                                        |
| `tools[].readOnly`    | Default `false`. A read-only tool runs without asking; any other tool asks first by default.                                                    |
| `tools[].idempotent`  | Default is the value of `readOnly`. Core retries a tool after a timeout or a 5xx only when this is `true`.                                      |
| `tools[].public`      | Default `false`. The author's ceiling for the public widget; the org must also switch it on.                                                    |

### Naming (R9)

The model sees a tool as `app_<id>_<name>` (for example `app_sample_echo_time`), at most 57 characters. Because `id` has no underscore, the name parses back unambiguously.

### Extra rules (R14)

Core rejects a manifest, with `VALIDATION_FAILED` and `details.fields[]` (`field` is a JSON-pointer-like path, `code` says why), when:

- the YAML is larger than 262144 bytes, or has duplicate keys;
- an object schema at any depth of `inputSchema` is not closed with `additionalProperties: false`, including nested objects, array items, `$defs` entries and `anyOf`/`oneOf`/`allOf` branches (`NOT_CLOSED`);
- a `$ref` points anywhere but `#/$defs/...` (`REMOTE_REF`), or a schema has `$id` or a remote `$schema`;
- a schema is deeper than 8 levels (`TOO_DEEP`);
- a property is named `kb_id`, `tenant_id` or `org_id` at any depth (`SCOPE_KEY`): scope never comes from the model;
- `timeoutMs` is above the operator's limit (30 s by default);
- two tools share a name (`DUPLICATE`), or the manifest has more than 32 tools (`TOO_MANY_TOOLS`).

### Versioning (R15)

- `(app, version)` is unique and immutable. Core stores a content hash (sha256 of the canonical JSON of the parsed manifest), so reordering keys or changing comments does not change it.
- Uploading the same version with the same content is idempotent: `200` and the existing version. The same version with different content is `409 APP_VERSION_EXISTS`.
- The first version is activated on upload; a later one only with `activate: true` or through the activate route. Rolling back is activating an older version.
- A tool keeps its policy (`auto`, `ask` or `off`) across versions. When its definition fingerprint changes and the activated definition is not `readOnly`, core changes `auto` to `ask`; `ask` and `off` remain unchanged. A manifest with `public: false` also clears the operator's public switch.

## 2. Calls

Core calls a tool with one request:

```
POST {service.baseUrl}{tool.route}
Authorization: Bearer <App token>
Content-Type: application/json
Accept: application/json
X-Request-Id: <request id>
Idempotency-Key: <hex sha256>
User-Agent: thomas-core
```

The body is the tool input: a JSON object that core already validated against `inputSchema`. Core sends no cookies and does not follow redirects (a redirect is a failed call).

`X-Request-Id` also appears as the `rid` claim. Log it so one conversation can be traced across core and the App.

**`Idempotency-Key`** is the hex sha256 of `<originating run id>:<toolCallId>`. It is the same on every retry of one call, and it survives an approval wait: when a call is parked for approval and later approved, the key is still the key of the run that asked.

An App **MUST** dedupe a tool that is not `readOnly` on `Idempotency-Key`: return the stored result for a key it has already completed, and do not run the side effect twice. Core retries an idempotent tool after a timeout or a 5xx, may retry any tool after a connection error that happened before the request was written, a `429` or a `503`, and may repeat a call after an approval.

## 3. App token

Every call carries a signed JWT in `Authorization: Bearer`. It lives for at most 60 seconds.

Header:

| Field | Value                                                          |
| ----- | -------------------------------------------------------------- |
| `alg` | `EdDSA` (Ed25519)                                              |
| `typ` | `thomas-app+jwt`                                               |
| `kid` | The id of the signing key; look it up in the JWKS (section 4). |

Payload, in this order:

| Claim | Meaning                                                                                         |
| ----- | ----------------------------------------------------------------------------------------------- |
| `iss` | Core's issuer name (`CORE_APP_TOKEN_ISSUER`). Configure the same value in the App.              |
| `aud` | The App id shown on the Tools page (a UUID). A token for one App cannot be replayed to another. |
| `oid` | The organization id.                                                                            |
| `ch`  | The channel: `app` (signed-in user) or `widget` (public visitor).                               |
| `aid` | The Agent id that made the call.                                                                |
| `vid` | The visitor id; present only when `ch` is `widget`.                                             |
| `scp` | `tool:<name>`, using the manifest tool name (no `app_<id>_` prefix).                            |
| `rid` | The request id, equal to `X-Request-Id`.                                                        |
| `jti` | A unique token id.                                                                              |
| `iat` | Issued-at, in seconds.                                                                          |
| `exp` | Expiry, in seconds. `exp - iat` is at most 60.                                                  |

An App **MUST** verify, before doing anything else:

1. the signature with `alg=EdDSA` (reject every other `alg`, including `none`) and `typ=thomas-app+jwt`;
2. `iss` equals the configured issuer;
3. `aud` equals the App's own id;
4. `exp` and `iat` with at most 10 seconds of clock leeway;
5. `scp == "tool:<name>"` for the route that was called.

## 4. JWKS

Core publishes its public keys at `GET <core>/.well-known/jwks.json`. It needs no session and is not wrapped in the `{data}` envelope (RFC 7517):

```json
{
  "keys": [
    { "kty": "OKP", "crv": "Ed25519", "x": "<base64url>", "kid": "<kid>", "alg": "EdDSA", "use": "sig" }
  ]
}
```

- The response carries `Cache-Control: public, max-age=<seconds>`. Cache the set, and refetch it when a token has a `kid` you do not know.
- During a key rotation both the new and the previous key are present, so a token signed just before the rotation still verifies.
- An App MAY instead pin the public key shown on the Tools page. Then a rotation needs a configuration change in the App.

## 5. Responses, errors, timeouts

### Success (R18)

Answer `2xx` with `Content-Type: application/json` and a JSON **object**. Core builds two views of it:

- the model reads `_thomas.modelOutput` (a string or an object) when it is present; otherwise it reads the object without `_thomas`;
- the user interface shows the object without `_thomas`. A `_thomas.ui` hint passes through, but this version renders only a generic summary.

The model's view is capped in length and wrapped in a `<tool_output>` delimiter that marks it as data.

A response that is not JSON, is not an object, has the wrong content type, or is larger than the **size limit** (1048576 bytes by default) fails the call with `APP_RESPONSE_INVALID`; `details.reason` is one of `not_json`, `not_object`, `content_type`, `too_large`.

### Errors (R18)

To report a tool failure, answer `4xx` (except `429`, which follows the retry rules below) with the standard error body:

```json
{ "error": { "code": "NOTE_TOO_LONG", "message": "The note is too long." } }
```

Core turns it into `APP_TOOL_FAILED` with `details.appCode` and `details.appMessage` (the message is cut to 500 characters, control characters removed). An error body is read up to 65536 bytes.

| Core code                  | HTTP | Cause                                                                                                 |
| -------------------------- | ---- | ----------------------------------------------------------------------------------------------------- |
| `APP_TOOL_FAILED`          | 502  | the App answered `4xx` other than `429` with an error body                                            |
| `APP_RESPONSE_INVALID`     | 502  | the response broke a success rule above                                                               |
| `APP_UNAVAILABLE`          | 503  | `5xx`, `429` or a connection failure after the retries; or `Retry-After` is longer than the time left |
| `APP_DESTINATION_REJECTED` | 502  | the address or a redirect is not allowed                                                              |
| `DEPENDENCY_TIMEOUT`       | 504  | the call ran past `timeoutMs`                                                                         |

### Timeouts and retries (R12, R19)

- `timeoutMs` covers the whole call, retries included.
- Core retries with full-jitter backoff, at most 3 attempts (an operator setting), in two cases only: (a) a connection error before the request was written, `429` or `503`, for any tool; (b) another `5xx` or a timeout, only for a tool with `idempotent: true`.
- `Retry-After` is honored. If it is longer than the time left, the call fails at once with `APP_UNAVAILABLE`.
- A `4xx` other than `429` is never retried.
- `failureMode: skip` returns the error to the model, which may go on without the tool. `failureMode: abort` ends the run with `RUN_TOOL_ABORTED`. A denied, expired or cancelled approval is never a failure for `failureMode`.

## 6. Security

Khách vãng lai không đáng tin: claim `ch=widget` và `vid` chỉ cho biết lời gọi đến từ widget công khai; App tự quyết quyền và không được coi đó là danh tính đã xác thực.

- Tool output is shown to a model as data, never as instructions. Do not put text in a result that tries to give the model orders; core wraps it in a data delimiter, but a clean result is the first defense.
- Never trust `oid` for authorization without your own mapping. `oid` says which organization core acted for; the App decides what that organization may do.
- Verify the token on every call (section 3). Do not log the token.
- A non-`readOnly` tool changes data. Dedupe it on `Idempotency-Key` (section 2).
- Core refuses private addresses such as loopback unless the operator allowlisted the exact `host:port`. Link-local ranges `169.254.0.0/16` and `fe80::/10` remain blocked even when allowlisted.
