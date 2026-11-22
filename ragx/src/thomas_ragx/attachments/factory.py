from functools import partial
from pathlib import Path

from opentelemetry.trace import Tracer

from thomas_ragx.attachments.indexing import AttachmentIndexer
from thomas_ragx.attachments.service import AttachmentService
from thomas_ragx.ingest.indexing import create_indexing
from thomas_ragx.kb.file_service import FileService
from thomas_ragx.kb.presign import create_url_signer
from thomas_ragx.parsing.datalab import create_converter
from thomas_ragx.parsing.pdf_router import route_pdf
from thomas_ragx.parsing.registry import local_registry
from thomas_ragx.parsing.service import ParseService
from thomas_ragx.platform.config import Config
from thomas_ragx.registry.factory import create_registry_service
from thomas_ragx.resources import Resources
from thomas_ragx.worker.metrics import WorkerMetrics


def create_parser(config: Config, tracer: Tracer) -> ParseService:
    return ParseService(
        local_registry(),
        create_converter(config),
        mode=config.datalab_mode,
        retry_mode=config.datalab_retry_mode,
        local_first_extensions=config.local_first_extensions,
        min_quality=config.datalab_min_quality,
        tracer=tracer,
        pdf_route=partial(
            route_pdf,
            min_chars_per_page=config.pdf_local_min_chars_per_page,
            min_text_page_ratio=config.pdf_local_min_text_page_ratio,
            tables_to_datalab=config.pdf_local_tables_to_datalab,
        ),
    )


def create_attachment_service(
    config: Config,
    resources: Resources,
    tracer: Tracer,
    metrics: WorkerMetrics,
    file_service: FileService | None = None,
) -> AttachmentService:
    Path(config.work_dir).mkdir(parents=True, exist_ok=True)
    registry = create_registry_service(config, resources.pool)
    indexer = AttachmentIndexer(create_indexing(config, resources, registry, metrics), registry)
    return AttachmentService(
        resources.pool,
        resources.storage,
        create_url_signer(config),
        create_parser(config, tracer),
        config,
        indexer,
        file_service,
    )
