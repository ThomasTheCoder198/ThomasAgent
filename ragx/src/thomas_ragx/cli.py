import asyncio
import contextlib
import json
import os
import signal
from collections.abc import Iterator, Sequence
from dataclasses import dataclass, field
from datetime import UTC, datetime
from pathlib import Path
from time import perf_counter
from typing import Annotated, Any, Final
from uuid import UUID

import httpx
import structlog
import typer
import uvicorn

from thomas_ragx import bootstrap as bootstrap_module
from thomas_ragx.api.app import create_app
from thomas_ragx.db.migrate import migrate_down, migrate_up
from thomas_ragx.db.outbox import KNOWN_STREAMS
from thomas_ragx.db.pool import create_pool
from thomas_ragx.eval.compare import EXIT_GATE_ERROR, GateError, compare
from thomas_ragx.eval.fetch import FetchRefused, fetch_document
from thomas_ragx.eval.freeze import check_frozen, freeze, sample_table, write_text_atomic
from thomas_ragx.eval.golden import GoldenError, file_sha256, load_golden
from thomas_ragx.eval.golden_build import (
    CHARS_PER_TOKEN,
    FIGURE_PAGES_PER_DOC,
    FIGURE_QUOTA_KEY,
    PDF_SUFFIX,
    VERDICT_MAX_TOKENS,
    ChartRegionRule,
    DocText,
    GoldenInputError,
    LiteLlmCompleter,
    LlmGenerator,
    LlmVerifier,
    Scope,
    build_set,
    estimate_generation_usd,
    figure_candidates,
    load_doc_texts,
    load_figure_pages,
    next_id_number,
    parse_scope,
    plan_figure_pages,
    price_of,
    quota_for_doc,
    requires_vision,
    stratified_sample,
)
from thomas_ragx.eval.manifest import load_manifest, save_manifest, verify_manifest
from thomas_ragx.eval.measure_source import StackMeasureSource
from thomas_ragx.eval.measures import build_measures
from thomas_ragx.eval.publish import PublishError
from thomas_ragx.eval.publish import publish as publish_report
from thomas_ragx.eval.runner import EvalRunner
from thomas_ragx.eval.slices import THIN_SLICE_ITEMS
from thomas_ragx.kb import repository as kbs
from thomas_ragx.platform.config import Config, load_config
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.litellm_policy import apply_litellm_policy
from thomas_ragx.platform.logging import configure_logging
from thomas_ragx.platform.request_id import new_job_id
from thomas_ragx.platform.retry import retrying
from thomas_ragx.platform.timing import elapsed_ms
from thomas_ragx.platform.tracing import (
    apply_trace_content_policy,
    configure_tracing,
    install_global_tracer_provider,
    instrument_litellm,
)
from thomas_ragx.providers import usage_repository
from thomas_ragx.providers.usage_report import parse_since, render_json, render_text
from thomas_ragx.providers.usage_repository import ReportGroup
from thomas_ragx.registry.dev_seed import seed_dev_registry
from thomas_ragx.registry.factory import create_registry_service
from thomas_ragx.registry.model import ModelHandle
from thomas_ragx.resources import Resources, create_redis
from thomas_ragx.retrieval.factory import create_search_service
from thomas_ragx.worker.dlq import DeadLetterReplayer
from thomas_ragx.worker.metrics import configure_worker_metrics
from thomas_ragx.worker.run import run_worker

DEV_ENVIRONMENT: Final = "dev"
GATE_KEYS: Final = (
    "accepted",
    "exitCode",
    "reasons",
    "violations",
    "inconclusive",
    "skippedSlices",
    "droppedIds",
)
CANDIDATE_FILE: Final = "set.candidate.jsonl"
DROPPED_FILE: Final = "set.dropped.json"
MANIFEST_FILE: Final = "manifest.json"
FROZEN_SUFFIX: Final = ".frozen.json"
DROP_OWNER: Final = "owner"
VERIFIER_NOTE: Final = "verifierNote"
log = structlog.get_logger(__name__)

app = typer.Typer(no_args_is_help=True)
migrate_app = typer.Typer(no_args_is_help=True)
app.add_typer(migrate_app, name="migrate")
dlq_app = typer.Typer(no_args_is_help=True)
app.add_typer(dlq_app, name="dlq")
eval_app = typer.Typer(no_args_is_help=True)
app.add_typer(eval_app, name="eval")
golden_app = typer.Typer(no_args_is_help=True)
eval_app.add_typer(golden_app, name="golden")
usage_app = typer.Typer(no_args_is_help=True)
app.add_typer(usage_app, name="usage")


@migrate_app.command("up")
def migrate_up_command() -> None:
    apply_litellm_policy(os.environ)
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    migrate_up(config.database_url.get_secret_value())


