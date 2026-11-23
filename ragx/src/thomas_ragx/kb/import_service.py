import asyncio
from pathlib import Path
from tempfile import TemporaryDirectory
from time import perf_counter
from urllib.parse import unquote, urlsplit
from uuid import UUID

import httpx
import structlog
from opentelemetry.metrics import Meter

from thomas_ragx.auth.caller import Caller
from thomas_ragx.kb.file_service import FileService
from thomas_ragx.kb.model import KbFile
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.timing import elapsed_ms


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
        self._requests = meter.create_counter("rag_import_requests_total") if meter else None
        self._duration = meter.create_histogram("rag_import_duration_seconds", unit="s") if meter else None

    async def import_file(
        self,
        caller: Caller,
        kb_id: UUID,
        name: str,
        extension: str,
        source_url: str,
        access_token: str,
        source_ref: str,
    ) -> KbFile:
        started = perf_counter()
        outcome = "error"
        try:
            if access_token and access_token in unquote(source_url):
                raise AppError(ErrorCode.VALIDATION_FAILED)
            url = urlsplit(source_url)
            if (
                url.hostname not in self._hosts
                or url.scheme not in {"https", "http"}
                or url.username
                or url.password
                or "access_token=" in unquote(url.query).lower()
                or extension not in {"md", "xlsx"}
            ):
                raise AppError(ErrorCode.VALIDATION_FAILED)
            if url.scheme != "https" and url.hostname == "www.googleapis.com":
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
                outcome = "success"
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
