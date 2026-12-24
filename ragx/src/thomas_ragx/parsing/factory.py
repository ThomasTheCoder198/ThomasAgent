from functools import partial

from opentelemetry.trace import Tracer

from thomas_ragx.parsing.pdf_router import route_pdf
from thomas_ragx.parsing.registry import local_registry
from thomas_ragx.parsing.service import Converter, ParseService
from thomas_ragx.platform.config import Config


def create_parse_service(
    config: Config, tracer: Tracer, converter: Converter | None, *, route_local_pdfs: bool
) -> ParseService:
    """`route_local_pdfs` sends a PDF with a good text layer to the local parser instead of Datalab."""
    pdf_route = partial(
        route_pdf,
        min_chars_per_page=config.pdf_local_min_chars_per_page,
        min_text_page_ratio=config.pdf_local_min_text_page_ratio,
        tables_to_datalab=config.pdf_local_tables_to_datalab,
    )
    return ParseService(
        local_registry(),
        converter,
        mode=config.datalab_mode,
        retry_mode=config.datalab_retry_mode,
        local_first_extensions=config.local_first_extensions,
        min_quality=config.datalab_min_quality,
        tracer=tracer,
        pdf_route=pdf_route if route_local_pdfs else None,
    )