@migrate_app.command("down")
def migrate_down_command(steps: int = typer.Option(1, min=1)) -> None:
    apply_litellm_policy(os.environ)
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    migrate_down(config.database_url.get_secret_value(), steps)


@app.command()
def serve() -> None:
    apply_litellm_policy(os.environ)
    config = load_config()
    apply_trace_content_policy(config, os.environ)
    api = create_app(config)
    install_global_tracer_provider(api.state.tracer_provider)
    instrument_litellm(api.state.tracer_provider)
    try:
        uvicorn.run(
            api,
            host=config.http_host,
            port=config.http_port,
            timeout_keep_alive=config.http_keep_alive_seconds,
            log_config=None,
        )
    finally:
        api.state.tracer_provider.shutdown()


@app.command()
def bootstrap() -> None:
    apply_litellm_policy(os.environ)
    config = load_config()
    apply_trace_content_policy(config, os.environ)
    configure_logging(config.log_level, config.service_name, config.environment)
    bootstrap_module.run(config)


async def _run_worker_process(config: Config) -> None:
    resources = Resources.from_config(config)
    provider = configure_tracing(config)
    install_global_tracer_provider(provider)
    instrument_litellm(provider)
    stop = asyncio.Event()
    loop = asyncio.get_running_loop()
    for signum in (signal.SIGTERM, signal.SIGINT):
        # Windows has no add_signal_handler; Ctrl+C still raises KeyboardInterrupt there.
        with contextlib.suppress(NotImplementedError):
            loop.add_signal_handler(signum, stop.set)
    await resources.open()
    try:
        await run_worker(config, resources, provider.get_tracer(__name__), stop)
    finally:
        await resources.close()
        provider.shutdown()


@app.command()
def worker() -> None:
    apply_litellm_policy(os.environ)
    config = load_config()
    apply_trace_content_policy(config, os.environ)
    configure_logging(config.log_level, config.service_name, config.environment)
    asyncio.run(_run_worker_process(config))


async def _seed_dev(config: Config) -> None:
    resources = Resources.from_config(config)
    await resources.open()
    try:
        # No inbound request here, so the work gets its own id like the other CLI commands.
        with structlog.contextvars.bound_contextvars(request_id=new_job_id()):
            model = await seed_dev_registry(create_registry_service(config, resources.pool))
            log.info("dev registry seeded", model=model.name, dims=model.embedding_dims)
    finally:
        await resources.close()


@app.command("seed-dev")
def seed_dev() -> None:
    """Offline embedding model + role so a dev stack can provision orgs; refused outside RAG_ENV=dev."""
    apply_litellm_policy(os.environ)
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    if config.environment != DEV_ENVIRONMENT:
        log.error("seed-dev refused outside dev", environment=config.environment)
        raise typer.Exit(code=1)
    asyncio.run(_seed_dev(config))


async def _usage_report(
    config: Config, since: datetime, until: datetime | None, org: str | None
) -> list[ReportGroup]:
    # Read-only and database-only: no Redis, storage or provider is touched.
    pool = create_pool(
        config.database_url.get_secret_value(), config.database_pool_min_size, config.database_pool_max_size
    )
    await pool.open(wait=True, timeout=config.database_connect_timeout_seconds)
    try:
        async with pool.connection() as conn:
            return await usage_repository.report(conn, since=since, until=until, org_id=org)
    finally:
        await pool.close()


@usage_app.command("report")
def usage_report_command(
    since: Annotated[str, typer.Option("--since", help="Duration (1h, 7d) or ISO date; required.")],
    until: Annotated[str | None, typer.Option("--until", help="Exclusive end: ISO date/datetime.")] = None,
    org: Annotated[str | None, typer.Option("--org", help="Only this org id (default: every org).")] = None,
    as_json: Annotated[bool, typer.Option("--json", help="Machine-readable output.")] = False,
) -> None:
    """Provider spend from the usage ledger; unknown-cost rows are always counted beside every cost."""
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    now = datetime.now(UTC)
    try:
        start = parse_since(since, now)
        end = parse_since(until, now) if until is not None else None
    except ValueError as exc:
        raise typer.BadParameter(str(exc)) from None
    with structlog.contextvars.bound_contextvars(request_id=new_job_id()):
        groups = asyncio.run(_usage_report(config, start, end, org))
    typer.echo(
        render_json(groups, start, end, org)
        if as_json
        else render_text(groups, since=start, until=end, org=org)
    )


async def _replay(config: Config, stream: str, entry_ids: list[str] | None) -> None:
    redis = create_redis(config)
    try:
        with structlog.contextvars.bound_contextvars(request_id=new_job_id()):
            try:
                replayed = await DeadLetterReplayer(redis).replay(stream, entry_ids)
            except AppError as exc:
                log.warning("dlq replay failed", stream=stream, code=exc.code.value)
                raise typer.Exit(code=1) from None
            log.info("dlq replay finished", stream=stream, count=replayed)
    finally:
        await redis.aclose()


