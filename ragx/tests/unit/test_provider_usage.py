from decimal import Decimal
from typing import Any
from unittest.mock import MagicMock
from uuid import uuid4

import httpx
import litellm
import pytest
from opentelemetry.metrics import NoOpMeterProvider
from pydantic import SecretStr

from thomas_ragx.platform.config import Config
from thomas_ragx.platform.retry import retrying
from thomas_ragx.providers import embedding, openrouter_rerank
from thomas_ragx.providers.embedding import LiteLLMEmbedder
from thomas_ragx.providers.usage import collect_usage, record_usage
from thomas_ragx.registry.model import (
    Capability,
    ModelHandle,
    ModelRecord,
    ModelSource,
    ProviderAccess,
    ProviderKind,
)
from thomas_ragx.retrieval import rerank
from thomas_ragx.retrieval.rerank import LiteLLMReranker
from thomas_ragx.worker.metrics import WorkerMetrics


@pytest.fixture(autouse=True)
def _silent_loggers(monkeypatch: pytest.MonkeyPatch) -> None:
    # The module loggers may cache their processors on first use, which would blind the log-capturing tests
    # of the same modules that run after this file.
    monkeypatch.setattr(embedding, "log", MagicMock())
    monkeypatch.setattr(rerank, "log", MagicMock())


def _handle() -> ModelHandle:
    record = ModelRecord(
        uuid4(),
        uuid4(),
        "m",
        frozenset({Capability.EMBEDDING}),
        False,
        4,
        None,
        Decimal("1e-7"),
        Decimal("4e-7"),
        ModelSource.MANUAL,
    )
    return ModelHandle(record, ProviderAccess(ProviderKind.OPENAI, "", SecretStr("sk")))


def test_usage_is_recorded_only_inside_a_collecting_scope() -> None:
    model = _handle()
    record_usage(model, cost=0.1, input_tokens=1, output_tokens=0)  # no scope: dropped, no error
    with collect_usage() as calls:
        record_usage(model, cost=0.1, input_tokens=1, output_tokens=None)
    record_usage(model, cost=0.2, input_tokens=1, output_tokens=0)
    assert [(c.cost, c.input_tokens, c.output_tokens) for c in calls] == [(0.1, 1, None)]


@pytest.mark.parametrize(
    "usage, expected",
    [
        (type("U", (), {"cost": 0.0005, "prompt_tokens": 12})(), (0.0005, 12, 0)),
        (type("U", (), {"prompt_tokens": 12})(), (None, 12, 0)),  # an embedding has no output side
        (None, (None, None, None)),
    ],
)
async def test_the_embedder_reports_the_usage_the_provider_returned(
    monkeypatch: pytest.MonkeyPatch, usage: Any, expected: tuple[Any, ...]
) -> None:
    async def fake(**_: Any) -> Any:
        return type("R", (), {"data": [{"embedding": [0.1] * 4, "index": 0}], "usage": usage})

    monkeypatch.setattr(litellm, "aembedding", fake)
    config = Config(minio_access_key="a", minio_secret_key="s")
    embedder = LiteLLMEmbedder(
        lambda: retrying(config), metrics=WorkerMetrics(NoOpMeterProvider().get_meter(__name__))
    )
    with collect_usage() as calls:
        await embedder.embed(_handle(), ["x"])
    assert [(c.cost, c.input_tokens, c.output_tokens) for c in calls] == [expected]


@pytest.mark.parametrize(
    "usage, expected",
    [
        ({"cost": 0.001}, (0.001, None, None)),
        ({"prompt_tokens": 50}, (None, 50, 0)),  # a rerank has no output side either
        (None, (None, None, None)),
    ],
)
async def test_the_openrouter_rerank_reports_the_usage_of_its_payload(
    monkeypatch: pytest.MonkeyPatch, usage: Any, expected: tuple[Any, ...]
) -> None:
    body: dict[str, Any] = {"results": [{"index": 0, "relevance_score": 0.8}]}
    if usage is not None:
        body["usage"] = usage
    client_type = httpx.AsyncClient
    monkeypatch.setattr(
        openrouter_rerank.httpx,
        "AsyncClient",
        lambda **kwargs: client_type(
            transport=httpx.MockTransport(lambda _: httpx.Response(200, json=body)), **kwargs
        ),
    )
    handle = ModelHandle(_handle().record, ProviderAccess(ProviderKind.OPENROUTER, "", SecretStr("sk")))
    config = Config(minio_access_key="a", minio_secret_key="s")
    reranker = LiteLLMReranker(
        lambda: retrying(config),
        metrics=WorkerMetrics(NoOpMeterProvider().get_meter(__name__)),
        timeout_seconds=5,
    )
    with collect_usage() as calls:
        await reranker.rerank(handle, "q", ["a"], 1)
    assert [(c.cost, c.input_tokens, c.output_tokens) for c in calls] == [expected]
