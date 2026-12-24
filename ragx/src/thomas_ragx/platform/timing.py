from datetime import UTC, datetime
from time import perf_counter
from typing import Final

MILLISECONDS_PER_SECOND: Final = 1000
UTC_OFFSET_SUFFIX: Final = "+00:00"
UTC_SUFFIX: Final = "Z"


def utc_iso(value: datetime) -> str:
    """ISO 8601 in UTC with the `Z` suffix that the jobs API and dead-letter timestamps use."""
    return value.astimezone(UTC).isoformat().replace(UTC_OFFSET_SUFFIX, UTC_SUFFIX)


def elapsed_ms(started: float) -> int:
    """Whole milliseconds since a `perf_counter()` reading, the unit of every `duration_ms` log field."""
    return round((perf_counter() - started) * MILLISECONDS_PER_SECOND)