@dlq_app.command("replay")
def dlq_replay(
    stream: str,
    entry_id: Annotated[
        list[str] | None, typer.Option("--entry-id", help="Replay only these DLQ entry ids")
    ] = None,
    replay_all: Annotated[bool, typer.Option("--all", help="Replay every entry of the stream's DLQ")] = False,
) -> None:
    """Move dead letters back to their stream; run it inside the worker container."""
    apply_litellm_policy(os.environ)
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    if stream not in KNOWN_STREAMS or (not entry_id and not replay_all):
        log.error("dlq replay needs a known stream and --entry-id or --all", stream=stream)
        raise typer.Exit(code=1)
    asyncio.run(_replay(config, stream, entry_id or None))


def phoenix_http_client(config: Config) -> httpx.AsyncClient:
    headers = {}
    if config.phoenix_api_key is not None:
        headers["Authorization"] = f"Bearer {config.phoenix_api_key.get_secret_value()}"
    return httpx.AsyncClient(
        base_url=config.eval_phoenix_url, headers=headers, timeout=config.eval_fetch_timeout_seconds
    )


async def _eval(
    config: Config, golden: Path, org_id: str, kb_id: UUID, *, measures: bool = False
) -> dict[str, Any]:
    resources = Resources.from_config(config)
    provider = configure_tracing(config)
    install_global_tracer_provider(provider)
    instrument_litellm(provider)
    metrics_provider, metrics = configure_worker_metrics(config)
    try:
        await resources.open()
        async with resources.pool.connection() as conn:
            kb = await kbs.get_kb(conn, org_id, kb_id)
        if kb is None:
            raise AppError(ErrorCode.KB_NOT_FOUND)
        registry = create_registry_service(config, resources.pool)
        search = create_search_service(config, resources, registry, provider.get_tracer(__name__), metrics)
        report = (await EvalRunner(resources.pool, search).run(org_id, kb, load_golden(golden))).to_json()
        if measures:
            async with phoenix_http_client(config) as phoenix:
                source = StackMeasureSource(
                    resources.pool, resources.qdrant, phoenix, org_id=org_id, project=config.phoenix_project
                )
                report["measures"] = await build_measures(source, kb_id)
        return report
    finally:
        await resources.close()
        provider.shutdown()
        metrics_provider.shutdown()


def _require_frozen(golden: Path, manifest: Path | None, frozen: Path | None, started: float) -> None:
    """Every eval over a golden set scores the frozen one (index R15); a changed file is never scored."""
    try:
        check_frozen(
            golden,
            manifest or golden.with_name(MANIFEST_FILE),
            frozen or golden.with_name(f"{golden.stem}{FROZEN_SUFFIX}"),
        )
    except (GoldenError, OSError) as exc:
        problem = str(exc) if isinstance(exc, GoldenError) else type(exc).__name__
        log.error("eval failed", problem=problem, duration_ms=elapsed_ms(started))  # noqa: TRY400
        raise typer.Exit(code=1) from None


@eval_app.command("run")
def eval_run(
    golden: Annotated[Path, typer.Option("--set", exists=True, dir_okay=False, help="Golden set JSONL")],
    org: Annotated[str, typer.Option("--org")],
    kb: Annotated[str, typer.Option("--kb")],
    out: Annotated[Path | None, typer.Option("--out", help="Write the JSON report here")] = None,
    manifest: Annotated[
        Path | None, typer.Option("--manifest", help="Default: manifest.json beside --set")
    ] = None,
    frozen: Annotated[
        Path | None, typer.Option("--frozen", help="Default: <set>.frozen.json beside --set")
    ] = None,
    allow_unfrozen: Annotated[
        bool, typer.Option("--allow-unfrozen", help="Skip the freeze check (synthetic CI sets only)")
    ] = False,
    label: Annotated[str, typer.Option("--label", help="Name of the run, e.g. m6-6.2-1-after")] = "",
    measures: Annotated[
        bool, typer.Option("--measures", help="Add the parse cost, ingest time and vector size of the KB")
    ] = False,
) -> None:
    """Score retrieval of a golden set against a live KB; run it inside the worker container."""
    apply_litellm_policy(os.environ)
    config = load_config()
    apply_trace_content_policy(config, os.environ)
    configure_logging(config.log_level, config.service_name, config.environment)
    started = perf_counter()
    # Bound here so the context is copied into asyncio.run and covers the completion line too (rule 6).
    with structlog.contextvars.bound_contextvars(request_id=new_job_id(), org_id=org):
        if not allow_unfrozen:
            _require_frozen(golden, manifest, frozen, started)
        try:
            report = asyncio.run(_eval(config, golden, org, UUID(kb), measures=measures))
            report.update({"label": label, "setSha256": file_sha256(golden)})
        except AppError as exc:
            # log.exception would attach the traceback; the code alone is the boundary record (rule 4).
            log.error("eval failed", error_code=exc.code.value, duration_ms=elapsed_ms(started))  # noqa: TRY400
            raise typer.Exit(code=1) from None
        except Exception as exc:
            # A malformed --kb or a down dependency: the type is the record, never the text.
            log.error("eval failed", error_type=type(exc).__name__, duration_ms=elapsed_ms(started))  # noqa: TRY400
            raise typer.Exit(code=1) from None
        if out is not None:
            out.write_text(json.dumps(report, ensure_ascii=False, indent=1), encoding="utf-8")
        log.info(
            "eval finished",
            scored=report["counts"]["scored"],
            recall_at_5=report["metrics"]["recall@5"]["value"],
            mrr=report["metrics"]["mrr"]["value"],
            thin_slices=_thin_slices(report),
            duration_ms=elapsed_ms(started),
        )


