from typing import Annotated, cast

from fastapi import Depends, Request

from thomas_ragx.kb.file_service import FileService
from thomas_ragx.kb.import_service import ImportService
from thomas_ragx.kb.service import KnowledgeBaseService
from thomas_ragx.retrieval.tool_service import KbToolService


def get_kb_service(request: Request) -> KnowledgeBaseService:
    return cast(KnowledgeBaseService, request.app.state.kb_service)


KbServiceDep = Annotated[KnowledgeBaseService, Depends(get_kb_service)]


def get_file_service(request: Request) -> FileService:
    return cast(FileService, request.app.state.file_service)


FileServiceDep = Annotated[FileService, Depends(get_file_service)]


def get_import_service(request: Request) -> ImportService:
    return cast(ImportService, request.app.state.import_service)


ImportServiceDep = Annotated[ImportService, Depends(get_import_service)]


def get_tool_service(request: Request) -> KbToolService:
    return cast(KbToolService, request.app.state.tool_service)


ToolServiceDep = Annotated[KbToolService, Depends(get_tool_service)]
