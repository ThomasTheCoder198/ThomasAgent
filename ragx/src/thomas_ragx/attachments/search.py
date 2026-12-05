import asyncio

from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.providers.usage_scope import FLOW_ATTACHMENT_SEARCH, UsageLedger
from thomas_ragx.retrieval.search_service import SearchAnswer, SearchService


class AttachmentSearch:
    def __init__(
        self,
        search: SearchService,
        *,
        timeout_seconds: float | None = None,
        usage: UsageLedger | None = None,
    ) -> None:
        self._search = search
        self._timeout = timeout_seconds
        self._usage = usage

    async def search(
        self, org_id: str, conversation_id: str, query: str, *, request_id: str = ""
    ) -> SearchAnswer:
        try:
            async with asyncio.timeout(self._timeout):
                if self._usage is None:
                    return await self._search.search_conversation(org_id, conversation_id, query)
                async with self._usage.scope(
                    org_id=org_id,
                    flow=FLOW_ATTACHMENT_SEARCH,
                    request_id=request_id,
                    conversation_id=conversation_id,
                ):
                    return await self._search.search_conversation(org_id, conversation_id, query)
        except TimeoutError:
            raise AppError(ErrorCode.DEPENDENCY_TIMEOUT) from None