def _thin_slices(report: dict[str, Any]) -> list[str]:
    """Slices with too few scored items to read a number from (the gate has its own minimum)."""
    return sorted(
        name
        for name, metrics in report.get("slices", {}).items()
        if all(metric["n"] < THIN_SLICE_ITEMS for metric in metrics.values())
    )


def golden_http_client(timeout_seconds: float, user_agent: str) -> httpx.AsyncClient:
    return httpx.AsyncClient(timeout=timeout_seconds, headers={"User-Agent": user_agent})


async def _golden_fetch(
    manifest_path: Path, out: Path, max_bytes: int, timeout_seconds: float, user_agent: str
) -> list[str]:
    """Fetch every document not yet stored; saves the pins of the good ones even when others fail."""
    manifest = load_manifest(manifest_path)
    out.mkdir(parents=True, exist_ok=True)
    failures: list[str] = []
    updated = []
    async with golden_http_client(timeout_seconds, user_agent) as client:
        for doc in manifest:
            if doc.sha256 is not None and not verify_manifest([doc], out):
                updated.append(doc)
                continue
            try:
                updated.append(await fetch_document(client, doc, out, max_bytes=max_bytes))
            except FetchRefused as exc:
                failures.append(str(exc))
                updated.append(doc)
    save_manifest(manifest_path, updated)
    return failures


@golden_app.command("fetch")
def golden_fetch(
    manifest: Annotated[Path, typer.Option("--manifest", exists=True, dir_okay=False)],
    out: Annotated[Path, typer.Option("--out", help="Directory for <sha256>.<ext> binaries")],
) -> None:
    """Download the manifest's documents (https only, size capped, no redirects) and pin their hashes."""
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    started = perf_counter()
    with structlog.contextvars.bound_contextvars(request_id=new_job_id()):
        try:
            problems = asyncio.run(
                _golden_fetch(
                    manifest,
                    out,
                    config.eval_fetch_max_bytes,
                    config.eval_fetch_timeout_seconds,
                    config.eval_fetch_user_agent,
                )
            )
        except Exception as exc:
            log.error("eval failed", error_type=type(exc).__name__, duration_ms=elapsed_ms(started))  # noqa: TRY400
            raise typer.Exit(code=1) from None
        if problems:
            log.error("eval failed", problems=problems, duration_ms=elapsed_ms(started))
            raise typer.Exit(code=1)
        log.info("golden fetch finished", duration_ms=elapsed_ms(started))


@golden_app.command("verify")
def golden_verify(
    manifest: Annotated[Path, typer.Option("--manifest", exists=True, dir_okay=False)],
    sources: Annotated[Path, typer.Option("--sources", file_okay=False)],
) -> None:
    """Check every stored document against its pinned sha256; exits 1 listing the problems."""
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    started = perf_counter()
    with structlog.contextvars.bound_contextvars(request_id=new_job_id()):
        try:
            problems = verify_manifest(load_manifest(manifest), sources)
        except Exception as exc:
            log.error("eval failed", error_type=type(exc).__name__, duration_ms=elapsed_ms(started))  # noqa: TRY400
            raise typer.Exit(code=1) from None
        if problems:
            log.error("eval failed", problems=problems, duration_ms=elapsed_ms(started))
            raise typer.Exit(code=1)
        log.info("golden verify finished", duration_ms=elapsed_ms(started))


class GoldenRefused(Exception):  # noqa: N818 - a refusal the owner reads, not a failure
    """A golden command stops before spending or writing; the message carries no document text."""


