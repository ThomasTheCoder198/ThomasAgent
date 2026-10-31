import json
from collections.abc import Callable
from dataclasses import replace
from typing import Any

import httpx
import pytest
from opentelemetry.metrics import NoOpMeterProvider
from opentelemetry.sdk.metrics import MeterProvider
from opentelemetry.sdk.metrics.export import InMemoryMetricReader
from structlog.contextvars import bound_contextvars
from structlog.testing import capture_logs
from tenacity import AsyncRetrying, stop_after_attempt

from tests.unit.test_embedder import _handle
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.providers.decision_rerank import DECISIONS_URL, DecisionReranker
from thomas_ragx.providers.usage import collect_usage
from thomas_ragx.registry.model import Capability, ModelHandle, ProviderKind
from thomas_ragx.retrieval.rerank import RerankScore
from thomas_ragx.worker.metrics import WorkerMetrics

DECISION_MODEL = "perplexity/pplx-decider-v1.2"


def _decision_model() -> ModelHandle:
    original = _handle()
    return replace(
        original,
        record=replace(original.record, name=DECISION_MODEL, capabilities=frozenset({Capability.DECISION})),
        access=replace(original.access, kind=ProviderKind.OPENROUTER),
    )


def _one_attempt() -> AsyncRetrying:
    return AsyncRetrying(stop=stop_after_attempt(1), reraise=True)


def _metrics() -> WorkerMetrics:
    return WorkerMetrics(NoOpMeterProvider().get_meter(__name__))


def _decisions_reply(
    probabilities: dict[str, Any], calls: list[httpx.Request], usage: dict[str, Any] | None = None
) -> Callable[[httpx.Request], httpx.Response]:
    """Answers each question id the request names from `probabilities`, as OpenRouter's Decisions API does."""

    def reply(request: httpx.Request) -> httpx.Response:
        calls.append(request)
        asked = json.loads(request.content)["questions"]
        answers = {qid: {"noul": probabilities[qid]} for qid in asked}
        payload = {"model": DECISION_MODEL, "answers": answers, "usage": usage or {}}
        # json.dumps, not httpx's json=: a provider can send NaN, which httpx refuses to encode.
        return httpx.Response(
            200, content=json.dumps(payload).encode(), headers={"Content-Type": "application/json"}
        )

    return reply


def _status_reply(
    status: int, headers: dict[str, str] | None = None
) -> Callable[[httpx.Request], httpx.Response]:
    def reply(_: httpx.Request) -> httpx.Response:
        return httpx.Response(status, headers=headers, text="private provider error")

    return reply


def _reranker(
    handler: Callable[[httpx.Request], httpx.Response],
    *,
    batch_size: int = 30,
    factory: Callable[[], AsyncRetrying] = _one_attempt,
    metrics: Any = None,
) -> DecisionReranker:
    return DecisionReranker(
        factory,
        metrics=metrics or _metrics(),
        timeout_seconds=5,
        batch_size=batch_size,
        transport=httpx.MockTransport(handler),
    )


async def test_decision_reranker_scores_each_document_with_its_probability() -> None:
    calls: list[httpx.Request] = []
    reranker = _reranker(_decisions_reply({"d0": 0.92, "d1": 0.05, "d2": 0.61}, calls))
    with capture_logs() as logs:
        scores = await reranker.rerank(_decision_model(), "nghỉ phép mấy ngày", ["a", "b", "c"], top_n=3)
    assert {s.index: s.score for s in scores} == {0: 0.92, 1: 0.05, 2: 0.61}
    assert [s.index for s in scores] == [0, 2, 1], "best first, so top_n keeps the best"
    assert len(calls) == 1, "one request for three documents"
    request = calls[0]
    assert str(request.url) == DECISIONS_URL
    assert request.headers["Authorization"] == "Bearer sk-test"
    assert "X-Request-Id" not in request.headers, "the request id never goes to an external provider"
    body = json.loads(request.content)
    assert body["model"] == DECISION_MODEL
    # The query and the documents are data in the state; the questions only point at them.
    assert body["state"] == {"query": "nghỉ phép mấy ngày", "documents": ["a", "b", "c"]}
    assert set(body["questions"]) == {"d0", "d1", "d2"}
    assert (
        body["questions"]["d1"]["type"] == "noul"
        and "documents[1]" in body["questions"]["d1"]["instructions"]
    )
    assert "nghỉ phép" not in json.dumps(body["questions"]), "no content inside the question text"
    assert "nghỉ phép" not in str(logs) and "sk-test" not in str(logs)


