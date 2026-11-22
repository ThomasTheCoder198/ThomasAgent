from typing import Annotated, Any
from uuid import UUID

from fastapi import Depends, Request, Response, status
from fastapi.responses import StreamingResponse
from pydantic import BaseModel, ConfigDict, Field

from thomas_ragx.api.routing import api_router
from thomas_ragx.attachments.model import AttachmentMode
from thomas_ragx.auth.caller import SCOPE_ATTACHMENT_READ, SCOPE_ATTACHMENT_WRITE, SCOPE_KB_WRITE, Caller
from thomas_ragx.auth.dependencies import require_attachment_scope
from thomas_ragx.kb.dto import FileResponse, to_json
from thomas_ragx.kb.storage import ATTACHMENT_BUCKET
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.http_response import request_id_of, success_body

ReadCaller = Annotated[Caller, Depends(require_attachment_scope(SCOPE_ATTACHMENT_READ))]
WriteCaller = Annotated[Caller, Depends(require_attachment_scope(SCOPE_ATTACHMENT_WRITE))]
CopyCaller = Annotated[Caller, Depends(require_attachment_scope(SCOPE_KB_WRITE, copy_to_kb=True))]
router = api_router("/v1/attachments")


class UploadInput(BaseModel):
    model_config = ConfigDict(extra="forbid", populate_by_name=True)
    attachment_id: UUID = Field(alias="attachmentId")
    name: str
    size_bytes: int = Field(alias="sizeBytes")


@router.post("/uploads", status_code=status.HTTP_201_CREATED)
async def presign(body: UploadInput, caller: WriteCaller, request: Request) -> dict[str, Any]:
    data = await request.app.state.attachment_service.create_upload(
        caller, body.attachment_id, body.name, body.size_bytes
    )
    return success_body(data, request_id_of(request))


@router.post("/{attachment_id}/confirm")
async def confirm(attachment_id: UUID, caller: WriteCaller, request: Request) -> dict[str, Any]:
    service = request.app.state.attachment_service
    return success_body(
        service.response(await service.confirm(caller, attachment_id)), request_id_of(request)
    )


@router.get("/{attachment_id}")
async def get(attachment_id: UUID, caller: ReadCaller, request: Request) -> dict[str, Any]:
    service = request.app.state.attachment_service
    return success_body(service.response(await service.get(caller, attachment_id)), request_id_of(request))


@router.post("/{attachment_id}/copy-to-kb", status_code=status.HTTP_202_ACCEPTED)
async def copy_to_kb(attachment_id: UUID, caller: CopyCaller, request: Request) -> dict[str, Any]:
    file = await request.app.state.attachment_service.copy_to_kb(caller, attachment_id)
    return success_body(to_json(FileResponse.from_model(file)), request_id_of(request))


@router.get("/{attachment_id}/content")
async def content(attachment_id: UUID, caller: ReadCaller, request: Request) -> dict[str, Any]:
    return success_body(
        await request.app.state.attachment_service.content(caller, attachment_id), request_id_of(request)
    )


@router.get("/{attachment_id}/image")
async def image(attachment_id: UUID, caller: ReadCaller, request: Request) -> Response:
    service = request.app.state.attachment_service
    row = await service.get(caller, attachment_id)
    service.require_ready(row)
    if (
        row["mode"] != AttachmentMode.IMAGE
        or row["size_bytes"] > request.app.state.config.attachment_image_max_bytes
    ):
        raise AppError(ErrorCode.ATTACHMENT_FAILED)
    return StreamingResponse(
        await request.app.state.resources.storage.stream_object(ATTACHMENT_BUCKET, service.key(row)),
        media_type=service.response(row)["mediaType"],
    )


@router.delete("/{attachment_id}", status_code=status.HTTP_204_NO_CONTENT)
async def delete(attachment_id: UUID, caller: WriteCaller, request: Request) -> Response:
    await request.app.state.attachment_service.delete(caller, attachment_id)
    return Response(status_code=status.HTTP_204_NO_CONTENT)