@contextlib.contextmanager
def _golden_boundary(command: str) -> Iterator[None]:
    """One request id, one completion or failure line with `duration_ms` per golden command (rule 6)."""
    started = perf_counter()
    with structlog.contextvars.bound_contextvars(request_id=new_job_id()):
        try:
            yield
        except typer.Exit:
            raise
        except (GoldenRefused, GoldenError, GoldenInputError) as exc:
            log.error("eval failed", problem=str(exc), duration_ms=elapsed_ms(started))  # noqa: TRY400
            raise typer.Exit(code=1) from None
        except Exception as exc:
            log.error("eval failed", error_type=type(exc).__name__, duration_ms=elapsed_ms(started))  # noqa: TRY400
            raise typer.Exit(code=1) from None
        log.info(f"golden {command} finished", duration_ms=elapsed_ms(started))


def _model_id(option: str, value: str) -> UUID:
    try:
        return UUID(value)
    except ValueError:
        raise GoldenRefused(f"{option} must be a models.id (UUID)") from None


async def golden_model_handles(config: Config, model_ids: Sequence[UUID]) -> dict[UUID, ModelHandle]:
    resources = Resources.from_config(config)
    try:
        await resources.open()
        registry = create_registry_service(config, resources.pool)
        return {model_id: await registry.model_handle(model_id) for model_id in model_ids}
    finally:
        await resources.close()


def _golden_models(generator: str, verifier: str, figure: str | None) -> tuple[UUID, UUID, UUID | None]:
    generator_id = _model_id("--generator-model", generator)
    verifier_id = _model_id("--verifier-model", verifier)
    figure_id = _model_id("--figure-generator-model", figure) if figure else None
    if generator_id == verifier_id:
        raise GoldenRefused("--generator-model and --verifier-model must differ")
    if figure_id == verifier_id:
        raise GoldenRefused("--figure-generator-model and --verifier-model must differ")
    return generator_id, verifier_id, figure_id


@dataclass(frozen=True)
class GenerateOptions:
    """The optional narrowing of `golden generate`; the defaults are the original whole-corpus run."""

    scope: Scope = field(default_factory=Scope)
    figure_pages: Path | None = None
    figure_questions_per_page: int | None = None
    after_set: Path | None = None


def _figure_plan(
    config: Config, options: GenerateOptions, all_docs: Sequence[DocText], docs: Sequence[DocText]
) -> dict[str, tuple[int, ...]]:
    """Operator pages when given (documents outside the file get none), else the flagged-pages heuristic."""
    if not options.scope.figure:
        return {}
    if options.figure_pages is not None:
        planned = load_figure_pages(options.figure_pages, all_docs)
        admitted = {doc.file for doc in docs}
        return {file: pages for file, pages in planned.items() if file in admitted}
    return plan_figure_pages(
        docs,
        min_area_ratio=config.eval_figure_min_area_ratio,
        per_doc=FIGURE_PAGES_PER_DOC,
        target=config.eval_figure_items_target,
    )


def _chart_rule(config: Config) -> ChartRegionRule:
    return ChartRegionRule(
        config.eval_figure_min_area_ratio,
        config.eval_figure_cluster_tolerance,
        config.eval_figure_region_padding,
    )