async def test_decision_reranker_returns_only_top_n_best_first() -> None:
    reranker = _reranker(_decisions_reply({"d0": 0.1, "d1": 0.9, "d2": 0.5}, []))
    scores = await reranker.rerank(_decision_model(), "q", ["a", "b", "c"], top_n=2)
    assert scores == [RerankScore(1, 0.9), RerankScore(2, 0.5)]


@pytest.mark.parametrize("bad", [1.5, -0.1, float("nan"), None, True, "0.5"])
async def test_decision_reranker_rejects_out_of_range_or_missing_probabilities_without_retry(
    bad: Any,
) -> None:
    calls: list[httpx.Request] = []
    reranker = _reranker(_decisions_reply({"d0": bad, "d1": 0.4}, calls))
    with pytest.raises(AppError) as err:
        await reranker.rerank(_decision_model(), "q", ["a", "b"], top_n=2)
    assert err.value.code is ErrorCode.LLM_PROVIDER_REJECTED
    assert len(calls) == 1, "a bad score is never retried"


@pytest.mark.parametrize(
    "payload",
    [
        {"model": DECISION_MODEL},
        {"answers": None},
        {"answers": []},
        {"answers": {"d0": {"noul": 0.5}}},  # d1 is missing
        {"answers": {"d0": {"noul": 0.5}, "d1": 0.5}},  # not an answer object
        {"answers": {"d0": {"noul": 0.5}, "d1": {}}},
        {
            "answers": {"d0": {"noul": 0.5}, "d1": {"noul": 0.5}, "d2": {"noul": 0.5}}
        },  # an answer nobody asked for
    ],
)
async def test_decision_reranker_rejects_a_malformed_answer_set(payload: Any) -> None:
    calls = 0

    def reply(_: httpx.Request) -> httpx.Response:
        nonlocal calls
        calls += 1
        return httpx.Response(200, json=payload)

    with pytest.raises(AppError) as err:
        await _reranker(reply).rerank(_decision_model(), "q", ["private a", "private b"], top_n=2)
    assert err.value.code is ErrorCode.LLM_PROVIDER_REJECTED
    assert calls == 1
    assert "private" not in str(err.value) + repr(err.value)


async def test_decision_reranker_rejects_a_body_that_is_not_json() -> None:
    reranker = _reranker(lambda _: httpx.Response(200, text="<html>private</html>"))
    with pytest.raises(AppError) as err:
        await reranker.rerank(_decision_model(), "q", ["a"], top_n=1)
    assert err.value.code is ErrorCode.LLM_PROVIDER_REJECTED


@pytest.mark.parametrize("status", [429, 500, 503])
async def test_decision_reranker_maps_429_and_5xx_to_a_retryable_error_with_retry_after(status: int) -> None:
    reranker = _reranker(_status_reply(status, headers={"Retry-After": "7"}))
    with pytest.raises(AppError) as err:
        await reranker.rerank(_decision_model(), "private q", ["private a"], top_n=1)
    assert err.value.code is ErrorCode.PROVIDER_UNAVAILABLE
    assert err.value.retry_after == "7", "the header as ragx stores it (providers/openrouter_rerank.py)"
    assert err.value.retryable()
    assert "private" not in str(err.value)


