import hashlib
import json

import httpx
import pytest

from thomas_ragx.eval.fetch import FetchRefused, fetch_document
from thomas_ragx.eval.manifest import ManifestDocument, load_manifest, save_manifest, verify_manifest


def _doc(**kw):
    base = dict(
        file="a.pdf",
        sha256=None,
        source_url="https://example.test/a.pdf",
        license="public",
        format="pdf",
        lang="vi",
        pages=None,
        fetched_at=None,
    )
    return ManifestDocument(**{**base, **kw})


@pytest.mark.asyncio
async def test_fetch_stores_by_hash_and_records_it(tmp_path):
    body = b"%PDF-1.4 hello"
    client = httpx.AsyncClient(transport=httpx.MockTransport(lambda r: httpx.Response(200, content=body)))
    out = await fetch_document(client, _doc(), tmp_path, max_bytes=1000)
    digest = hashlib.sha256(body).hexdigest()
    assert out.sha256 == digest and (tmp_path / f"{digest}.pdf").read_bytes() == body


@pytest.mark.asyncio
@pytest.mark.parametrize("url", ["http://example.test/a.pdf", "file:///etc/passwd", "ftp://x/a.pdf"])
async def test_fetch_refuses_non_https(tmp_path, url):
    client = httpx.AsyncClient(transport=httpx.MockTransport(lambda r: httpx.Response(200, content=b"x")))
    with pytest.raises(FetchRefused):
        await fetch_document(client, _doc(source_url=url), tmp_path, max_bytes=1000)


@pytest.mark.asyncio
async def test_fetch_refuses_oversize_without_keeping_a_partial_file(tmp_path):
    client = httpx.AsyncClient(
        transport=httpx.MockTransport(lambda r: httpx.Response(200, content=b"x" * 2000))
    )
    with pytest.raises(FetchRefused):
        await fetch_document(client, _doc(), tmp_path, max_bytes=1000)
    assert list(tmp_path.iterdir()) == []


@pytest.mark.asyncio
async def test_fetch_refuses_a_changed_pinned_hash(tmp_path):
    client = httpx.AsyncClient(transport=httpx.MockTransport(lambda r: httpx.Response(200, content=b"new")))
    with pytest.raises(FetchRefused, match="sha256"):
        await fetch_document(client, _doc(sha256="0" * 64), tmp_path, max_bytes=1000)
    assert list(tmp_path.iterdir()) == []


def test_verify_reports_missing_and_tampered_files(tmp_path):
    good = b"ok"
    digest = hashlib.sha256(good).hexdigest()
    (tmp_path / f"{digest}.pdf").write_bytes(b"tampered")
    problems = verify_manifest([_doc(sha256=digest), _doc(file="b.pdf", sha256="1" * 64)], tmp_path)
    assert any("a.pdf" in p and "sha256" in p for p in problems)
    assert any("b.pdf" in p and "missing" in p for p in problems)


@pytest.mark.asyncio
async def test_fetch_refuses_a_redirect_and_keeps_nothing(tmp_path):
    client = httpx.AsyncClient(
        transport=httpx.MockTransport(
            lambda r: httpx.Response(302, headers={"location": "https://evil.test/x"})
        )
    )
    with pytest.raises(FetchRefused, match="302"):
        await fetch_document(client, _doc(), tmp_path, max_bytes=1000)
    assert list(tmp_path.iterdir()) == []


@pytest.mark.asyncio
async def test_fetch_error_message_carries_no_response_body(tmp_path):
    client = httpx.AsyncClient(
        transport=httpx.MockTransport(lambda r: httpx.Response(404, content=b"SECRET BODY"))
    )
    with pytest.raises(FetchRefused) as info:
        await fetch_document(client, _doc(), tmp_path, max_bytes=1000)
    assert "SECRET" not in str(info.value)


def test_verify_accepts_matching_files(tmp_path):
    digest = hashlib.sha256(b"ok").hexdigest()
    (tmp_path / f"{digest}.pdf").write_bytes(b"ok")
    assert verify_manifest([_doc(sha256=digest)], tmp_path) == []


def test_verify_reports_an_unfetched_document(tmp_path):
    assert any("a.pdf" in p and "not fetched" in p for p in verify_manifest([_doc()], tmp_path))


RAW = {
    "file": "a.pdf",
    "sha256": None,
    "sourceUrl": "https://example.test/a.pdf",
    "license": "public",
    "format": "pdf",
    "lang": "vi",
    "pages": None,
    "fetchedAt": None,
}


def _write(tmp_path, documents):
    path = tmp_path / "manifest.json"
    path.write_text(json.dumps({"version": 1, "documents": documents}), encoding="utf-8")
    return path


def test_load_manifest_reads_the_index_shape(tmp_path):
    assert load_manifest(_write(tmp_path, [RAW])) == [_doc()]


@pytest.mark.parametrize("patch", [{"extra": 1}, {"file": "dir/a.pdf"}, {"file": "..\\a.pdf"}, {"file": ""}])
def test_load_manifest_rejects_unknown_keys_and_paths(tmp_path, patch):
    with pytest.raises(ValueError):
        load_manifest(_write(tmp_path, [{**RAW, **patch}]))


def test_load_manifest_rejects_duplicate_file_names(tmp_path):
    with pytest.raises(ValueError, match="duplicate"):
        load_manifest(_write(tmp_path, [RAW, RAW]))


@pytest.mark.parametrize("sha256", ["/" * 64, "g" * 64])
def test_load_manifest_rejects_non_hex_hashes(tmp_path, sha256):
    with pytest.raises(ValueError, match="sha256"):
        load_manifest(_write(tmp_path, [{**RAW, "sha256": sha256}]))


def test_load_manifest_requires_documents_array(tmp_path):
    path = tmp_path / "manifest.json"
    path.write_text('{"version":1}', encoding="utf-8")
    with pytest.raises(ValueError, match="documents"):
        load_manifest(path)


@pytest.mark.parametrize("value", [None, {}, "bad"])
def test_load_manifest_rejects_non_array_documents(tmp_path, value):
    with pytest.raises(TypeError, match="documents"):
        load_manifest(_write(tmp_path, value))


@pytest.mark.parametrize("file", [None, 123, ["a.pdf"]])
def test_load_manifest_rejects_non_string_file_names(tmp_path, file):
    with pytest.raises(ValueError, match="file"):
        load_manifest(_write(tmp_path, [{**RAW, "file": file}]))


def test_save_manifest_round_trips(tmp_path):
    path = tmp_path / "m.json"
    saved = [_doc(sha256="a" * 64, fetched_at="2026-10-30T00:00:00Z")]
    save_manifest(path, saved)
    assert load_manifest(path) == saved
    assert [p.name for p in tmp_path.iterdir()] == ["m.json"]
