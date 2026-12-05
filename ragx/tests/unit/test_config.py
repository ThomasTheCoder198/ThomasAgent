from datetime import timedelta
from pathlib import Path

import pytest
from pydantic import ValidationError

from thomas_ragx.platform.config import Config


@pytest.mark.parametrize(
    ("environment_variable", "field_name", "environment_value", "expected", "override", "default"),
    [
        ("RAG_ENV", "environment", "alias-test", "alias-test", "constructor-test", "dev"),
        ("RAG_RETRY_BASE_DELAY_S", "retry_base_delay_seconds", "0.75", 0.75, 0.5, 0.2),
        ("RAG_RETRY_MAX_DELAY_S", "retry_max_delay_seconds", "12.5", 12.5, 8.0, 10.0),
    ],
)
def test_config_preserves_environment_alias_and_named_construction(
    monkeypatch: pytest.MonkeyPatch,
    environment_variable: str,
    field_name: str,
    environment_value: str,
    expected: str | float,
    override: str | float,
    default: str | float,
) -> None:
    monkeypatch.setenv(environment_variable, environment_value)

    config = Config(minio_access_key="a", minio_secret_key="s")
    assert getattr(config, field_name) == expected

    configured_by_name = Config(**{field_name: override}, minio_access_key="a", minio_secret_key="s")
    assert getattr(configured_by_name, field_name) == override

    monkeypatch.delenv(environment_variable)
    monkeypatch.setenv(f"RAG_{field_name.upper()}", environment_value)
    config_without_legacy_variable = Config(minio_access_key="a", minio_secret_key="s")
    assert getattr(config_without_legacy_variable, field_name) == default


def test_config_preserves_renamed_field_defaults(monkeypatch: pytest.MonkeyPatch) -> None:
    for environment_variable in (
        "RAG_ENV",
        "RAG_ENVIRONMENT",
        "RAG_RETRY_BASE_DELAY_S",
        "RAG_RETRY_BASE_DELAY_SECONDS",
        "RAG_RETRY_MAX_DELAY_S",
        "RAG_RETRY_MAX_DELAY_SECONDS",
    ):
        monkeypatch.delenv(environment_variable, raising=False)

    config = Config(minio_access_key="a", minio_secret_key="s")

    assert config.environment == "dev"
    assert config.retry_base_delay_seconds == 0.2
    assert config.retry_max_delay_seconds == 10.0


def test_http_keep_alive_is_positive_and_longer_than_core_idle_timeout() -> None:
    config = Config(minio_access_key="a", minio_secret_key="s")
    assert config.http_keep_alive_seconds == 75
    with pytest.raises(ValidationError):
        Config(http_keep_alive_seconds=0, minio_access_key="a", minio_secret_key="s")


