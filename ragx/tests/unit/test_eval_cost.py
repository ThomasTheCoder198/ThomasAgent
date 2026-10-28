import pytest

from thomas_ragx.eval.cost import ModelPrice, price_call, retrieval_cost

PRICE = ModelPrice(input_usd_per_token=1e-7, output_usd_per_token=4e-7)  # the registry price, USD per token


def test_the_provider_reported_cost_wins_over_the_registry_price():
    c = price_call(provider_usd=0.0005, input_tokens=1000, output_tokens=10, price=PRICE)
    assert (c.usd, c.source) == (0.0005, "provider")
    without_tokens = price_call(provider_usd=0.0005, input_tokens=None, output_tokens=None, price=PRICE)
    assert (without_tokens.usd, without_tokens.source) == (0.0005, "provider")


def test_price_fallback_is_registry_price_times_tokens_when_the_provider_returns_no_cost():
    c = price_call(provider_usd=None, input_tokens=1000, output_tokens=10, price=PRICE)
    assert c.source == "price" and c.usd == pytest.approx(1000 * 1e-7 + 10 * 4e-7)


@pytest.mark.parametrize("tokens", [(None, None), (None, 0), (0, None)])
def test_missing_token_counts_without_provider_cost_are_unpriced_even_with_a_registry_price(tokens):
    c = price_call(provider_usd=None, input_tokens=tokens[0], output_tokens=tokens[1], price=PRICE)
    assert c.source == "unpriced" and c.usd is None
    assert retrieval_cost([c], scored=1)["unpricedCalls"] == 1


def test_real_zero_token_counts_are_priced_from_the_registry():
    c = price_call(provider_usd=None, input_tokens=0, output_tokens=0, price=PRICE)
    assert (c.usd, c.source) == (0, "price")


@pytest.mark.parametrize("bad", [float("nan"), -0.1])
def test_an_unusable_provider_figure_falls_back_to_the_price_and_without_one_is_unpriced(bad):
    assert price_call(provider_usd=bad, input_tokens=100, output_tokens=0, price=PRICE).source == "price"
    unpriced = price_call(provider_usd=bad, input_tokens=100, output_tokens=0, price=None)
    assert unpriced.source == "unpriced" and unpriced.usd is None


def test_a_call_with_neither_cost_nor_price_is_unpriced_and_counted():
    calls = [
        price_call(provider_usd=0.002, input_tokens=10, output_tokens=0, price=None),
        price_call(provider_usd=None, input_tokens=10, output_tokens=0, price=None),
    ]
    out = retrieval_cost(calls, scored=1)
    assert out["unpricedCalls"] == 1 and out["perRunUsd"] == pytest.approx(
        0.002
    )  # priced calls still sum; compare then refuses (exit 3)


def test_per_run_usd_divides_by_the_scored_items_and_counts_each_source():
    calls = [
        price_call(provider_usd=0.002, input_tokens=0, output_tokens=0, price=None),
        price_call(provider_usd=None, input_tokens=1000, output_tokens=0, price=PRICE),
        price_call(provider_usd=None, input_tokens=2000, output_tokens=0, price=PRICE),
    ]
    out = retrieval_cost(calls, scored=2)  # 3 calls over 2 scored items
    assert out["perRunUsd"] == pytest.approx((0.002 + 1e-4 + 2e-4) / 2)
    assert out == {"perRunUsd": out["perRunUsd"], "unpricedCalls": 0, "priced": {"provider": 1, "price": 2}}


def test_no_scored_items_is_an_error_not_a_zero_cost():
    with pytest.raises(ValueError, match="scored"):
        retrieval_cost([], scored=0)
