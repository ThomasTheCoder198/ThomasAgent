from typing import Any

from fastapi import Request

from thomas_ragx.api.routing import api_router
from thomas_ragx.auth.dependencies import KbReadCaller
from thomas_ragx.platform.http_response import request_id_of, success_body

router = api_router("/v1")


@router.get("/manifest")
async def get_manifest(_: KbReadCaller, request: Request) -> dict[str, Any]:
    return success_body(request.app.state.manifest, request_id_of(request))