@pytest.mark.parametrize("status", [400, 401, 403, 404, 422])
async def test_decision_reranker_does_not_retry_a_refusal(status: int) -> None:
    seen = 0

    def reply(_: httpx.Request) -> httpx.Response:
        nonlocal seen
        seen += 1
        return httpx.Response(status, text="private")

    reranker = _reranker(
        reply,
        factory=lambda: AsyncRetrying(stop=stop_after_attempt(3), reraise=True, retry=_retry_like_platform),
    )
    with pytest.raises(AppError) as err:
        await reranker.rerank(_decision_model(), "q", ["a"], top_n=1)
    assert err.value.code is ErrorCode.LLM_PROVIDER_REJECTED and not err.value.retryable()
    assert seen == 1


async def test_decision_reranker_treats_402_out_of_credit_as_a_refusal_not_an_outage() -> None:
    """Core once reported a 402 as a retryable outage and hid an empty OpenRouter balance (ruling R-8u)."""
    seen = 0

    def reply(_: httpx.Request) -> httpx.Response:
        nonlocal seen
        seen += 1
        return httpx.Response(402, text="Insufficient credits")

    reranker = _reranker(
        reply,
        factory=lambda: AsyncRetrying(stop=stop_after_attempt(3), reraise=True, retry=_retry_like_platform),
    )
    with pytest.raises(AppError) as err:
        await reranker.rerank(_decision_model(), "q", ["a"], top_n=1)
    assert err.value.code is ErrorCode.LLM_PROVIDER_REJECTED and not err.value.retryable()
    assert seen == 1


async def test_decision_reranker_maps_a_transport_failure_to_a_retryable_error() -> None:
    def reply(request: httpx.Request) -> httpx.Response:
        raise httpx.ConnectError("private connection detail", request=request)

    with pytest.raises(AppError) as err:
        await _reranker(reply).rerank(_decision_model(), "q", ["a"], top_n=1)
    assert err.value.code is ErrorCode.PROVIDER_UNAVAILABLE
    assert "private" not in str(err.value)


async def test_decision_reranker_retries_a_retryable_failure_with_the_injected_policy() -> None:
    seen = 0

    def reply(request: httpx.Request) -> httpx.Response:
        nonlocal seen
        seen += 1
        if seen == 1:
            return httpx.Response(503, headers={"Retry-After": "0"})
        return httpx.Response(200, json={"answers": {"d0": {"noul": 0.7}}, "usage": {}})

    reranker = _reranker(
        reply,
        factory=lambda: AsyncRetrying(
            stop=stop_after_attempt(2), reraise=True, retry=_retry_like_platform, wait=_no_wait
        ),
    )
    assert await reranker.rerank(_decision_model(), "q", ["a"], top_n=1) == [RerankScore(0, 0.7)]
    assert seen == 2


async def test_decision_reranker_refuses_a_provider_without_a_key() -> None:
    handle = _decision_model()
    keyless = replace(handle, access=replace(handle.access, api_key=None))
    calls: list[httpx.Request] = []
    with pytest.raises(AppError) as err:
        await _reranker(_decisions_reply({"d0": 0.5}, calls)).rerank(keyless, "q", ["a"], top_n=1)
    assert err.value.code is ErrorCode.LLM_PROVIDER_REJECTED
    assert calls == [], "no request goes out without a key"


async def test_decision_reranker_batches_documents_over_the_batch_size_and_keeps_global_indices() -> None:
    calls: list[httpx.Request] = []
    probabilities = {f"d{i}": round(i / 100, 2) for i in range(70)}
    reranker = _reranker(_decisions_reply(probabilities, calls), batch_size=30)
    scores = await reranker.rerank(_decision_model(), "q", [f"doc {i}" for i in range(70)], top_n=70)
    assert len(calls) == 3, "30 + 30 + 10"
    assert {s.index: s.score for s in scores} == {i: probabilities[f"d{i}"] for i in range(70)}
    second = json.loads(calls[1].content)
    assert second["state"]["documents"][0] == "doc 30", "each batch carries its own documents"
    assert set(second["questions"]) == {f"d{i}" for i in range(30, 60)}
    # Instruction indices are local to the batch's state; the ids are global.
    assert "documents[0]" in second["questions"]["d30"]["instructions"]
    assert "documents[29]" in second["questions"]["d59"]["instructions"]


