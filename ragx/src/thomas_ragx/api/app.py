from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from importlib.metadata import version
from typing import Final

from fastapi import FastAPI

from thomas_ragx.admin.limiter import LoginLimiter
from thomas_ragx.admin.service import AdminService
from thomas_ragx.api.files import imports_router, uploads_router
from thomas_ragx.api.files import router as files_router
from thomas_ragx.api.health import router as health_router
from thomas_ragx.api.jobs import router as jobs_router
from thomas_ragx.api.knowledge_bases import router as knowledge_bases_router
from thomas_ragx.api.manifest import router as manifest_router
from thomas_ragx.api.observe import install_request_observer
from thomas_ragx.api.orgs import router as orgs_router
from thomas_ragx.api.tools import router as tools_router
from thomas_ragx.attachments.factory import create_attachment_service
from thomas_ragx.attachments.routes import router as attachments_router
from thomas_ragx.attachments.search import AttachmentSearch
from thomas_ragx.auth.app_token import AppTokenVerifier, load_public_keys
from thomas_ragx.kb.file_service import FileService
from thomas_ragx.kb.import_service import ImportService
from thomas_ragx.kb.presign import create_url_signer
from thomas_ragx.kb.service import KnowledgeBaseService
from thomas_ragx.platform.config import Config, load_config
from thomas_ragx.platform.http_response import install_error_handlers
from thomas_ragx.platform.logging import configure_logging
from thomas_ragx.platform.timing import MILLISECONDS_PER_SECOND
from thomas_ragx.platform.tracing import configure_tracing
from thomas_ragx.providers.usage_scope import PostgresUsageStore, UsageLedger
from thomas_ragx.registry.factory import create_registry_service
from thomas_ragx.registry.model_check import LiteLLMModelChecker
from thomas_ragx.resources import Resources
from thomas_ragx.retrieval.factory import create_search_service
from thomas_ragx.retrieval.tool_catalog import manifest_document
from thomas_ragx.retrieval.tool_service import KbToolService
from thomas_ragx.ui.routes import install_ui
from thomas_ragx.worker.metrics import configure_worker_metrics

DISTRIBUTION: Final = "thomas-ragx"


def create_app(config: Config | None = None, resources: Resources | None = None) -> FastAPI:
    config = config or load_config()
    resources = resources or Resources.from_config(config)
    app_token_verifier = AppTokenVerifier(
        load_public_keys(config.core_public_keys),
        issuer=config.app_token_issuer,
        audience=config.app_token_audience,
        leeway_seconds=config.app_token_leeway_seconds,
        max_lifetime_seconds=config.app_token_max_lifetime_seconds,
    )
    configure_logging(config.log_level, config.service_name, config.environment)
    provider = configure_tracing(config)
    tracer = provider.get_tracer(__name__)
    metrics_provider, metrics = configure_worker_metrics(config)
    usage_ledger = UsageLedger(
        PostgresUsageStore(resources.pool), metrics, flush_timeout_seconds=config.usage_flush_timeout_seconds
    )
    registry_service = create_registry_service(config, resources.pool, usage_ledger)
    kb_service = KnowledgeBaseService(
        resources.pool,
        registry_service,
        probe=LiteLLMModelChecker(config.model_probe_timeout_seconds, usage=usage_ledger),
        usage=usage_ledger,
        dims_override_enabled=config.embedding_dims_override_enabled,
        page_default_limit=config.kb_page_default_limit,
        page_max_limit=config.page_max_limit,
    )
    file_service = FileService(
        resources.pool,
        resources.storage,
        create_url_signer(config),
        max_upload_bytes=config.upload_max_bytes,
        upload_url_ttl=config.upload_url_ttl,
        download_url_ttl=config.download_url_ttl,
        idempotency_ttl_seconds=config.idempotency_ttl_seconds,
        page_default_limit=config.page_default_limit,
        page_max_limit=config.page_max_limit,
    )
    admin_service = AdminService(
        resources.pool,
        LoginLimiter(resources.redis, config.ui_login_max_attempts, config.ui_login_window_seconds),
        config.ui_session_ttl_seconds,
    )
    meter = metrics_provider.get_meter(__name__)

    @asynccontextmanager
    async def lifespan(_: FastAPI) -> AsyncIterator[None]:
        await resources.open()
        try:
            yield
        finally:
            await resources.close()
            metrics_provider.shutdown()

    # FastAPI's built-in telemetry adds its own request span plus dependency, endpoint and serialization
    # spans for every route, probes and UI included. Phoenix keeps the rag.* spans only, so they are off.
    app = FastAPI(
        title="thomas-ragx", lifespan=lifespan, telemetry={"tracing": False, "operation_spans": False}
    )
    app.state.resources = resources
    app.state.config = config
    app.state.app_token_verifier = app_token_verifier
    app.state.registry_service = registry_service
    app.state.kb_service = kb_service
    app.state.attachment_service = create_attachment_service(config, resources, tracer, metrics, file_service)
    app.include_router(attachments_router)
    app.include_router(imports_router)
    app.state.file_service = file_service
    app.state.import_service = ImportService(
        file_service,
        allowed_hosts=config.import_allowed_hosts,
        timeout_seconds=config.import_timeout_seconds,
        meter=meter,
    )
    app.state.tracer_provider = provider
    app.state.metrics_provider = metrics_provider
    search_service = create_search_service(config, resources, registry_service, tracer, metrics)
    app.state.usage_ledger = usage_ledger
    app.state.attachment_search = AttachmentSearch(
        search_service,
        timeout_seconds=config.tool_timeout_ms / MILLISECONDS_PER_SECOND,
        usage=usage_ledger,
    )
    app.state.tool_service = KbToolService(
        resources.pool,
        search_service,
        tracer,
        timeout_seconds=config.tool_timeout_ms / MILLISECONDS_PER_SECOND,
        section_max_chars=config.section_max_chars,
        section_page_rows=config.section_page_rows,
        outline_max_nodes=config.outline_max_nodes,
        page_default_limit=config.page_default_limit,
        page_max_limit=config.page_max_limit,
        usage=usage_ledger,
    )
    app.state.manifest = manifest_document(config.tool_timeout_ms, version(DISTRIBUTION))
    app.include_router(tools_router)

    install_error_handlers(app)

    install_request_observer(app, tracer, meter)

    app.include_router(health_router)
    app.include_router(orgs_router)
    app.include_router(knowledge_bases_router)
    app.include_router(uploads_router)
    app.include_router(files_router)
    app.include_router(manifest_router)
    app.include_router(jobs_router)
    install_ui(app, config, admin_service)
    return app
