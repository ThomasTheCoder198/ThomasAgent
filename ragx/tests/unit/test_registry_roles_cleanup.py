import pytest

from thomas_ragx.registry.model import ROLE_CAPABILITIES, Capability, Role


def test_decision_is_not_an_assignable_role() -> None:
    with pytest.raises(ValueError):
        Role("decision")


def test_decision_capable_models_can_still_rerank() -> None:
    assert Capability.DECISION in ROLE_CAPABILITIES[Role.RERANK]
