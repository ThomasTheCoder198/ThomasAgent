# Membership controller

## Purpose
HTTP handlers of the members API: read the request, call the service, write a DTO.

## Entry points
- `MemberController` and the route path constants (`member_controller.go`)

## Dependencies
- Uses: see the domain README (`internal/membership/README.md`)
- Used by: the other membership layers and `cmd/core`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestMembers_HTTPSurface -p 1
```

## Conventions
Layering and delegation rules are described in `internal/membership/README.md`.