async def _golden_generate(
    config: Config,
    manifest: Path,
    sources: Path,
    out_dir: Path,
    models: tuple[UUID, UUID, UUID | None],
    options: GenerateOptions | None = None,
) -> None:
    options = options or GenerateOptions()
    generator_id, verifier_id, figure_id = models
    scope = options.scope
    if figure_id is None and (options.figure_pages is not None or (scope.figure and not scope.text)):
        raise GoldenRefused("figure generation needs --figure-generator-model")
    per_page = options.figure_questions_per_page or config.eval_figure_questions_per_page
    start = next_id_number(options.after_set) if options.after_set is not None else 0
    all_docs, skipped = load_doc_texts(load_manifest(manifest), sources)
    if skipped:
        log.warning("golden documents skipped", skipped=skipped)
    docs = [doc for doc in all_docs if scope.admits(doc)]
    if not docs:
        raise GoldenRefused("no document could be parsed locally for this selection")
    wanted = tuple(dict.fromkeys(model for model in models if model is not None))
    handles = await golden_model_handles(config, wanted)
    generator, verifier = handles[generator_id], handles[verifier_id]
    figure = handles[figure_id] if figure_id is not None else None
    if figure is not None and not requires_vision(figure):
        raise GoldenRefused("--figure-generator-model needs the vision capability")
    plan = _figure_plan(config, options, all_docs, docs) if figure is not None else {}
    text_docs = docs if scope.text else []
    built_docs = docs if scope.text else [doc for doc in docs if doc.file in plan]
    if not built_docs:
        raise GoldenRefused("nothing to generate: no planned figure page in the selected documents")
    try:
        estimate = estimate_generation_usd(
            text_docs,
            in_tokens_per_doc=config.eval_generation_input_tokens_per_doc,
            out_tokens_per_doc=config.eval_generation_output_tokens_per_doc,
            generator_price=price_of(generator),
            verifier_price=price_of(verifier),
            figure_docs=len(plan),
            figure_price=price_of(figure) if figure is not None else None,
            verifier_calls_per_doc=config.eval_items_per_doc,
            figure_items=sum(len(pages) for pages in plan.values()) * per_page,
        )
    except ValueError as exc:
        raise GoldenRefused(str(exc)) from None
    log.info(
        "golden generation estimate",
        estimate_usd=estimate,
        max_setup_usd=config.eval_max_setup_usd,
        documents=len(text_docs),
        figure_documents=len(plan),
    )
    if estimate > config.eval_max_setup_usd:
        raise GoldenRefused(
            f"estimate {estimate:.2f} USD exceeds eval_max_setup_usd {config.eval_max_setup_usd:.2f} USD; "
            "nothing was spent"
        )

    def completer(handle: ModelHandle, max_tokens: int) -> LiteLlmCompleter:
        return LiteLlmCompleter(handle, max_tokens=max_tokens, retrying_factory=lambda: retrying(config))

    max_chars = config.eval_generation_input_tokens_per_doc * CHARS_PER_TOKEN
    output_tokens = config.eval_generation_output_tokens_per_doc
    text_quota = quota_for_doc(config.eval_items_per_doc) if scope.text else {}
    built = await build_set(
        docs=built_docs,
        start_number=start,
        generator=LlmGenerator(
            completer(generator, output_tokens),
            figure_llm=completer(figure, output_tokens) if figure is not None else None,
            figure_pages=plan,
            figure_questions_per_page=per_page,
            zoom=config.eval_figure_render_zoom,
            max_input_chars=max_chars,
        ),
        verifier=LlmVerifier(
            completer(verifier, VERDICT_MAX_TOKENS),
            zoom=config.eval_figure_render_zoom,
            max_input_chars=max_chars,
        ),
        quota={**text_quota, FIGURE_QUOTA_KEY: 1} if plan else text_quota,
        chart_rule=_chart_rule(config),
    )
    out_dir.mkdir(parents=True, exist_ok=True)
    lines = "".join(json.dumps(item, ensure_ascii=False) + "\n" for item in built.items)
    write_text_atomic(out_dir / CANDIDATE_FILE, lines)
    write_text_atomic(out_dir / DROPPED_FILE, json.dumps(built.dropped, ensure_ascii=False, indent=1) + "\n")
    log.info(
        "golden candidates written",
        kept=len(built.items),
        dropped=len(built.dropped),
        dropped_by_reason=built.drop_counts(),
    )


@golden_app.command("generate")
def golden_generate(
    manifest: Annotated[Path, typer.Option("--manifest", exists=True, dir_okay=False)],
    sources: Annotated[Path, typer.Option("--sources", file_okay=False)],
    out_dir: Annotated[
        Path, typer.Option("--out-dir", help="Receives set.candidate.jsonl and set.dropped.json")
    ],
    generator_model: Annotated[
        str, typer.Option("--generator-model", help="models.id writing the questions")
    ],
    verifier_model: Annotated[
        str, typer.Option("--verifier-model", help="models.id checking them; must differ")
    ],
    figure_generator_model: Annotated[
        str | None, typer.Option("--figure-generator-model", help="Vision models.id for figure items")
    ] = None,
    figure_pages_file: Annotated[
        Path | None,
        typer.Option(
            "--figure-pages",
            exists=True,
            dir_okay=False,
            help='JSON {"<manifest file>": [pages]}: figure items only from these 1-based PDF pages',
        ),
    ] = None,
    figure_questions_per_page: Annotated[
        int | None,
        typer.Option("--figure-questions-per-page", min=1, help="Overrides eval_figure_questions_per_page"),
    ] = None,
    only: Annotated[
        list[str] | None,
        typer.Option("--only", help="figure | text | lang:vi | lang:en (repeatable); needs --after-set"),
    ] = None,
    after_set: Annotated[
        Path | None,
        typer.Option(
            "--after-set",
            exists=True,
            dir_okay=False,
            help="Existing set.jsonl: new ids continue after its g-N",
        ),
    ] = None,
) -> None:
    """Generate and verify candidate items from the fetched documents; refuses above eval_max_setup_usd."""
    apply_litellm_policy(os.environ)
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    with _golden_boundary("generate"):
        models = _golden_models(generator_model, verifier_model, figure_generator_model)
        if only and after_set is None:
            raise GoldenRefused("--only needs --after-set so new ids cannot collide with the existing set")
        options = GenerateOptions(
            parse_scope(only or []), figure_pages_file, figure_questions_per_page, after_set
        )
        asyncio.run(_golden_generate(config, manifest, sources, out_dir, models, options))


