"""One cursor-paging contract for every ragx list: opaque keyset cursor, bounded `limit`, limit+1 fetch."""

import base64
import binascii
import json
from collections.abc import Sequence
from dataclasses import dataclass
from datetime import datetime
from typing import Final
from uuid import UUID

from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError

CODE_INVALID: Final = "INVALID"
CODE_OUT_OF_RANGE: Final = "OUT_OF_RANGE"
FIELD_CURSOR: Final = "cursor"
FIELD_LIMIT: Final = "limit"
TIME_CURSOR_PARTS: Final = 2


def field_error(field: str, code: str) -> AppError:
    return AppError(ErrorCode.VALIDATION_FAILED, details={"fields": [{"field": field, "code": code}]})


@dataclass(frozen=True, slots=True)
class PageParams:
    cursor: str | None
    limit: int

    @property
    def fetch_limit(self) -> int:
        """One extra row tells whether a next page exists without a count query."""
        return self.limit + 1


def page_params(cursor: str | None, limit: int | None, *, default: int, maximum: int) -> PageParams:
    size = default if limit is None else limit
    if size < 1 or size > maximum:
        raise field_error(FIELD_LIMIT, CODE_OUT_OF_RANGE)
    return PageParams(cursor or None, size)


def split_page[T](rows: Sequence[T], limit: int) -> tuple[list[T], bool]:
    """Trims the limit+1 fetch to the page and reports whether more rows follow."""
    return list(rows[:limit]), len(rows) > limit


def encode_cursor(parts: Sequence[str]) -> str:
    return base64.urlsafe_b64encode(json.dumps(list(parts)).encode()).decode()


def decode_cursor(value: str, expected_parts: int) -> tuple[str, ...]:
    try:
        parts = json.loads(base64.urlsafe_b64decode(value.encode()))
        if (
            not isinstance(parts, list)
            or len(parts) != expected_parts
            or not all(isinstance(part, str) for part in parts)
        ):
            raise ValueError("cursor shape")  # noqa: TRY301 - reject malformed decoded data in this validator
        return tuple(parts)
    except (ValueError, binascii.Error, json.JSONDecodeError, TypeError):
        raise field_error(FIELD_CURSOR, CODE_INVALID) from None


def encode_time_cursor(created_at: datetime, row_id: UUID) -> str:
    return encode_cursor([created_at.isoformat(), str(row_id)])


def decode_time_cursor(value: str) -> tuple[datetime, UUID]:
    first, second = decode_cursor(value, TIME_CURSOR_PARTS)
    try:
        return datetime.fromisoformat(first), UUID(second)
    except ValueError:
        raise field_error(FIELD_CURSOR, CODE_INVALID) from None
