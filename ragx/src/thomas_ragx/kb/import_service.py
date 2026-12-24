import asyncio
from pathlib import Path
from tempfile import TemporaryDirectory
from time import perf_counter
from typing import Final, get_args
from urllib.parse import unquote, urlsplit
from uuid import UUID

import httpx
import structlog
from opentelemetry.metrics import Meter

from thomas_ragx.auth.caller import Caller
from thomas_ragx.kb.dto import ImportExtension
from thomas_ragx.kb.file_service import FileService
from thomas_ragx.kb.model import KbFile
from thomas_ragx.platform.constants import OUTCOME_ERROR, OUTCOME_SUCCESS
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.timing import elapsed_ms

IMPORT_REQUESTS_NAME: Final = "rag_import_requests_total"
IMPORT_DURATION_NAME: Final = "rag_import_duration_seconds"
HTTPS_SCHEME: Final = "https"
ALLOWED_SCHEMES: Final = frozenset({HTTPS_SCHEME, "http"})
# Drive exports carry the caller's OAuth token, so this host is never reached over plain http.
GOOGLE_API_HOST: Final = "www.googleapis.com"
TOKEN_QUERY_PARAMETER: Final = "access_token="  # noqa: S105  # a parameter name to refuse, not a credential.


class ImportService:
    def __init__(
        self,
        files: FileService,
        *,
        allowed_hosts: list[str],
        timeout_seconds: float,
        meter: Meter | None = None,
    ) -> None:
        self._files = files
        self._hosts = frozenset(allowed_hosts)
        self._timeout = timeout_seconds
        self._requests = meter.create_counter(IMPORT_REQUESTS_NAME) if meter else None
        self._duration = meter.create_histogram(IMPORT_DURATION_NAME, unit="s") if meter else None

    async def import_file(
        self,
        caller: Caller,
        kb_id: UUID,
        name: str,
        extension: str,
        source_url: str,
        access_token: str,
    ) -> KbFile:
        started = perf_counter()
        outcome = OUTCOME_ERROR
        try:
            if access_token and access_token in unquote(source_url):
                raise AppError(ErrorCode.VALIDATION_FAILED)
            url = urlsplit(source_url)
            if (
                url.hostname not in self._hosts
                or url.scheme not in ALLOWED_SCHEMES
                or url.username
                or url.password
                or TOKEN_QUERY_PARAMETER in unquote(url.query).lower()
                or extension not in get_args(ImportExtension)
            ):
                raise AppError(ErrorCode.VALIDATION_FAILED)
            if url.scheme != HTTPS_SCHEME and url.hostname == GOOGLE_API_HOST:
                raise AppError(ErrorCode.VALIDATION_FAILED)
            with TemporaryDirectory() as directory:
                path = Path(directory) / "export"
                size = 0
                # Dedicated client: no redirects, proxy environment or HTTP request logging with secret URLs.
                async with (
                    asyncio.timeout(self._timeout),
                    httpx.AsyncClient(
                        timeout=self._timeout, follow_redirects=False, trust_env=False
                    ) as client,
                    client.stream(
                        "GET", source_url, headers={"Authorization": f"Bearer {access_token}"}
                    ) as response,
                ):
                    if not response.is_success:
                        raise AppError(ErrorCode.PROVIDER_UNAVAILABLE)
                    with path.open("wb") as sink:
                        async for chunk in response.aiter_bytes():
                            size += len(chunk)
                            if size > self._files.max_upload_bytes:
                                raise AppError(ErrorCode.PAYLOAD_TOO_LARGE)
                            sink.write(chunk)
                filename = name if name.lower().endswith("." + extension) else name + "." + extension
                result = await self._files.import_download(caller, kb_id, filename, path, size)
                outcome = OUTCOME_SUCCESS
                return result
        except (httpx.HTTPError, TimeoutError, ValueError):
            raise AppError(ErrorCode.PROVIDER_UNAVAILABLE) from None
        finally:
            if self._requests is not None and self._duration is not None:
                self._requests.add(1, {"outcome": outcome})
                self._duration.record(perf_counter() - started, {"outcome": outcome})
            structlog.get_logger(__name__).info(
                "import completed",
                request_id=caller.request_id,
                org_id=caller.org_id,
                duration_ms=elapsed_ms(started),
                outcome=outcome,
            )
