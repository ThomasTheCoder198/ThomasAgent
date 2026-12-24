from typing import Annotated, Any

from fastapi import Path, Request, status

from thomas_ragx.api.routing import api_router
from thomas_ragx.api.services import KbServiceDep
from thomas_ragx.auth.caller import ORG_ID_PATTERN
from thomas_ragx.auth.dependencies import ProvisionCaller
from thomas_ragx.kb.dto import OrgProvisionRequest, OrgResponse, to_json
from thomas_ragx.platform.http_response import request_id_of, success_body

router = api_router("/v1")


@router.delete("/orgs/{org_id}", status_code=status.HTTP_202_ACCEPTED)
async def delete_org(
    org_id: Annotated[str, Path(pattern=ORG_ID_PATTERN.pattern)],
    caller: ProvisionCaller,
    service: KbServiceDep,
    request: Request,
) -> dict[str, Any]:
    await service.delete_org(caller, org_id, request_id_of(request))
    return success_body(None, request_id_of(request))


@router.put("/orgs/{org_id}")
async def provision_org(
    org_id: Annotated[str, Path(pattern=ORG_ID_PATTERN.pattern)],
    body: OrgProvisionRequest,
    caller: ProvisionCaller,
    service: KbServiceDep,
    request: Request,
) -> dict[str, Any]:
    org = await service.provision(caller, org_id, body.name, body.external_parsing, body.settings_version)
    return success_body(to_json(OrgResponse.from_model(org)), request_id_of(request))
