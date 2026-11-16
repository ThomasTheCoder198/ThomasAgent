# Organization controller

## Purpose
HTTP handlers only: read the request, call the service, write a DTO.

## Entry points
- `OrganizationController` (`organization_controller.go`)

## Dependencies
- Uses: `organization/service`, `organization/dto`, `platform/httpx`
- Used by: `cmd/core`

## Run & test
```bash
cd backend-core
go build ./internal/organization/controller
```

## Conventions
The path id is passed to the service as a string: a malformed id must be `NOT_FOUND`, so `httpx.PathUUID` is not used. Covered over HTTP by `tests/integration/organization_http_test.go`.

## Paging
`GET /api/v1/orgs` takes `cursor`, `limit` and `q` (name contains) via `platform/pagination`; order is `lower(name), id` and the cursor holds the raw name. `NewOrganizationController` takes the `pagination.Limits`. Internal callers that need every org use `OrganizationService.ListOrganizations`.


## Organization deletion

DELETE requires exact confirmName and returns 202 with deletedAt/purgeAfter. POST /api/v1/orgs/{orgId}/restore returns 200 with cleared dates before purge starts. GET /api/v1/orgs?deleted=true lists deleted/purging rows with existing pagination and search. Responses include deleteRetentionSeconds from typed configuration so dialog copy follows the configured restore window. Existing HTTP middleware supplies boundary logs and RED metrics.
