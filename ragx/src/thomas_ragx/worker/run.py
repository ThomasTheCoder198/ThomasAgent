import asyncio
import contextlib
import os
import socket
from collections.abc import Mapping
from datetime import timedelta
from functools import partial
from pathlib import Path
from typing import Any

import structlog
from opentelemetry.trace import Tracer

from thomas_ragx.attachments.factory import create_attachment_service
from thomas_ragx.attachments.model import FIELD_ATTACHMENT_ID
from thomas_ragx.db.outbox import (
    STREAM_ATTACHMENT_REQUESTED,
    STREAM_INGEST_REQUESTED,
    STREAM_KB_PURGE_REQUESTED,
)
from thomas_ragx.ingest.indexing import create_indexing
from thomas_ragx.ingest.job import FIELD_FILE_ID, FIELD_KB_ID
from thomas_ragx.ingest.pipeline import IngestPipeline
from thomas_ragx.parsing.datalab import create_converter
from thomas_ragx.parsing.pdf_router import route_pdf
from thomas_ragx.parsing.registry import local_registry
from thomas_ragx.parsing.service import ParseService
from thomas_ragx.platform.config import Config
from thomas_ragx.platform.retry import backoff_seconds
from thomas_ragx.platform.tracing import ATTR_ORG_ID, ATTR_REQUEST_ID
from thomas_ragx.providers.usage_scope import (
    FLOW_ATTACHMENT_INDEX,
    FLOW_INGEST,
    PostgresUsageStore,
    UsageLedger,
    UsageScope,
)
from thomas_ragx.registry.factory import create_registry_service
from thomas_ragx.resources import Resources
from thomas_ragx.worker.consumer import Handler, StreamConsumer, StreamMessage
from thomas_ragx.worker.handlers import DeletedOrgGuard, IngestDeadLetter, IngestHandler, PurgeHandler
from thomas_ragx.worker.metrics import WorkerMetrics, configure_worker_metrics
from thomas_ragx.worker.plan import consumer_plan
from thomas_ragx.worker.recovery import IngestRecovery
from thomas_ragx.worker.relay import OutboxRelay
from thomas_ragx.worker.sweeper import Sweeper

# Streams whose handlers call providers; purge deletes data and spends nothing, so it opens no scope.
USAGE_FLOWS = {
    STREAM_ATTACHMENT_REQUESTED: FLOW_ATTACHMENT_INDEX,
    STREAM_INGEST_REQUESTED: FLOW_INGEST,
}
SPAN_NAMES = {
    STREAM_ATTACHMENT_REQUESTED: "rag.attachment.extract",
    STREAM_INGEST_REQUESTED: "rag.ingest.run",
    STREAM_KB_PURGE_REQUESTED: "rag.kb.purge",
}
log = structlog.get_logger(__name__)


def _usage_scope(usage: UsageLedger, stream: str, message: StreamMessage) -> UsageScope:
    # Attribution comes from the queue message (written by ragx's own outbox), never from a request body.
    payload = message.payload
    return usage.scope(
        org_id=message.org_id,
        flow=USAGE_FLOWS[stream],
        request_id=message.request_id,
        kb_id=_payload_text(payload, FIELD_KB_ID),
        # An attachment is its own file: its id fills the same column an ingested file's id does.
        file_id=_payload_text(payload, FIELD_FILE_ID) or _payload_text(payload, FIELD_ATTACHMENT_ID),
    )


def _payload_text(payload: Mapping[str, Any], key: str) -> str | None:
    value = payload.get(key)
    return None if value is None else str(value)


def _traced(tracer: Tracer, stream: str, handler: Handler, usage: UsageLedger) -> Handler:
    async def run(message: StreamMessage) -> None:
        attributes = {ATTR_REQUEST_ID: message.request_id, ATTR_ORG_ID: message.org_id}
        if stream == STREAM_INGEST_REQUESTED:
            attributes.update(
                {
                    key: str(message.payload[key])
                    for key in (FIELD_KB_ID, FIELD_FILE_ID)
                    if key in message.payload
                }
            )
        with tracer.start_as_current_span(
            SPAN_NAMES[stream],
            record_exception=False,
            set_status_on_exception=False,
            attributes=attributes,
        ):
            if stream not in USAGE_FLOWS:
                await handler(message)
                return
            # The scope flushes in its own `finally`, so a job that fails after spending still records the
            # spend, and the handler's exception still propagates to retry and the dead-letter queue.
            async with _usage_scope(usage, stream, message):
                await handler(message)

    return run


async def heartbeat(path: Path, interval_seconds: float, stop: asyncio.Event) -> None:
    """Separate from polling: one long ingest job must not make the container look dead."""
    while not stop.is_set():
        path.touch()
        with contextlib.suppress(TimeoutError):
            await asyncio.wait_for(stop.wait(), interval_seconds)


