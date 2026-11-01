from datetime import UTC, datetime
from uuid import uuid4

import pytest
from pydantic import ValidationError

from thomas_ragx.retrieval.tool_dto import (
    KbListDocumentsInput,
    KbSearchFilters,
    KbSearchInput,
    document_response,
)


def test_doc_type_filters_are_stored_the_way_ingest_writes_them() -> None:
    filters = KbSearchFilters.model_validate({"docTypes": ["PDF", ".pdf", " .Md "]})
    assert filters.doc_types == ["pdf", "pdf", "md"]


@pytest.mark.parametrize("bad", [".", "", "p.df", "a b", "p%f"])
def test_doc_type_filters_reject_non_alphanumeric_entries(bad: str) -> None:
    with pytest.raises(ValidationError):
        KbSearchFilters.model_validate({"docTypes": [bad]})


def test_document_response_reports_a_lowercase_doc_type() -> None:
    row = {
        "id": uuid4(),
        "name": "Bao-Cao.PDF",
        "version": 1,
        "status": "ready",
        "page_count": 2,
        "created_at": datetime.now(UTC),
    }
    assert document_response(row).doc_type == "pdf"  # type: ignore[arg-type]


@pytest.mark.parametrize("raw", [".PDF", "pdf", " Pdf "])
def test_list_documents_doc_type_is_normalized_like_search(raw: str) -> None:
    listed = KbListDocumentsInput.model_validate({"docType": raw})
    searched = KbSearchInput.model_validate({"query": "q", "filters": {"docTypes": [raw]}})
    assert listed.doc_type == "pdf"
    assert searched.filters is not None and searched.filters.doc_types == [listed.doc_type]


@pytest.mark.parametrize("raw", ["p.d", "pdf!", ".", ""])
def test_list_documents_rejects_what_search_rejects(raw: str) -> None:
    with pytest.raises(ValidationError):
        KbListDocumentsInput.model_validate({"docType": raw})


@pytest.mark.parametrize("limit", [0, -1, 101])
def test_list_documents_limit_is_bounded_by_the_contract(limit: int) -> None:
    with pytest.raises(ValidationError):
        KbListDocumentsInput.model_validate({"limit": limit})


@pytest.mark.parametrize("limit", [1, 100])
def test_list_documents_limit_accepts_the_contract_bounds(limit: int) -> None:
    assert KbListDocumentsInput.model_validate({"limit": limit}).limit == limit