@golden_app.command("figure-candidates")
def golden_figure_candidates(
    manifest: Annotated[Path, typer.Option("--manifest", exists=True, dir_okay=False)],
    sources: Annotated[Path, typer.Option("--sources", file_okay=False)],
    file: Annotated[
        list[str] | None, typer.Option("--file", help="Manifest file to list (repeatable); default every PDF")
    ] = None,
) -> None:
    """Print one JSON line per chart-sized PDF page with its text-layer number count (no model call)."""
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    with _golden_boundary("figure-candidates"):
        manifest_docs = load_manifest(manifest)
        wanted = set(file or [])
        available = {doc.file for doc in manifest_docs if Path(doc.file).suffix.lower() == PDF_SUFFIX}
        if unknown := wanted - available:
            raise GoldenRefused(f"--file {sorted(unknown)} is not a PDF in the manifest")
        selected = [
            doc for doc in manifest_docs if doc.file in wanted or (not wanted and doc.file in available)
        ]
        docs, skipped = load_doc_texts(selected, sources)
        if wanted and skipped:
            raise GoldenRefused(f"--file could not be parsed: {sorted(skipped)}")
        for doc in docs:
            for candidate in figure_candidates(
                doc, min_area_ratio=config.eval_figure_min_area_ratio, chart_rule=_chart_rule(config)
            ):
                typer.echo(
                    json.dumps(
                        {
                            "file": doc.file,
                            "page": candidate.page,
                            "chartAreaRatio": round(candidate.chart_area_ratio, 2),
                            "numericTokens": candidate.numeric_tokens,
                            "outsideChartTokens": candidate.outside_chart_tokens,
                        },
                        ensure_ascii=False,
                    )
                )


@golden_app.command("filter")
def golden_filter(
    candidate: Annotated[Path, typer.Option("--candidate", exists=True, dir_okay=False)],
    dropped: Annotated[Path, typer.Option("--dropped", help="set.dropped.json; rejected ids are added")],
    out: Annotated[Path, typer.Option("--out", help="The set that eval commands and freeze read")],
    reject: Annotated[list[str] | None, typer.Option("--reject", help="Item id the owner rejected")] = None,
) -> None:
    """Write set.jsonl from the candidates minus the owner's rejections, validated by the loader."""
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    with _golden_boundary("filter"):
        rejected = set(reject or [])
        lines = [line for line in candidate.read_text(encoding="utf-8").splitlines() if line.strip()]
        ids = {json.loads(line)["id"] for line in lines}
        if unknown := sorted(rejected - ids):
            raise GoldenRefused(f"--reject ids not in the candidates: {unknown}")
        kept = [line for line in lines if json.loads(line)["id"] not in rejected]
        staged = out.with_name(f".{out.name}.staged")
        try:
            staged.write_text("".join(f"{line}\n" for line in kept), encoding="utf-8", newline="\n")
            load_golden(staged)  # a loader error stops here, before set.jsonl is touched
            staged.replace(out)
        finally:
            staged.unlink(missing_ok=True)
        previous = json.loads(dropped.read_text(encoding="utf-8")) if dropped.exists() else {}
        previous.update({item_id: DROP_OWNER for item_id in sorted(rejected)})
        write_text_atomic(dropped, json.dumps(previous, ensure_ascii=False, indent=1) + "\n")
        log.info("golden set written", items=len(kept), rejected=len(rejected))


@golden_app.command("sample")
def golden_sample(
    set_path: Annotated[Path, typer.Option("--set", exists=True, dir_okay=False)],
    out: Annotated[Path, typer.Option("--out", help="Markdown table for the owner review")],
    n: Annotated[int, typer.Option("--n", min=1)] = 24,
    seed: Annotated[int, typer.Option("--seed")] = 7,
) -> None:
    """Stratified sample (every category, at least two figure items) as a Markdown table."""
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    with _golden_boundary("sample"):
        items = load_golden(set_path)
        rows = (
            json.loads(line) for line in set_path.read_text(encoding="utf-8").splitlines() if line.strip()
        )
        notes = {row["id"]: row[VERIFIER_NOTE] for row in rows if VERIFIER_NOTE in row}
        sample = stratified_sample(items, n, seed)
        title = f"# Golden set sample (n={len(sample)}, seed={seed})"
        write_text_atomic(out, f"{title}\n\n{sample_table(sample, notes)}\n")
        log.info("golden sample written", items=len(sample))


