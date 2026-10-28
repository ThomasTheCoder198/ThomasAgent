import hashlib
import json
import os
import re
import tempfile
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Final

SUPPORTED_VERSION: Final = 1
HASH_CHUNK_BYTES: Final = 1 << 20
SHA256_HEX_LENGTH: Final = 64
SHA256_PATTERN: Final = re.compile(rf"[0-9a-fA-F]{{{SHA256_HEX_LENGTH}}}")
# JSON key -> dataclass field; the optional ones are filled by `fetch`.
KEYS: Final = {
    "file": "file",
    "sha256": "sha256",
    "sourceUrl": "source_url",
    "license": "license",
    "format": "format",
    "lang": "lang",
    "pages": "pages",
    "fetchedAt": "fetched_at",
}
OPTIONAL_KEYS: Final = frozenset({"sha256", "pages", "fetchedAt"})
PATH_SEPARATORS: Final = ("/", "\\")
NAVIGATION_NAMES: Final = (".", "..")


@dataclass(frozen=True)
class ManifestDocument:
    file: str
    sha256: str | None
    source_url: str
    license: str
    format: str
    lang: str
    pages: int | None
    fetched_at: str | None


def stored_name(doc: ManifestDocument, sha256: str) -> str:
    """`<sha256><suffix of the manifest file name>`, so a URL can never choose the stored name."""
    return f"{sha256}{Path(doc.file).suffix.lower()}"


def _document(raw: Any, index: int) -> ManifestDocument:
    if not isinstance(raw, dict):
        raise TypeError(f"documents[{index}]: not an object")
    unknown = sorted(set(raw) - set(KEYS))
    if unknown:
        raise ValueError(f"documents[{index}]: unknown keys {unknown}")
    missing = sorted(set(KEYS) - OPTIONAL_KEYS - set(raw))
    if missing:
        raise ValueError(f"documents[{index}]: missing keys {missing}")
    for key in ("file", "sourceUrl", "license", "format", "lang"):
        if not isinstance(raw[key], str) or not raw[key]:
            raise ValueError(f"documents[{index}]: {key} must be a non-empty string")
    if raw.get("sha256") is not None and (
        not isinstance(raw["sha256"], str) or SHA256_PATTERN.fullmatch(raw["sha256"]) is None
    ):
        raise ValueError(f"documents[{index}]: sha256 must be {SHA256_HEX_LENGTH} hex characters")
    if raw.get("pages") is not None and (type(raw["pages"]) is not int or raw["pages"] <= 0):
        raise ValueError(f"documents[{index}]: pages must be a positive integer")
    if raw.get("fetchedAt") is not None and not isinstance(raw["fetchedAt"], str):
        raise ValueError(f"documents[{index}]: fetchedAt must be a string")
    doc = ManifestDocument(
        file=raw["file"],
        sha256=raw["sha256"].lower() if raw.get("sha256") is not None else None,
        source_url=raw["sourceUrl"],
        license=raw["license"],
        format=raw["format"],
        lang=raw["lang"],
        pages=raw.get("pages"),
        fetched_at=raw.get("fetchedAt"),
    )
    if not doc.file or doc.file in NAVIGATION_NAMES or any(sep in doc.file for sep in PATH_SEPARATORS):
        raise ValueError(f"documents[{index}]: file must be a bare name")
    return doc


def load_manifest(path: Path) -> list[ManifestDocument]:
    data = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(data, dict) or data.get("version") != SUPPORTED_VERSION:
        raise ValueError(f"manifest version must be {SUPPORTED_VERSION}")
    unknown = sorted(set(data) - {"version", "documents"})
    if unknown:
        raise ValueError(f"manifest: unknown keys {unknown}")
    if "documents" not in data:
        raise ValueError("manifest: documents is required")
    if not isinstance(data["documents"], list):
        raise TypeError("manifest: documents must be an array")
    documents = [_document(raw, i) for i, raw in enumerate(data["documents"])]
    names = [doc.file for doc in documents]
    if len(set(names)) != len(names):
        raise ValueError("manifest: duplicate file names")
    return documents


def save_manifest(path: Path, manifest: Sequence[ManifestDocument]) -> None:
    """Atomic: a temp file in the same directory, then rename (6.1 global constraints)."""
    documents = [{key: getattr(doc, attr) for key, attr in KEYS.items()} for doc in manifest]
    body = json.dumps({"version": SUPPORTED_VERSION, "documents": documents}, ensure_ascii=False, indent=1)
    fd, temp = tempfile.mkstemp(dir=path.parent, prefix=".manifest-")
    try:
        with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as handle:
            handle.write(body + "\n")
        Path(temp).replace(path)
    except BaseException:
        Path(temp).unlink(missing_ok=True)
        raise


def _sha256_of(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        while chunk := handle.read(HASH_CHUNK_BYTES):
            digest.update(chunk)
    return digest.hexdigest()


def verify_manifest(manifest: Sequence[ManifestDocument], sources_dir: Path) -> list[str]:
    problems = []
    for doc in manifest:
        if doc.sha256 is None:
            problems.append(f"{doc.file}: not fetched (no sha256 pinned)")
            continue
        stored = sources_dir / stored_name(doc, doc.sha256)
        if not stored.is_file():
            problems.append(f"{doc.file}: missing {stored.name}")
        elif _sha256_of(stored) != doc.sha256:
            problems.append(f"{doc.file}: sha256 mismatch for {stored.name}")
    return problems