async def _consume(consumer: StreamConsumer, handler: Handler, stop: asyncio.Event, pause: float) -> None:
    while not stop.is_set():
        try:
            await consumer.poll_once(handler)
        except Exception as exc:  # Redis outage: log once per poll and back off
            log.error("stream poll failed", stream=consumer.stream, error_type=type(exc).__name__)  # noqa: TRY400
            await asyncio.sleep(pause)


async def run_worker(config: Config, resources: Resources, tracer: Tracer, stop: asyncio.Event) -> None:
    metric_provider, metrics = configure_worker_metrics(config)
    try:
        await _run_worker(config, resources, tracer, stop, metrics)
    finally:
        metric_provider.shutdown()


async def _run_worker(
    config: Config, resources: Resources, tracer: Tracer, stop: asyncio.Event, metrics: WorkerMetrics
) -> None:
    parser = ParseService(
        local_registry(),
        create_converter(config),
        mode=config.datalab_mode,
        retry_mode=config.datalab_retry_mode,
        local_first_extensions=config.local_first_extensions,
        min_quality=config.datalab_min_quality,
        tracer=tracer,
        pdf_route=(
            partial(
                route_pdf,
                min_chars_per_page=config.pdf_local_min_chars_per_page,
                min_text_page_ratio=config.pdf_local_min_text_page_ratio,
                tables_to_datalab=config.pdf_local_tables_to_datalab,
            )
            if config.pdf_local_first_enabled
            else None
        ),
    )
    registry = create_registry_service(config, resources.pool)
    indexing = create_indexing(config, resources, registry, metrics)
    pipeline = IngestPipeline(
        resources.pool,
        resources.storage,
        parser,
        tracer,
        indexing=indexing,
        work_dir=Path(config.work_dir),
        lease_seconds=config.ingest_lease_seconds,
        job_timeout_seconds=config.ingest_job_deadline_seconds,
        metrics=metrics,
    )

    name = f"{socket.gethostname()}-{os.getpid()}"
    attachments = create_attachment_service(config, resources, tracer, metrics)

    async def extract_attachment(message: StreamMessage) -> None:
        from uuid import UUID

        await attachments.extract(
            UUID(str(message.payload[FIELD_ATTACHMENT_ID])),
            org_id=message.org_id,
            request_id=message.request_id,
        )

    handlers: dict[str, Handler] = {
        STREAM_ATTACHMENT_REQUESTED: extract_attachment,
        STREAM_INGEST_REQUESTED: IngestHandler(pipeline),
        STREAM_KB_PURGE_REQUESTED: PurgeHandler(
            resources.pool, resources.storage, indexing.store, resources.redis, config.stream_batch_size
        ),
    }
    usage_ledger = UsageLedger(
        PostgresUsageStore(resources.pool), metrics, flush_timeout_seconds=config.usage_flush_timeout_seconds
    )
    dead_letter_hooks = {STREAM_INGEST_REQUESTED: IngestDeadLetter(resources.pool)}
    consumers = [
        (
            StreamConsumer(
                resources.redis,
                spec.stream,
                spec.consumer_name,
                max_deliveries=config.stream_max_deliveries,
                visibility_timeout_ms=spec.visibility_timeout_ms,
                block_ms=config.stream_block_milliseconds,
                batch_size=spec.batch_size,
                metrics=metrics,
                on_dead_letter=dead_letter_hooks.get(spec.stream),
                is_org_deleted=DeletedOrgGuard(resources.pool),
                retry_delay=lambda attempt: backoff_seconds(
                    attempt, config.retry_base_delay_seconds, config.retry_max_delay_seconds
                ),
            ),
            _traced(tracer, spec.stream, handlers[spec.stream], usage_ledger),
        )
        for spec in consumer_plan(config, name)
    ]
    for consumer, _ in consumers:
        await consumer.ensure_group()
    relay = OutboxRelay(
        resources.pool,
        resources.redis,
        config.outbox_batch_size,
        config.outbox_poll_interval_seconds,
        metrics=metrics,
    )
    sweeper = Sweeper(
        resources.pool,
        resources.storage,
        attachment_store=indexing.store,
        cutoff_age=config.upload_url_ttl + timedelta(seconds=config.upload_sweep_grace_seconds),
        interval_seconds=config.sweep_interval_seconds,
        metrics=metrics,
        usage_retention=timedelta(days=config.usage_retention_days),
        recovery=IngestRecovery(
            resources.pool,
            resources.redis,
            grace_seconds=config.ingest_recovery_grace_seconds,
            max_recoveries=config.stream_max_deliveries,
        ),
    )
    log.info("worker started", consumer=name, ingest_concurrency=config.ingest_concurrency)
    await asyncio.gather(
        relay.run(stop),
        heartbeat(Path(config.worker_heartbeat_file), config.worker_heartbeat_interval_seconds, stop),
        sweeper.run(stop),
        *(_consume(c, h, stop, config.outbox_poll_interval_seconds) for c, h in consumers),
    )