@golden_app.command("freeze")
def golden_freeze(
    set_path: Annotated[Path, typer.Option("--set", exists=True, dir_okay=False)],
    manifest: Annotated[Path, typer.Option("--manifest", exists=True, dir_okay=False)],
    out: Annotated[Path | None, typer.Option("--out", help="Default: <set>.frozen.json beside --set")] = None,
    owner_reviewed: Annotated[
        bool, typer.Option("--owner-reviewed", help="The owner reviewed the sample; the freeze happens once")
    ] = False,
) -> None:
    """Pin the set and manifest hashes for all of M6; refuses without the owner's review."""
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    with _golden_boundary("freeze"):
        freeze(
            set_path,
            manifest,
            out or set_path.with_name(f"{set_path.stem}{FROZEN_SUFFIX}"),
            now=lambda: datetime.now(UTC).isoformat(timespec="seconds"),
            owner_reviewed=owner_reviewed,
        )


@eval_app.command("compare")
def eval_compare(
    before: Annotated[Path, typer.Option("--before", exists=True, dir_okay=False)],
    after: Annotated[Path, typer.Option("--after", exists=True, dir_okay=False)],
    gate: Annotated[
        bool, typer.Option("--gate", help="Print the verdict without the per-metric tables")
    ] = False,
    out: Annotated[Path | None, typer.Option("--out", help="Write the gate JSON here")] = None,
    zero_drop: Annotated[
        list[str] | None, typer.Option("--zero-drop", help="NAME or NAME@SLICE that may not drop at all")
    ] = None,
    improve: Annotated[
        list[str] | None,
        typer.Option("--improve", help="NAME or METRIC@SLICE that must improve (repeatable)"),
    ] = None,
    guard: Annotated[bool, typer.Option("--guard", help="Regression guard: no improvement required")] = False,
    min_slice_items: Annotated[
        int | None, typer.Option("--min-slice-items", min=1, help="Default: eval_min_slice_items")
    ] = None,
) -> None:
    """Compare two reports of one frozen set; exit 0 accepted, 1 rejected, 2 inconclusive, 3 gate error."""
    config = load_config()
    try:
        result = compare(
            json.loads(before.read_text(encoding="utf-8")),
            json.loads(after.read_text(encoding="utf-8")),
            samples=config.eval_bootstrap_samples,
            seed=config.eval_bootstrap_seed,
            zero_drop=zero_drop or (),
            improve=improve or (),
            guard=guard,
            min_slice_items=min_slice_items or config.eval_min_slice_items,
            max_dropped_share=config.eval_max_dropped_share,
        )
    except (GateError, KeyError, TypeError, ValueError) as exc:
        message = str(exc) if isinstance(exc, GateError) else f"malformed report: {type(exc).__name__}"
        typer.echo(json.dumps({"error": message}, ensure_ascii=False))
        raise typer.Exit(code=EXIT_GATE_ERROR) from None
    body = result.to_json()
    if out is not None:
        write_text_atomic(out, json.dumps(body, ensure_ascii=False, indent=1))
    verdict = {key: body[key] for key in GATE_KEYS} if gate else body
    typer.echo(json.dumps(verdict, ensure_ascii=False))
    raise typer.Exit(code=result.exit_code)


async def _publish(
    report: dict[str, Any], golden: Path, phoenix_url: str | None, include_content: bool
) -> str:
    config = load_config()
    if phoenix_url is not None:
        config = config.model_copy(update={"eval_phoenix_url": phoenix_url})
    async with phoenix_http_client(config) as client:
        return await publish_report(
            report,
            load_golden(golden),
            phoenix_url=config.eval_phoenix_url,
            client=client,
            include_content=include_content,
        )


@eval_app.command("publish")
def eval_publish(
    report: Annotated[Path, typer.Option("--report", exists=True, dir_okay=False)],
    golden: Annotated[Path, typer.Option("--set", exists=True, dir_okay=False)],
    phoenix_url: Annotated[
        str | None, typer.Option("--phoenix-url", help="Default: eval_phoenix_url")
    ] = None,
    include_content: Annotated[
        bool, typer.Option("--include-content", help="Create the dataset with questions and answers (once)")
    ] = False,
) -> None:
    """Link an experiment of the report to the set's Phoenix dataset (ids and scores only by default)."""
    config = load_config()
    configure_logging(config.log_level, config.service_name, config.environment)
    started = perf_counter()
    with structlog.contextvars.bound_contextvars(request_id=new_job_id()):
        try:
            experiment_id = asyncio.run(
                _publish(json.loads(report.read_text(encoding="utf-8")), golden, phoenix_url, include_content)
            )
        except (PublishError, GoldenError) as exc:
            log.error("eval publish failed", problem=str(exc), duration_ms=elapsed_ms(started))  # noqa: TRY400
            raise typer.Exit(code=1) from None
        log.info("eval published", experiment_id=experiment_id, duration_ms=elapsed_ms(started))
