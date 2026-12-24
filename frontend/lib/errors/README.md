# Frontend error catalog

## Purpose

Provides the generated shared error definitions for frontend consumers.

## Entry points

- `is-error-code.ts`: `isErrorCode`, the one check that a string from outside is a catalog code.
- `codes.gen.ts`: `ErrorCode` and `errorDefinitions` with `httpStatus`, retryability, and localized messages.
  Includes authentication, internal service-token validation, and provider/model registry errors.
- [Glossary](../../../docs/glossary.md): shared error and response terminology.

## Dependencies

- Uses: contracts/errors.yaml through the Go catalog generator.
- Used by: frontend API error handling as it is implemented.

## Run & test

```bash
task gen
task test:contracts
```

## Conventions

Never edit generated code. Register codes in contracts/errors.yaml and regenerate.

## Common failures

- Missing code: register it in the catalog and run task gen.
- Stale output: run task gen and review the generated diff.

## Organization deletion

Generated ORG_NOT_DELETABLE and ORG_DELETING messages feed the existing lib/notify.ts Sonner mapping for the org danger action.

## Organization restore window (2026-11-14)

ORG_NAME_TAKEN and ORG_RESTORE_CONFLICT are generated catalog errors used by restore notifications.
