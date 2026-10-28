import json
from dataclasses import dataclass

import httpx
import pytest

from thomas_ragx.eval.golden import Expected, GoldenItem, Turn
from thomas_ragx.eval.publish import (
    ROUTE_DATASET_UPLOAD,
    ROUTE_DATASETS,
    ROUTE_EVALUATIONS,
    PublishError,
    publish,
)

URL = "http://phoenix:6006"
DATASET = "m6-golden-aaaaaaaaaaaa"


@dataclass
class Seen:
    path: str
    body: str
    headers: httpx.Headers


def _phoenix(
    seen: list[Seen], *, datasets: dict[str, str], headers: dict[str, str] | None = None
) -> httpx.AsyncClient:
    known = dict(datasets)

    def handler(request: httpx.Request) -> httpx.Response:
        body = request.content.decode()
        seen.append(Seen(request.url.path, body, request.headers))
        path = request.url.path
        if path == ROUTE_DATASETS and request.method == "GET":
            name = request.url.params.get("name")
            data = [{"id": known[name], "name": name}] if name in known else []
            return httpx.Response(200, json={"data": data})
        if path == ROUTE_DATASET_UPLOAD:
            payload = json.loads(body)
            known[payload["name"]] = "ds-new"
            return httpx.Response(200, json={"data": {"dataset_id": "ds-new"}})
        if path.endswith("/examples"):
            examples = [{"id": f"ex-{i}", "metadata": {"id": i}} for i in ("g-0001", "g-0002")]
            return httpx.Response(200, json={"data": {"examples": examples}})
        if path.endswith("/experiments"):
            return httpx.Response(200, json={"data": {"id": "exp-1"}})
        return httpx.Response(200, json={"data": {"id": "run-1"}})

    return httpx.AsyncClient(transport=httpx.MockTransport(handler), base_url=URL, headers=headers or {})


def _report(label="m6-6.1-8-baseline"):
    return {
        "schema": "m6-report/1",
        "kind": "retrieval",
        "label": label,
        "setSha256": "a" * 12 + "b" * 52,
        "metrics": {
            "recall@5": {
                "value": 1.0,
                "n": 2,
                "perItem": [{"id": "g-0001", "score": 1.0}, {"id": "g-0002", "score": 0.0}],
            }
        },
    }


def _items(question="Điều kiện nghỉ phép?", history=None):
    turns = tuple(Turn(role, text) for role, text in (history or []))
    return [
        GoldenItem(
            "g-0001",
            "vi",
            "A3" if turns else "A2",
            question,
            (Expected("a.pdf", "quote text"),),
            history=turns,
            expected_answer="expectedAnswer text",
        ),
        GoldenItem("g-0002", "vi", "A2", "q2", (Expected("a.pdf", "quote 2"),)),
    ]


async def test_default_mode_links_an_experiment_to_an_existing_dataset_and_sends_ids_and_scores_only():
    seen: list[Seen] = []
    client = _phoenix(seen, datasets={DATASET: "ds-1"})
    experiment_id = await publish(_report(), _items(), phoenix_url=URL, client=client, include_content=False)
    assert experiment_id and not any(r.path == ROUTE_DATASET_UPLOAD for r in seen)
    sent = " ".join(r.body for r in seen)
    assert "g-0001" in sent and "score" in sent
    for secret in ("question", "expectedAnswer", "quote", "history", "Điều"):
        assert secret not in sent


async def test_default_mode_without_the_dataset_fails_instead_of_uploading_content():
    seen: list[Seen] = []
    with pytest.raises(PublishError, match="--include-content"):
        await publish(
            _report(), _items(), phoenix_url=URL, client=_phoenix(seen, datasets={}), include_content=False
        )
    assert not any(r.path == ROUTE_DATASET_UPLOAD for r in seen)


async def test_include_content_creates_the_dataset_once_and_later_runs_reuse_it():
    seen: list[Seen] = []
    client = _phoenix(seen, datasets={})
    await publish(_report(), _items(), phoenix_url=URL, client=client, include_content=True)
    await publish(
        _report(label="m6-6.2-1-after"), _items(), phoenix_url=URL, client=client, include_content=False
    )
    assert sum(r.path == ROUTE_DATASET_UPLOAD for r in seen) == 1
    upload = next(r for r in seen if r.path == ROUTE_DATASET_UPLOAD)
    assert "expectedAnswer" in upload.body and "history" in upload.body  # content only in this mode


async def test_no_request_carries_document_text_or_an_authorization_secret_beyond_the_configured_header():
    seen: list[Seen] = []
    hostile = _items(question="Authorization: Bearer x\r\nX-Injected: 1", history=[("user", "Cookie: sid=1")])
    client = _phoenix(seen, datasets={}, headers={"Authorization": "Bearer configured-token"})
    await publish(_report(), hostile, phoenix_url=URL, client=client, include_content=True)
    for request in seen:
        assert request.headers.get("authorization") in (None, "Bearer configured-token")
        assert "x-injected" not in request.headers and "cookie" not in request.headers
    upload = next(r for r in seen if r.path == ROUTE_DATASET_UPLOAD)
    assert "Authorization: Bearer x" in upload.body and "Cookie: sid=1" in upload.body
    assert json.loads(upload.body)
    seen.clear()
    await publish(_report(), hostile, phoenix_url=URL, client=client, include_content=False)
    assert "Bearer x" not in " ".join(r.body for r in seen) and "Cookie" not in " ".join(r.body for r in seen)


async def test_every_item_run_gets_one_evaluation_per_scored_metric() -> None:
    seen: list[Seen] = []
    await publish(
        _report(),
        _items(),
        phoenix_url=URL,
        client=_phoenix(seen, datasets={DATASET: "ds-1"}),
        include_content=False,
    )
    evaluations = [json.loads(r.body) for r in seen if r.path == ROUTE_EVALUATIONS]
    assert sorted((e["name"], e["result"]["score"]) for e in evaluations) == [
        ("recall@5", 0.0),
        ("recall@5", 1.0),
    ]


async def test_an_id_the_dataset_does_not_know_is_a_publish_error() -> None:
    report = _report()
    report["metrics"]["recall@5"]["perItem"].append({"id": "g-9999", "score": 1.0})
    with pytest.raises(PublishError, match="g-9999"):
        await publish(
            report,
            _items(),
            phoenix_url=URL,
            client=_phoenix([], datasets={DATASET: "ds-1"}),
            include_content=False,
        )


async def test_a_phoenix_error_names_the_route_and_status_but_no_body() -> None:
    client = httpx.AsyncClient(
        transport=httpx.MockTransport(lambda _: httpx.Response(500, text="secret body")), base_url=URL
    )
    with pytest.raises(PublishError, match="500") as raised:
        await publish(_report(), _items(), phoenix_url=URL, client=client, include_content=False)
    assert "secret" not in str(raised.value)