def test_config_layers_yaml_dotenv_environment_and_constructor(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    env_file = tmp_path / ".env"
    env_file.write_text(
        "RAG_VAULT_MASTER_KEY=local-vault-key\n"
        "RAG_MINIO_ACCESS_KEY=local-access\n"
        "RAG_MINIO_SECRET_KEY=local-secret\n"
        "RAG_RETRY_MAX_ATTEMPTS=7\n"
        "POSTGRES_USER=unrelated-value\n",
        encoding="utf-8",
    )
    monkeypatch.delenv("RAG_RETRY_MAX_ATTEMPTS", raising=False)
    monkeypatch.delenv("RAG_VAULT_MASTER_KEY", raising=False)
    config = Config(_env_file=env_file)
    assert config.retry_max_attempts == 7
    assert config.http_port == 8090
    assert config.vault_master_key.get_secret_value() == "local-vault-key"

    monkeypatch.setenv("RAG_RETRY_MAX_ATTEMPTS", "3")
    assert Config(_env_file=env_file).retry_max_attempts == 3
    assert Config(_env_file=env_file, retry_max_attempts=2).retry_max_attempts == 2


def test_presign_settings_have_safe_defaults_and_are_validated(monkeypatch: pytest.MonkeyPatch) -> None:
    config = Config(minio_access_key="a", minio_secret_key="s")
    assert config.s3_public_endpoint == "http://localhost:9000"
    assert config.s3_region == "us-east-1"
    assert config.upload_url_ttl == timedelta(minutes=15)
    assert config.download_url_ttl == timedelta(seconds=60)
    monkeypatch.setenv("RAG_DOWNLOAD_URL_TTL", "PT30S")  # env overrides are ISO 8601
    assert Config(minio_access_key="a", minio_secret_key="s").download_url_ttl == timedelta(seconds=30)
    for field, value in [
        ("s3_public_endpoint", "localhost:9000"),
        ("s3_public_endpoint", "ftp://files.example"),
        ("s3_public_endpoint", "http://files.example/prefix"),
        ("upload_url_ttl", timedelta(0)),
        ("download_url_ttl", timedelta(days=8)),
    ]:
        with pytest.raises(ValidationError):
            Config(minio_access_key="a", minio_secret_key="s", **{field: value})


def test_config_defaults_for_the_rag_pipeline() -> None:
    config = Config(minio_access_key="a", minio_secret_key="s")
    assert config.upload_max_bytes == 52_428_800
    assert config.eval_fetch_max_bytes == 52_428_800
    assert config.eval_fetch_timeout_seconds == 60.0
    assert config.eval_max_setup_usd == 1.0
    assert config.eval_generation_input_tokens_per_doc == 30_000
    assert config.eval_generation_output_tokens_per_doc == 6_000
    assert (config.eval_items_per_doc, config.eval_figure_items_target) == (8, 16)
    assert (config.eval_figure_min_area_ratio, config.eval_figure_render_zoom) == (0.02, 2.0)
    assert config.eval_figure_questions_per_page == 1
    assert (config.eval_figure_cluster_tolerance, config.eval_figure_region_padding) == (3.0, 20.0)
    assert (config.eval_min_slice_items, config.eval_bootstrap_samples) == (10, 1000)
    assert (config.eval_bootstrap_seed, config.eval_phoenix_url) == (20261028, "http://phoenix:6006")
    assert config.eval_max_dropped_share == 0.02
    assert config.ingest_concurrency == 2
    assert config.ingest_visibility_timeout_milliseconds == 1_800_000
    assert config.worker_heartbeat_interval_seconds == 10.0
    assert config.sweep_interval_seconds == 600.0
    assert (config.usage_retention_days, config.usage_flush_timeout_seconds) == (90, 5.0)
    assert config.upload_sweep_grace_seconds == 300
    assert config.datalab_api_key is None
    assert config.ocr_base_url == "https://www.datalab.to"
    assert (config.datalab_mode, config.datalab_retry_mode) == ("balanced", "accurate")
    assert config.datalab_min_quality == 3.0
    assert config.datalab_skip_cache is False


def test_config_rejects_a_visibility_timeout_shorter_than_two_converts() -> None:
    with pytest.raises(ValidationError):
        Config(
            minio_access_key="a",
            minio_secret_key="s",
            datalab_timeout_seconds=600.0,
            ingest_visibility_timeout_milliseconds=1_200_000,
        )


def test_config_visibility_boundary_is_two_datalab_timeouts_plus_the_stream_visibility_timeout() -> None:
    # 2 converts x 600 s x 1000 + 60_000 ms stream visibility = 1_260_000 ms: at the sum is rejected (A11).
    bounds = {"datalab_timeout_seconds": 600.0, "stream_visibility_timeout_milliseconds": 60_000}
    with pytest.raises(ValidationError):
        Config(
            minio_access_key="a",
            minio_secret_key="s",
            ingest_visibility_timeout_milliseconds=1_260_000,
            **bounds,
        )
    config = Config(
        minio_access_key="a",
        minio_secret_key="s",
        ingest_visibility_timeout_milliseconds=1_260_001,
        **bounds,
    )
    assert config.ingest_visibility_timeout_milliseconds == 1_260_001


def test_config_rejects_zero_ingest_concurrency() -> None:
    with pytest.raises(ValidationError):
        Config(minio_access_key="a", minio_secret_key="s", ingest_concurrency=0)


def test_datalab_key_comes_only_from_the_rag_variable(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("DATALAB_API_KEY", "ignored")
    assert Config(minio_access_key="a", minio_secret_key="s").datalab_api_key is None
    monkeypatch.setenv("RAG_DATALAB_API_KEY", "dl-key")
    key = Config(minio_access_key="a", minio_secret_key="s").datalab_api_key
    assert key is not None and key.get_secret_value() == "dl-key"


def test_blank_datalab_key_counts_as_no_key(monkeypatch: pytest.MonkeyPatch) -> None:
    assert Config(minio_access_key="a", minio_secret_key="s", datalab_api_key="").datalab_api_key is None
    assert Config(minio_access_key="a", minio_secret_key="s", datalab_api_key="  ").datalab_api_key is None
    monkeypatch.setenv("RAG_DATALAB_API_KEY", "")
    assert Config(minio_access_key="a", minio_secret_key="s").datalab_api_key is None


@pytest.mark.parametrize("interval", [0, -2])
def test_config_rejects_a_non_positive_datalab_poll_interval(interval: int) -> None:
    with pytest.raises(ValidationError):
        Config(minio_access_key="a", minio_secret_key="s", datalab_poll_interval_seconds=interval)


def test_local_first_extensions_default_and_environment_override(monkeypatch: pytest.MonkeyPatch) -> None:
    assert Config(minio_access_key="a", minio_secret_key="s").local_first_extensions == (".docx", ".pptx")
    monkeypatch.setenv("RAG_LOCAL_FIRST_EXTENSIONS", '[".DOCX"]')
    assert Config(minio_access_key="a", minio_secret_key="s").local_first_extensions == (".docx",)
    monkeypatch.setenv("RAG_LOCAL_FIRST_EXTENSIONS", "[]")
    assert Config(minio_access_key="a", minio_secret_key="s").local_first_extensions == ()


@pytest.mark.parametrize("entry", ["docx", "."])
def test_local_first_extensions_must_look_like_extensions(entry: str) -> None:
    with pytest.raises(ValidationError):
        Config(minio_access_key="a", minio_secret_key="s", local_first_extensions=(entry,))


def test_config_rejects_a_datalab_timeout_shorter_than_one_poll() -> None:
    with pytest.raises(ValidationError):
        Config(
            minio_access_key="a",
            minio_secret_key="s",
            datalab_timeout_seconds=1.0,
            datalab_poll_interval_seconds=2,
        )
    config = Config(
        minio_access_key="a",
        minio_secret_key="s",
        datalab_timeout_seconds=2.0,
        datalab_poll_interval_seconds=2,
    )
    assert config.datalab_timeout_seconds == 2.0


def test_config_rejects_overlap_not_below_target() -> None:
    with pytest.raises(ValidationError):
        Config(minio_access_key="a", minio_secret_key="s", chunk_overlap_words=400, chunk_target_words=350)


@pytest.mark.parametrize(
    ("target", "maximum", "overlap"),
    [(0, 700, 0), (350, 0, 50), (350, 700, -1), (701, 700, 50), (350, 700, 350)],
)
def test_config_rejects_invalid_chunk_limits(target: int, maximum: int, overlap: int) -> None:
    with pytest.raises(ValidationError):
        Config(
            minio_access_key="a",
            minio_secret_key="s",
            chunk_target_words=target,
            chunk_max_words=maximum,
            chunk_overlap_words=overlap,
        )


def test_config_chunk_defaults() -> None:
    config = Config(minio_access_key="a", minio_secret_key="s")
    assert (config.chunk_target_words, config.chunk_max_words, config.chunk_overlap_words) == (350, 700, 50)


@pytest.mark.parametrize(
    ("field", "default"),
    [("node_summary_max_nodes", 200), ("node_summary_input_chars", 4000), ("node_summary_max_tokens", 120)],
)
def test_summary_config_defaults_and_positive_limits(field: str, default: int) -> None:
    config = Config(minio_access_key="a", minio_secret_key="s")
    assert config.node_summaries_enabled is True
    assert getattr(config, field) == default
    for invalid in (0, -1):
        with pytest.raises(ValidationError):
            Config(**{field: invalid}, minio_access_key="a", minio_secret_key="s")


def test_redis_socket_timeout_default_outlasts_the_stream_block() -> None:
    config = Config(minio_access_key="a", minio_secret_key="s")
    assert config.redis_socket_timeout_seconds * 1000 > config.stream_block_milliseconds


@pytest.mark.parametrize(
    ("timeout_seconds", "block_milliseconds"),
    [(5.0, 5000), (4.0, 5000), (0.0, 5000), (-1.0, 5000)],
)
def test_config_rejects_a_redis_socket_timeout_not_above_the_stream_block(
    timeout_seconds: float, block_milliseconds: int
) -> None:
    # A blocking XREADGROUP that outlasts the socket read timeout raises TimeoutError on every idle poll.
    with pytest.raises(ValidationError):
        Config(
            minio_access_key="a",
            minio_secret_key="s",
            redis_socket_timeout_seconds=timeout_seconds,
            stream_block_milliseconds=block_milliseconds,
        )


def test_config_accepts_a_redis_socket_timeout_just_above_the_stream_block() -> None:
    config = Config(
        minio_access_key="a",
        minio_secret_key="s",
        redis_socket_timeout_seconds=5.5,
        stream_block_milliseconds=5000,
    )
    assert config.redis_socket_timeout_seconds == 5.5


def test_ingest_deadline_lease_and_reclaim_are_ordered() -> None:
    # m3: deadline < lease < Redis reclaim, so a crash-reclaimed entry always finds an expired lease.
    config = Config(minio_access_key="a", minio_secret_key="s")
    reclaim_seconds = config.ingest_visibility_timeout_milliseconds / 1000
    margin_seconds = config.stream_visibility_timeout_milliseconds / 1000
    assert config.ingest_job_deadline_seconds == reclaim_seconds - margin_seconds == 1740
    assert config.ingest_lease_seconds == reclaim_seconds - margin_seconds / 2 == 1770
    assert config.ingest_job_deadline_seconds < config.ingest_lease_seconds < reclaim_seconds
    assert config.ingest_recovery_grace_seconds == margin_seconds


@pytest.mark.parametrize("timeout_ms", [99, 30001])
def test_tool_timeout_must_fit_the_app_contract(timeout_ms: int) -> None:
    # The manifest publishes this value; an out-of-range override must fail at config load, not at app start.
    with pytest.raises(ValidationError):
        Config(tool_timeout_ms=timeout_ms, minio_access_key="a", minio_secret_key="s")


@pytest.mark.parametrize("timeout_ms", [100, 30000])
def test_tool_timeout_accepts_the_contract_bounds(timeout_ms: int) -> None:
    assert (
        Config(tool_timeout_ms=timeout_ms, minio_access_key="a", minio_secret_key="s").tool_timeout_ms
        == timeout_ms
    )
