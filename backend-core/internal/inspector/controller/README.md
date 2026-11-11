# internal/inspector/controller

## Purpose

Run inspection and the join between recorded steps, usage and trace links; HTTP decoding, service calls and DTO responses.

## Entry points

- `inspector_controller.go`: `NewInspectorController`, `InspectorController`.

## Dependencies

- Uses: `internal/auth/middleware`, `internal/errors`, `internal/inspector/dto`, `internal/inspector/service`, `internal/platform/httpx`
- Used by: `cmd/core` route wiring.

## Run & test

```bash
cd backend-core
go vet ./internal/inspector/controller
go test ./internal/inspector/controller -count=1
```

## Conventions

The org comes from RequireOrg and the user from the session. Malformed, unknown or inaccessible run ids return NOT_FOUND; the service verifies conversation ownership.