async def test_decision_reranker_reports_each_call_usage_for_the_eval_price() -> None:
    calls: list[httpx.Request] = []
    usage = {"input_tokens": 1200, "output_tokens": 3, "cost": 0.000024}
    reranker = _reranker(_decisions_reply({f"d{i}": 0.5 for i in range(40)}, calls, usage), batch_size=30)
    model = _decision_model()
    with collect_usage() as sink:
        await reranker.rerank(model, "q", [f"doc {i}" for i in range(40)], top_n=40)
    assert len(sink) == 2, "one usage record per HTTP call"
    assert all(u.model is model and u.cost == 0.000024 for u in sink)
    assert all((u.input_tokens, u.output_tokens) == (1200, 3) for u in sink)


async def test_decision_reranker_reports_unknown_usage_as_none_not_zero() -> None:
    reranker = _reranker(_decisions_reply({"d0": 0.5}, [], usage=None))
    with collect_usage() as sink:
        await reranker.rerank(_decision_model(), "q", ["a"], top_n=1)
    assert [(u.cost, u.input_tokens, u.output_tokens) for u in sink] == [(None, None, None)]


async def test_decision_reranker_records_metrics_and_safe_logs() -> None:
    reader = InMemoryMetricReader()
    provider = MeterProvider(metric_readers=[reader])
    try:
        reranker = _reranker(
            _decisions_reply({"d0": 0.5}, []), metrics=WorkerMetrics(provider.get_meter(__name__))
        )
        with bound_contextvars(request_id="req_rerank"), capture_logs() as logs:
            await reranker.rerank(_decision_model(), "private query", ["private doc"], top_n=1)
        assert logs[0]["request_id"] == "req_rerank" and logs[0]["duration_ms"] >= 0
        assert logs[0]["kind"] == "decision" and logs[0]["outcome"] == "success"
        assert "private" not in str(logs) and "sk-test" not in str(logs)
        data = reader.get_metrics_data()
        assert data is not None
        metrics = {
            metric.name: metric
            for resource in data.resource_metrics
            for scope in resource.scope_metrics
            for metric in scope.metrics
        }
        for name in ("ragx_rerank_calls_total", "ragx_rerank_call_duration_seconds"):
            assert [dict(p.attributes) for p in metrics[name].data.data_points] == [
                {"kind": "decision", "outcome": "success"}
            ]
    finally:
        provider.shutdown()


async def test_decision_reranker_counts_a_failed_call_as_an_error_outcome() -> None:
    reader = InMemoryMetricReader()
    provider = MeterProvider(metric_readers=[reader])
    try:
        reranker = _reranker(_status_reply(500), metrics=WorkerMetrics(provider.get_meter(__name__)))
        with pytest.raises(AppError):
            await reranker.rerank(_decision_model(), "q", ["a"], top_n=1)
        data = reader.get_metrics_data()
        assert data is not None
        points = [
            p
            for resource in data.resource_metrics
            for scope in resource.scope_metrics
            for metric in scope.metrics
            if metric.name == "ragx_rerank_calls_total"
            for p in metric.data.data_points
        ]
        assert [dict(p.attributes) for p in points] == [{"kind": "decision", "outcome": "error"}]
    finally:
        provider.shutdown()


async def test_an_empty_document_list_makes_no_request() -> None:
    calls: list[httpx.Request] = []
    assert await _reranker(_decisions_reply({}, calls)).rerank(_decision_model(), "q", [], top_n=3) == []
    assert calls == []


def _retry_like_platform(state: Any) -> bool:
    from thomas_ragx.platform.retry import is_retryable

    outcome = state.outcome
    return outcome is not None and outcome.failed and is_retryable(outcome.exception())


def _no_wait(_: Any) -> float:
    return 0.0
