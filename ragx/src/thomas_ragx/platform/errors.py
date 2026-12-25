from enum import StrEnum
from typing import Any, Final

from thomas_ragx.platform.error_codes_gen import ERROR_DEFINITIONS, ErrorCode

# `details.fields[].code` values shared by more than one validator.
FIELD_INVALID: Final = "INVALID"
FIELD_REQUIRED: Final = "REQUIRED"
FIELD_TAKEN: Final = "TAKEN"


class Lang(StrEnum):
    VI = "vi"
    EN = "en"


def lang_from_header(value: str | None) -> Lang:
    return Lang.EN if (value or "").strip().lower().startswith(Lang.EN) else Lang.VI


class AppError(Exception):
    def __init__(
        self,
        code: ErrorCode,
        message: str | None = None,
        details: dict[str, Any] | None = None,
        *,
        retry_after: str | None = None,
    ) -> None:
        super().__init__(code.value)
        self.code = code
        self.message = message
        self.details = details
        self.retry_after = retry_after

    def http_status(self) -> int:
        return ERROR_DEFINITIONS[self.code].http_status

    def retryable(self) -> bool:
        return ERROR_DEFINITIONS[self.code].retryable

    def localized_message(self, lang: Lang) -> str:
        if self.message:
            return self.message
        spec = ERROR_DEFINITIONS[self.code]
        return spec.message_en if lang is Lang.EN else spec.message_vi


def fields_error(fields: list[dict[str, str]]) -> AppError:
    return AppError(ErrorCode.VALIDATION_FAILED, details={"fields": fields})


def field_error(field: str, code: str) -> AppError:
    return fields_error([{"field": field, "code": code}])


def field_conflict(field: str) -> AppError:
    """A unique value that already exists, in the same `details.fields` shape (core's `FieldConflict`)."""
    return AppError(ErrorCode.CONFLICT, details={"fields": [{"field": field, "code": FIELD_TAKEN}]})
