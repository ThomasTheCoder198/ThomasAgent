from typing import Any
from uuid import uuid4

import httpx
import litellm
import pytest
from opentelemetry.metrics import NoOpMeterProvider
from pydantic import SecretStr, ValidationError

from thomas_ragx.kb.dto import KnowledgeBaseWrite
from thomas_ragx.platform.config import Config
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.retry import retrying
from thomas_ragx.providers.embedding import LiteLLMEmbedder
from thomas_ragx.registry.model import (
    Capability,
    ModelHandle,
    ModelRecord,
    ModelSource,
    ProviderAccess,
    ProviderKind,
)
from thomas_ragx.registry.model_check import LiteLLMModelChecker
from thomas_ragx.worker.metrics import WorkerMetrics

NATIVE = 8
REQUESTED = 4
ACCESS = ProviderAccess(ProviderKind.OPENROUTER, "", SecretStr("sk-test"))
RECORD = ModelRecord(
    uuid4(),
    uuid4(),
    "acme/embed",
    frozenset({Capability.EMBEDDING}),
    False,
    NATIVE,
    None,
    None,
    None,
    ModelSource.MANUAL,
)


class Response:
    def __init__(self, length: int, count: int = 1) -> None:
        self.data = [{"embedding": [0.1] * length, "index": i} for i in range(count)]
        self.usage = None


def _capture_aembedding(
    monkeypatch: pytest.MonkeyPatch, length_for: Any = lambda kwargs: NATIVE
) -> list[dict[str, Any]]:
    calls: list[dict[str, Any]] = []

    async def fake(**kwargs: Any) -> Any:
        calls.append(kwargs)
        return Response(length_for(kwargs), len(kwargs["input"]))

    monkeypatch.setattr(litellm, "aembedding", fake)
    return calls


def _embedder() -> LiteLLMEmbedder:
    config = Config(minio_access_key="a", minio_secret_key="s")
    return LiteLLMEmbedder(
        lambda: retrying(config), metrics=WorkerMetrics(NoOpMeterProvider().get_meter(__name__))
    )


async def test_embedder_passes_dimensions_only_when_asked(monkeypatch: pytest.MonkeyPatch) -> None:
    calls = _capture_aembedding(monkeypatch)
    handle = ModelHandle(RECORD, ACCESS)
    await _embedder().embed(handle, ["a"])
    await _embedder().embed(handle, ["a"], dimensions=REQUESTED)
    assert "dimensions" not in calls[0] and calls[1]["dimensions"] == REQUESTED


async def test_probe_returns_the_requested_length_and_sends_dimensions(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    calls = _capture_aembedding(monkeypatch, lambda kwargs: kwargs["dimensions"])
    length = await LiteLLMModelChecker(1.0).probe_embedding_dimensions(ACCESS, RECORD, REQUESTED)
    assert length == REQUESTED and calls[0]["dimensions"] == REQUESTED


async def test_probe_refuses_a_model_that_ignores_dimensions(monkeypatch: pytest.MonkeyPatch) -> None:
    _capture_aembedding(monkeypatch)  # always the native length
    with pytest.raises(AppError) as caught:
        await LiteLLMModelChecker(1.0).probe_embedding_dimensions(ACCESS, RECORD, REQUESTED)
    assert caught.value.code is ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH


@pytest.mark.parametrize(
    "error",
    [
        litellm.BadRequestError("dimensions must be 2048", "openrouter", "m"),
        litellm.UnprocessableEntityError(
            "dimensions out of range",
            "openrouter",
            "m",
            response=httpx.Response(422, request=httpx.Request("POST", "https://x.test/embeddings")),
        ),
    ],
)
async def test_probe_refuses_a_provider_that_rejects_dimensions_with_a_4xx(
    monkeypatch: pytest.MonkeyPatch, error: Exception
) -> None:
    async def reject(**_: Any) -> Any:
        raise error

    monkeypatch.setattr(litellm, "aembedding", reject)
    with pytest.raises(AppError) as caught:
        await LiteLLMModelChecker(1.0).probe_embedding_dimensions(ACCESS, RECORD, REQUESTED)
    assert caught.value.code is ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH


class _StatusError(Exception):
    def __init__(self, status_code: int) -> None:
        super().__init__(f"HTTP {status_code}")
        self.status_code = status_code


@pytest.mark.parametrize(
    "error",
    [
        litellm.APIConnectionError("down", "openrouter", "m"),
        _StatusError(402),  # out of credits: not the model's fault (R-8u)
        _StatusError(401),
        _StatusError(429),
        _StatusError(502),
    ],
)
async def test_probe_does_not_blame_the_model_for_an_outage_or_a_key_or_credit_problem(
    monkeypatch: pytest.MonkeyPatch, error: Exception
) -> None:
    async def down(**_: Any) -> Any:
        raise error

    monkeypatch.setattr(litellm, "aembedding", down)
    with pytest.raises(AppError) as caught:
        await LiteLLMModelChecker(1.0).probe_embedding_dimensions(ACCESS, RECORD, REQUESTED)
    assert caught.value.code is not ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH


def test_kb_write_accepts_an_optional_positive_embedding_dimensions() -> None:
    assert KnowledgeBaseWrite.model_validate({"name": "x"}).embedding_dimensions is None
    assert (
        KnowledgeBaseWrite.model_validate({"name": "x", "embeddingDimensions": 1536}).embedding_dimensions
        == 1536
    )
    for bad in (0, -1, "1536", 1.5):
        with pytest.raises(ValidationError):
            KnowledgeBaseWrite.model_validate({"name": "x", "embeddingDimensions": bad})


def test_the_override_switch_is_off_by_default() -> None:
    assert Config(minio_access_key="a", minio_secret_key="s").embedding_dims_override_enabled is False
