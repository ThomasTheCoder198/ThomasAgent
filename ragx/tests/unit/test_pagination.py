from datetime import UTC, datetime
from uuid import uuid4

import pytest

from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.pagination import (
    decode_cursor,
    decode_time_cursor,
    encode_cursor,
    encode_time_cursor,
    page_params,
    split_page,
)
from thomas_ragx.platform.tracing import is_traced_http_path

DEFAULT = 20
MAXIMUM = 100


def test_limit_defaults_and_fetches_one_extra() -> None:
    params = page_params(None, None, default=DEFAULT, maximum=MAXIMUM)
    assert (params.cursor, params.limit, params.fetch_limit) == (None, DEFAULT, DEFAULT + 1)


@pytest.mark.parametrize("limit", [0, -1, MAXIMUM + 1])
def test_limit_out_of_range_is_a_validation_error(limit: int) -> None:
    with pytest.raises(AppError) as raised:
        page_params(None, limit, default=DEFAULT, maximum=MAXIMUM)
    assert raised.value.details == {"fields": [{"field": "limit", "code": "OUT_OF_RANGE"}]}


def test_split_page_reports_more_rows() -> None:
    assert split_page([1, 2, 3], 2) == ([1, 2], True)
    assert split_page([1, 2], 2) == ([1, 2], False)


def test_cursor_round_trip_and_time_cursor() -> None:
    assert decode_cursor(encode_cursor(["a", "b"]), 2) == ("a", "b")
    created, row_id = datetime(2026, 11, 4, tzinfo=UTC), uuid4()
    assert decode_time_cursor(encode_time_cursor(created, row_id)) == (created, row_id)


@pytest.mark.parametrize("garbage", ["!!!", "bm90LWpzb24=", encode_cursor(["only-one"])])
def test_malformed_cursor_is_a_validation_error(garbage: str) -> None:
    with pytest.raises(AppError) as raised:
        decode_time_cursor(garbage)
    assert raised.value.details == {"fields": [{"field": "cursor", "code": "INVALID"}]}


@pytest.mark.parametrize(
    ("path", "traced"),
    [
        ("/v1/knowledge-bases", True),
        ("/v1/tools/kb_search", True),
        ("/healthz", False),
        ("/readyz", False),
        ("/ui/login", False),
        ("/static/app.css", False),
    ],
)
def test_only_the_versioned_api_gets_a_request_span(path: str, traced: bool) -> None:
    assert is_traced_http_path(path) is traced
