from collections.abc import Mapping, Sequence
from datetime import UTC, datetime
from typing import Any, Final

import httpx

from thomas_ragx.eval.golden import GoldenItem

# Routes of Phoenix 20.19 (GET /openapi.json of a running Phoenix confirms them; see the module README).
ROUTE_DATASETS: Final = "/v1/datasets"
ROUTE_DATASET_UPLOAD: Final = "/v1/datasets/upload"
ROUTE_DATASET_EXAMPLES: Final = "/v1/datasets/{dataset_id}/examples"
ROUTE_EXPERIMENTS: Final = "/v1/datasets/{dataset_id}/experiments"
ROUTE_RUNS: Final = "/v1/experiments/{experiment_id}/runs"
ROUTE_EVALUATIONS: Final = "/v1/experiment_evaluations"
DATASET_PREFIX: Final = "m6-golden-"
DATASET_HASH_CHARS: Final = 12
ANNOTATOR_KIND: Final = "CODE"
CONTENT_FLAG: Final = "--include-content"
UNKNOWN_IDS_SHOWN: Final = 5


class PublishError(Exception):
    """Phoenix refused a request or lacks the dataset; the message never carries item text."""


def dataset_name(report: Mapping[str, Any]) -> str:
    return f"{DATASET_PREFIX}{str(report['setSha256'])[:DATASET_HASH_CHARS]}"


def _now() -> str:
    return datetime.now(UTC).isoformat()


async def _send(client: httpx.AsyncClient, method: str, path: str, **kwargs: Any) -> Any:
    try:
        response = await client.request(method, path, **kwargs)
        response.raise_for_status()
        return response.json().get("data")
    except httpx.HTTPStatusError as exc:
        raise PublishError(f"Phoenix answered {exc.response.status_code} for {method} {path}") from None
    except (httpx.TransportError, ValueError):
        raise PublishError(f"Phoenix request failed: {method} {path}") from None


async def _find_dataset(client: httpx.AsyncClient, name: str) -> str | None:
    found = await _send(client, "GET", ROUTE_DATASETS, params={"name": name})
    for dataset in found or []:
        if dataset.get("name") == name:
            return str(dataset["id"])
    return None


def _example(item: GoldenItem) -> tuple[dict[str, Any], dict[str, Any], dict[str, Any]]:
    history = [{"role": turn.role, "text": turn.text} for turn in item.history]
    expected = [{"file": e.file, "quote": e.quote, "page": e.page} for e in item.expected]
    return (
        {"question": item.question, "history": history},
        {"expectedAnswer": item.expected_answer},
        {
            "id": item.id,
            "category": item.category,
            "lang": item.lang,
            "style": item.style,
            "format": item.format,
            "subtype": item.subtype,
            "expected": expected,
        },
    )


async def _create_dataset(client: httpx.AsyncClient, name: str, items: Sequence[GoldenItem]) -> str:
    examples = [_example(item) for item in items]
    created = await _send(
        client,
        "POST",
        ROUTE_DATASET_UPLOAD,
        params={"sync": "true"},
        json={
            "action": "create",
            "name": name,
            "inputs": [e[0] for e in examples],
            "outputs": [e[1] for e in examples],
            "metadata": [e[2] for e in examples],
        },
    )
    return str(created["dataset_id"])


async def _example_ids(client: httpx.AsyncClient, dataset_id: str) -> dict[str, str]:
    data = await _send(client, "GET", ROUTE_DATASET_EXAMPLES.format(dataset_id=dataset_id))
    return {str(e["metadata"]["id"]): str(e["id"]) for e in (data or {}).get("examples", [])}


def _scores(report: Mapping[str, Any]) -> dict[str, dict[str, float]]:
    """Item id -> metric -> score: the only per-item data that leaves the machine in the default mode."""
    found: dict[str, dict[str, float]] = {}
    for name, metric in report["metrics"].items():
        for entry in metric.get("perItem") or []:
            found.setdefault(entry["id"], {})[name] = float(entry["score"])
    return found


async def publish(
    report: dict[str, Any],
    set_items: Sequence[GoldenItem],
    *,
    phoenix_url: str,
    client: httpx.AsyncClient,
    include_content: bool,
) -> str:
    """One experiment over the set's Phoenix dataset (index R17).

    The default mode sends item ids and scores only and needs the dataset to exist; `include_content` creates
    the dataset (questions, history, expected answers) when absent, the only time content is sent.
    """
    name = dataset_name(report)
    dataset_id = await _find_dataset(client, name)
    if dataset_id is None:
        if not include_content:
            raise PublishError(f"dataset missing: create it once with {CONTENT_FLAG}")
        dataset_id = await _create_dataset(client, name, set_items)
    examples = await _example_ids(client, dataset_id)
    scores = _scores(report)
    unknown = sorted(set(scores) - examples.keys())
    if unknown:
        raise PublishError(f"dataset {name} has no example for ids {unknown[:UNKNOWN_IDS_SHOWN]}")
    experiment = await _send(
        client,
        "POST",
        ROUTE_EXPERIMENTS.format(dataset_id=dataset_id),
        json={
            "name": str(report.get("label") or name),
            "metadata": {"setSha256": report["setSha256"], "kind": report.get("kind")},
        },
    )
    experiment_id = str(experiment["id"])
    for item_id, per_metric in sorted(scores.items()):
        now = _now()
        run = await _send(
            client,
            "POST",
            ROUTE_RUNS.format(experiment_id=experiment_id),
            json={
                "dataset_example_id": examples[item_id],
                "output": {"id": item_id},
                "repetition_number": 1,
                "start_time": now,
                "end_time": now,
            },
        )
        for metric, score in sorted(per_metric.items()):
            await _send(
                client,
                "POST",
                ROUTE_EVALUATIONS,
                json={
                    "experiment_run_id": str(run["id"]),
                    "name": metric,
                    "annotator_kind": ANNOTATOR_KIND,
                    "start_time": now,
                    "end_time": now,
                    "result": {"score": score},
                },
            )
    return experiment_id
