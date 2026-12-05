"""Every provider call kind leaves a usage record with its operation, outcome and duration (F7)."""

from decimal import Decimal
from pathlib import Path
from types import SimpleNamespace
from typing import Any
from uuid import uuid4

import litellm
import pytest
from opentelemetry.metrics import NoOpMeterProvider
from opentelemetry.sdk.trace import TracerProvider
from pydantic import SecretStr

from tests.unit.parsing.test_parse_service import FakeConverter
from thomas_ragx.parsing.registry import local_registry
from thomas_ragx.parsing.service import ParseService
from thomas_ragx.platform.config import Config
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.retry import retrying
from thomas_ragx.providers.chat import LiteLLMChat
from thomas_ragx.providers.embedding import LiteLLMEmbedder
from thomas_ragx.providers.usage import ProviderUsage, collect_usage
from thomas_ragx.registry.model import (
    Capability,
    ModelHandle,
    ModelRecord,
    ModelSource,
    ProviderAccess,
    ProviderKind,
)
from thomas_ragx.retrieval.rerank import LiteLLMReranker
from thomas_ragx.worker.metrics import WorkerMetrics


def _metrics() -> WorkerMetrics:
    return WorkerMetrics(NoOpMeterProvider().get_meter(__name__))


def _handle(kind: ProviderKind = ProviderKind.OPENAI) -> ModelHandle:
    record = ModelRecord(
        uuid4(), uuid4(), "m", frozenset({Capability.CHAT}), False, 4, None, None, None, ModelSource.MANUAL
    )
    return ModelHandle(record, ProviderAccess(kind, "", SecretStr("sk")))


def _view(calls: list[ProviderUsage]) -> list[tuple[Any, ...]]:
    return [
        (c.detail.operation, c.detail.outcome, c.detail.error_code, c.cost, c.input_tokens, c.output_tokens)
        for c in calls
    ]


def _embedder() -> LiteLLMEmbedder:
    config = Config(minio_access_key="a", minio_secret_key="s", retry_max_attempts=1)
    return LiteLLMEmbedder(lambda: retrying(config), metrics=_metrics())


