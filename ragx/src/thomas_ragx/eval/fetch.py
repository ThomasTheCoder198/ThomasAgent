import hashlib
import uuid
from dataclasses import replace
from datetime import UTC, datetime
from pathlib import Path
from typing import Final
from urllib.parse import urlsplit

import httpx

from thomas_ragx.eval.manifest import ManifestDocument, stored_name

ALLOWED_SCHEME: Final = "https"
PART_PREFIX: Final = ".part-"
HTTP_OK: Final = 200
TIMESTAMP_FORMAT: Final = "%Y-%m-%dT%H:%M:%SZ"


class FetchRefused(Exception):  # noqa: N818 - the brief's name
    """A document was not stored. The message names the file and the reason, never a response body."""


async def fetch_document(
    client: httpx.AsyncClient, doc: ManifestDocument, sources_dir: Path, *, max_bytes: int
) -> ManifestDocument:
    if urlsplit(doc.source_url).scheme != ALLOWED_SCHEME:
        raise FetchRefused(f"{doc.file}: only https URLs are fetched")
    part = sources_dir / f"{PART_PREFIX}{uuid.uuid4().hex}"
    digest = hashlib.sha256()
    size = 0
    try:
        async with client.stream("GET", doc.source_url, follow_redirects=False) as response:
            if response.status_code != HTTP_OK:
                # Redirects land here too: record the final URL in the manifest by hand instead.
                raise FetchRefused(f"{doc.file}: HTTP {response.status_code}")
            with part.open("wb") as handle:
                async for chunk in response.aiter_bytes():
                    size += len(chunk)
                    if size > max_bytes:
                        raise FetchRefused(f"{doc.file}: larger than {max_bytes} bytes")
                    digest.update(chunk)
                    handle.write(chunk)
        sha256 = digest.hexdigest()
        if doc.sha256 is not None and doc.sha256 != sha256:
            raise FetchRefused(f"{doc.file}: sha256 changed since the manifest was pinned")
        part.replace(sources_dir / stored_name(doc, sha256))
    except httpx.HTTPError as exc:
        raise FetchRefused(f"{doc.file}: request failed ({type(exc).__name__})") from None
    finally:
        part.unlink(missing_ok=True)
    return replace(doc, sha256=sha256, fetched_at=datetime.now(UTC).strftime(TIMESTAMP_FORMAT))
