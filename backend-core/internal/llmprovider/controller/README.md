# LLM provider controller

## Purpose
HTTP handlers only: read the request, call one service, write a DTO.

## Entry points
- `ProviderController` (`provider_controller.go`)
- `LLMModelController` (`llm_model_controller.go`): list, create, delete and `HandleUpdateModel` (capability edit)
- `ModelProbeController` (`model_probe_controller.go`): `POST /api/v1/models/{modelId}/test`.
- `RoleController` (`role_controller.go`)
- `OrgRoleController` (`org_role_controller.go`): `/api/v1/orgs/{orgId}/model-roles`, mounted inside `RequireOrg`

## Dependencies
- Uses: `llmprovider/service`, `llmprovider/dto`, `platform/httpx`
- Used by: `cmd/core`

## Run & test
```bash
cd backend-core
go build ./internal/llmprovider/controller
```

## Conventions
Covered over HTTP by `tests/integration/llmprovider_http_test.go`.

## Paging
`GET /providers` (`cursor`, `limit`; order `name, id`) and `GET /models` (`providerId`, `capability`, `cursor`, `limit`, `q` on display name or model ref; order `display_name, id`) answer `meta.page`. `/model-roles` and `/orgs/{id}/model-roles` are fixed enumerations and stay unpaged.