async def test_a_billed_embedding_the_validator_rejects_is_still_recorded_as_an_error_row(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    async def mismatched(**_: Any) -> Any:
        usage = SimpleNamespace(prompt_tokens=7, cost=0.0000003)
        return SimpleNamespace(data=[{"embedding": [0.1], "index": 5}], usage=usage)  # index 5 of 1 text

    monkeypatch.setattr(litellm, "aembedding", mismatched)
    with collect_usage() as calls, pytest.raises(AppError) as raised:
        await _embedder().embed(_handle(), ["x"])
    assert raised.value.code is ErrorCode.INGEST_EMBEDDING_MISMATCH
    assert _view(calls) == [("embedding", "error", "INGEST_EMBEDDING_MISMATCH", 0.0000003, 7, 0)]
    assert calls[0].detail.units == 1


async def test_an_embedding_call_that_raised_before_any_response_records_nothing(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    async def down(**_: Any) -> Any:
        raise TimeoutError

    monkeypatch.setattr(litellm, "aembedding", down)
    with collect_usage() as calls, pytest.raises(AppError):
        await _embedder().embed(_handle(), ["x"])
    assert calls == []


async def test_a_successful_embedding_records_operation_units_and_duration(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    async def fine(**_: Any) -> Any:
        return SimpleNamespace(
            data=[{"embedding": [0.1], "index": 1}, {"embedding": [0.2], "index": 0}],
            usage=SimpleNamespace(prompt_tokens=4),
        )

    monkeypatch.setattr(litellm, "aembedding", fine)
    with collect_usage() as calls:
        await _embedder().embed(_handle(), ["a", "b"])
    assert _view(calls) == [("embedding", "success", "", None, 4, 0)]
    assert calls[0].detail.units == 2 and calls[0].detail.duration_ms >= 0


def _reranker() -> LiteLLMReranker:
    config = Config(minio_access_key="a", minio_secret_key="s", retry_max_attempts=1)
    return LiteLLMReranker(lambda: retrying(config), metrics=_metrics(), timeout_seconds=5)


@pytest.mark.parametrize(
    "meta, expected",
    [
        ({"tokens": {"input_tokens": 40}}, (40, 0)),
        ({"billed_units": {"total_tokens": 25, "search_units": 1}}, (25, 0)),
        ({"billed_units": {"search_units": 1}}, (None, None)),  # a unit count is not a token count
        (None, (None, None)),
    ],
)
async def test_litellm_rerank_reads_billed_tokens_from_the_response_meta(
    monkeypatch: pytest.MonkeyPatch, meta: Any, expected: tuple[Any, Any]
) -> None:
    async def fake(**_: Any) -> Any:
        return SimpleNamespace(results=[{"index": 0, "relevance_score": 0.9}], meta=meta)

    monkeypatch.setattr(litellm, "arerank", fake)
    with collect_usage() as calls:
        await _reranker().rerank(_handle(ProviderKind.COHERE), "q", ["a"], 1)
    assert _view(calls) == [("rerank", "success", "", None, expected[0], expected[1])]
    assert calls[0].detail.units == 1


async def test_a_litellm_rerank_the_validator_rejects_still_records_the_billed_call(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    async def fake(**_: Any) -> Any:
        return SimpleNamespace(
            results=[{"index": 9, "relevance_score": 0.9}], meta={"tokens": {"input_tokens": 3}}
        )

    monkeypatch.setattr(litellm, "arerank", fake)
    with collect_usage() as calls, pytest.raises(AppError):
        await _reranker().rerank(_handle(ProviderKind.COHERE), "q", ["a"], 1)
    assert _view(calls) == [("rerank", "error", "LLM_PROVIDER_REJECTED", None, 3, 0)]


async def test_chat_calls_record_usage_with_the_chat_operation(monkeypatch: pytest.MonkeyPatch) -> None:
    async def fake(**_: Any) -> Any:
        usage = SimpleNamespace(prompt_tokens=11, completion_tokens=5, cost=0.00002)
        return SimpleNamespace(choices=[SimpleNamespace(message=SimpleNamespace(content="hi"))], usage=usage)

    monkeypatch.setattr(litellm, "acompletion", fake)
    config = Config(minio_access_key="a", minio_secret_key="s", retry_max_attempts=1)
    chat = LiteLLMChat(lambda: retrying(config), metrics=_metrics())
    with collect_usage() as calls:
        assert await chat.complete(_handle(), "p", 10) == "hi"
    assert _view(calls) == [("chat", "success", "", 0.00002, 11, 5)]


async def test_a_chat_response_without_usage_still_writes_a_row_with_unknown_values(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    async def fake(**_: Any) -> Any:
        return SimpleNamespace(choices=[SimpleNamespace(message=SimpleNamespace(content="hi"))])

    monkeypatch.setattr(litellm, "acompletion", fake)
    config = Config(minio_access_key="a", minio_secret_key="s", retry_max_attempts=1)
    chat = LiteLLMChat(lambda: retrying(config), metrics=_metrics())
    with collect_usage() as calls:
        await chat.complete(_handle(), "p", 10)
    assert _view(calls) == [("chat", "success", "", None, None, None)]


def _parser(converter: FakeConverter) -> ParseService:
    return ParseService(
        local_registry(),
        converter,
        mode="balanced",
        retry_mode="accurate",
        min_quality=3.0,
        local_first_extensions=frozenset(),
        tracer=TracerProvider().get_tracer(__name__),
    )


async def test_a_datalab_conversion_records_a_parse_row_priced_from_cents(tmp_path: Path) -> None:
    import pymupdf

    path = tmp_path / "a.pdf"
    with pymupdf.open() as doc:
        doc.new_page()
        doc.save(path)
    converter = FakeConverter(cost={"final_cost_cents": 7.5})
    with collect_usage() as calls:
        await _parser(converter).parse(path, ".pdf", external_parsing=True)
    [call] = calls
    assert call.model is None and (call.provider_kind, call.model_name) == ("datalab", "balanced")
    assert (call.detail.operation, call.detail.outcome, call.detail.units) == ("parse", "success", 2)
    assert Decimal(str(call.cost)) == Decimal("0.075")  # 7.5 cents


async def test_a_datalab_conversion_without_a_cost_breakdown_is_an_unknown_cost_row(tmp_path: Path) -> None:
    import pymupdf

    path = tmp_path / "a.pdf"
    with pymupdf.open() as doc:
        doc.new_page()
        doc.save(path)
    with collect_usage() as calls:
        await _parser(FakeConverter()).parse(path, ".pdf", external_parsing=True)
    assert [c.cost for c in calls] == [None] and calls[0].detail.operation == "parse"


async def test_a_billed_vision_response_without_choices_is_recorded_as_an_error_row(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    from thomas_ragx.ingest.figure_describer import LiteLLMFigureDescriber

    async def empty(**_: Any) -> Any:  # the provider billed the call, then returned no usable answer
        return SimpleNamespace(
            choices=[], usage=SimpleNamespace(prompt_tokens=9, completion_tokens=0, cost=0.0001)
        )

    monkeypatch.setattr(litellm, "acompletion", empty)
    config = Config(minio_access_key="a", minio_secret_key="s", retry_max_attempts=1)
    describer = LiteLLMFigureDescriber(lambda: retrying(config), metrics=_metrics())
    with collect_usage() as calls, pytest.raises(AppError):
        await describer.describe(_handle(), b"png", "caption")
    assert [(c.detail.operation, c.detail.outcome, c.cost, c.input_tokens) for c in calls] == [
        ("vision", "error", 0.0001, 9)
    ]
