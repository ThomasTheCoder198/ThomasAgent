from pathlib import Path

from opentelemetry.trace import Tracer

from thomas_ragx.attachments.indexing import AttachmentIndexer
from thomas_ragx.attachments.service import AttachmentService
from thomas_ragx.ingest.indexing import create_indexing
from thomas_ragx.kb.file_service import FileService
from thomas_ragx.kb.presign import create_url_signer
from thomas_ragx.parsing.datalab import create_converter
from thomas_ragx.parsing.factory import create_parse_service
from thomas_ragx.parsing.service import ParseService
from thomas_ragx.platform.config import Config
from thomas_ragx.registry.factory import create_registry_service
from thomas_ragx.resources import Resources
from thomas_ragx.worker.metrics import WorkerMetrics


def create_parser(config: Config, tracer: Tracer) -> ParseService:
    # Attachments always route PDFs locally, whatever pdf_local_first_enabled says for Knowledge Bases.
    return create_parse_service(config, tracer, create_converter(config), route_local_pdfs=True)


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
