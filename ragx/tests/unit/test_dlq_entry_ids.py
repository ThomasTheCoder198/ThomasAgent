import pytest

from thomas_ragx.worker.dlq import is_valid_entry_id


@pytest.mark.parametrize("entry_id", ["01792637788773-0", "1792637788773-00"])
def test_stream_entry_ids_reject_leading_zero_components(entry_id: str) -> None:
    assert not is_valid_entry_id(entry_id)
