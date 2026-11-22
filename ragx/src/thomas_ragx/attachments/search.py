import asyncio

from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.retrieval.search_service import SearchAnswer, SearchService


class AttachmentSearch:
    def __init__(self, search: SearchService, *, timeout_seconds: float | None = None) -> None:
        self._search = search
        self._timeout = timeout_seconds

    async def search(self, org_id: str, conversation_id: str, query: str) -> SearchAnswer:
        try:
            async with asyncio.timeout(self._timeout):
                return await self._search.search_conversation(org_id, conversation_id, query)
        except TimeoutError:
            raise AppError(ErrorCode.DEPENDENCY_TIMEOUT) from None
