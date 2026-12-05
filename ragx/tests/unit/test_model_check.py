from typing import Any
from uuid import uuid4

import pytest
import structlog
from structlog.testing import capture_logs

from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.registry import model_check
from thomas_ragx.registry.model import Capability, ModelRecord, ModelSource, ProviderAccess, ProviderKind
from thomas_ragx.registry.model_check import LiteLLMModelChecker

ACCESS = ProviderAccess(ProviderKind.OPENROUTER, "", None)
MODEL = ModelRecord(
    uuid4(),
    uuid4(),
    "acme/embed",
    frozenset({Capability.EMBEDDING}),
    False,
    None,
    None,
    None,
    None,
    ModelSource.MANUAL,
)


class Response:
    def __init__(self, vector: list[float]) -> None:
        self.data = [{"embedding": vector}]


async def test_a_failed_probe_logs_one_event_and_maps_to_provider_rejected(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    import litellm

    monkeypatch.setattr(model_check, "log", structlog.get_logger("test"))

    async def boom(**_: Any) -> Any:
        raise RuntimeError("401 sk-secret")

    monkeypatch.setattr(litellm, "aembedding", boom)
    with capture_logs() as logs, pytest.raises(AppError) as failure:
        await LiteLLMModelChecker(1.0).measure_embedding_dims(ACCESS, MODEL)
    assert failure.value.code is ErrorCode.LLM_PROVIDER_REJECTED
    assert len(logs) == 1
    event = logs[0]
    assert (event["outcome"], event["error_type"]) == ("error", "RuntimeError")
    assert "duration_ms" in event
    assert "sk-secret" not in str(logs)


async def test_a_successful_probe_logs_one_event_and_returns_the_vector_length(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    import litellm

    monkeypatch.setattr(model_check, "log", structlog.get_logger("test"))

    async def fine(**_: Any) -> Any:
        return Response([0.1, 0.2, 0.3])

    monkeypatch.setattr(litellm, "aembedding", fine)
    with capture_logs() as logs:
        dims = await LiteLLMModelChecker(1.0).measure_embedding_dims(ACCESS, MODEL)
    assert dims == 3
    assert [(event["outcome"], event["log_level"]) for event in logs] == [("success", "info")]


class _Store:
    def __init__(self) -> None:
        self.rows: list[Any] = []

    async def write(self, rows: Any) -> None:
        self.rows.extend(rows)


class _Recorder:
    def observe_usage_record(self, *_: Any) -> None: ...

    def observe_usage_flush(self, *_: Any) -> None: ...


def _checker(store: _Store) -> LiteLLMModelChecker:
    from thomas_ragx.providers.usage_scope import UsageLedger

    return LiteLLMModelChecker(1.0, usage=UsageLedger(store, _Recorder(), flush_timeout_seconds=1.0))


async def test_a_bare_probe_records_a_platform_probe_row_with_the_billed_usage(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    import litellm

    async def fine(**_: Any) -> Any:
        response = Response([0.1, 0.2])
        response.usage = type("U", (), {"prompt_tokens": 1, "cost": 0.0000002})()  # type: ignore[attr-defined]
        return response

    monkeypatch.setattr(litellm, "aembedding", fine)
    store = _Store()
    await _checker(store).measure_embedding_dims(ACCESS, MODEL)
    [row] = store.rows
    assert (row.org_id, row.flow, row.operation, row.model_name, row.cost_source) == (
        "platform",
        "probe",
        "embedding",
        "acme/embed",
        "provider",
    )
    assert row.input_tokens == 1


async def test_a_probe_inside_an_attributed_scope_keeps_that_org(monkeypatch: pytest.MonkeyPatch) -> None:
    import litellm

    from thomas_ragx.providers.usage_scope import UsageLedger

    async def fine(**_: Any) -> Any:
        return Response([0.1, 0.2])

    monkeypatch.setattr(litellm, "aembedding", fine)
    store = _Store()
    checker = _checker(store)
    ledger = UsageLedger(store, _Recorder(), flush_timeout_seconds=1.0)
    async with ledger.scope(org_id="org-a", flow="probe", request_id="r"):
        await checker.measure_embedding_dims(ACCESS, MODEL)
    assert [(row.org_id, row.flow) for row in store.rows] == [("org-a", "probe")]


async def test_a_failed_probe_with_no_response_records_nothing(monkeypatch: pytest.MonkeyPatch) -> None:
    import litellm

    async def boom(**_: Any) -> Any:
        raise RuntimeError("down")

    monkeypatch.setattr(litellm, "aembedding", boom)
    store = _Store()
    with pytest.raises(AppError):
        await _checker(store).measure_embedding_dims(ACCESS, MODEL)
    assert store.rows == []
