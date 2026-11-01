from pathlib import Path

import yaml

from .conftest import AUDIENCE, call


def test_valid_token_reaches_tool(client, ring) -> None:
    res = call(client, "echo_time", ring.token(), {"note": "hi"})
    assert res.status_code == 200
    assert res.json()["note"] == "hi"
    assert res.json()["_thomas"]["modelOutput"].startswith("UTC time is ")


def test_wrong_scope_or_audience_is_401(client, ring) -> None:
    assert call(client, "echo_time", ring.token(scp="tool:create_note"), {}).status_code == 401
    assert call(client, "echo_time", ring.token(aud="someone-else"), {}).status_code == 401
    assert call(client, "echo_time", "not-a-jwt", {}).status_code == 401
    res = client.post("/tools/echo_time", json={})
    assert res.status_code == 401
    assert res.json()["error"]["code"] == "UNAUTHORIZED"


def test_expired_and_long_lived_tokens_are_401(client, ring) -> None:
    assert call(client, "echo_time", ring.token(iat_offset=-120), {}).status_code == 401
    assert call(client, "echo_time", ring.token(ttl=3600), {}).status_code == 401


def test_leeway(client, ring) -> None:
    assert call(client, "echo_time", ring.token(iat_offset=8), {}).status_code == 200
    assert call(client, "echo_time", ring.token(iat_offset=30), {}).status_code == 401


def test_unknown_kid_refetches_jwks_once(client, ring) -> None:
    assert call(client, "echo_time", ring.token(), {}).status_code == 200
    before = ring.fetches
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

    ring.keys["dev-2"] = Ed25519PrivateKey.generate()
    assert call(client, "echo_time", ring.token(kid="dev-2"), {}).status_code == 200
    assert ring.fetches == before + 1
    ring.keys["ghost"] = Ed25519PrivateKey.generate()
    ghost_token = ring.token(kid="ghost")
    del ring.keys["ghost"]
    assert call(client, "echo_time", ghost_token, {}).status_code == 401


def test_widget_claims_are_untrusted_identity(client, ring) -> None:
    res = call(client, "echo_time", ring.token(extra={"ch": "widget", "vid": "vis_7Kq2"}), {"note": "x"})
    assert res.status_code == 200
    assert "vis_7Kq2" not in res.text, "the sample never echoes the visitor id as an identity"


def test_manifest_copy_matches_contract_example() -> None:
    here = Path(__file__).resolve().parents[1] / "manifest.yaml"
    contract = Path(__file__).resolve().parents[3] / "contracts" / "examples" / "app-manifest.valid.yaml"
    assert yaml.safe_load(here.read_text(encoding="utf-8")) == yaml.safe_load(
        contract.read_text(encoding="utf-8")
    )


def test_malformed_jwks_fails_closed(ring) -> None:
    from fastapi.testclient import TestClient

    from sample_app.main import create_app
    from sample_app.settings import Settings

    from .conftest import AUDIENCE

    with TestClient(create_app(Settings(audience=AUDIENCE), jwks_fetcher=lambda: [])) as c:
        assert call(c, "echo_time", ring.token(), {}).status_code == 401


def test_unknown_kid_refresh_is_throttled(client, ring) -> None:
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

    assert call(client, "echo_time", ring.token(), {}).status_code == 200
    ring.keys["missing"] = Ed25519PrivateKey.generate()
    token = ring.token(kid="missing")
    del ring.keys["missing"]
    before = ring.fetches
    for _ in range(3):
        assert call(client, "echo_time", token, {}).status_code == 401
    assert ring.fetches == before + 1


def test_jwks_cache_expires_and_unknown_kid_can_refresh_after_one_minute(ring, monkeypatch) -> None:
    import time
    from types import SimpleNamespace

    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

    from sample_app import auth
    from sample_app.settings import Settings

    from .conftest import AUDIENCE

    clock = [1000.0]
    monkeypatch.setattr(auth, "time", SimpleNamespace(monotonic=lambda: clock[0], time=time.time))
    verifier = auth.TokenVerifier(Settings(audience=AUDIENCE), ring.jwks)
    verifier.verify(ring.token(), "echo_time")
    clock[0] += 299
    verifier.verify(ring.token(), "echo_time")
    assert ring.fetches == 1
    clock[0] += 1
    verifier.verify(ring.token(), "echo_time")
    assert ring.fetches == 2
    ring.keys["next"] = Ed25519PrivateKey.generate()
    token = ring.token(kid="next")
    key = ring.keys.pop("next")
    import pytest

    with pytest.raises(auth.Unauthorized):
        verifier.verify(token, "echo_time")
    assert ring.fetches == 3
    ring.keys["next"] = key
    clock[0] += 59
    with pytest.raises(auth.Unauthorized):
        verifier.verify(token, "echo_time")
    assert ring.fetches == 3
    clock[0] += 1
    verifier.verify(token, "echo_time")
    assert ring.fetches == 4


def test_wrong_type_algorithm_issuer_and_missing_claims(client, ring) -> None:
    import jwt

    valid = ring.token()
    claims = jwt.decode(valid, options={"verify_signature": False})
    for header in ({"typ": "JWT", "kid": "dev-1"}, {"typ": "thomas-app+jwt"}):
        token = jwt.encode(claims, ring.keys["dev-1"], algorithm="EdDSA", headers=header)
        assert call(client, "echo_time", token, {}).status_code == 401

    unsigned = jwt.encode(claims, key=None, algorithm="none", headers={"typ": "thomas-app+jwt"})
    assert call(client, "echo_time", unsigned, {}).status_code == 401
    assert call(client, "echo_time", ring.token(extra={"iss": "other"}), {}).status_code == 401
    for claim in ("iss", "aud", "exp", "iat", "jti", "scp", "oid"):
        without = {key: value for key, value in claims.items() if key != claim}
        token = jwt.encode(
            without, ring.keys["dev-1"], algorithm="EdDSA", headers={"kid": "dev-1", "typ": "thomas-app+jwt"}
        )
        assert call(client, "echo_time", token, {}).status_code == 401


def test_only_ed25519_keys_are_accepted(ring) -> None:
    import base64

    import jwt
    from cryptography.hazmat.primitives.asymmetric.ed448 import Ed448PrivateKey
    from fastapi.testclient import TestClient

    from sample_app.main import create_app
    from sample_app.settings import Settings

    from .conftest import AUDIENCE

    key = Ed448PrivateKey.generate()
    claims = jwt.decode(ring.token(), options={"verify_signature": False})
    token = jwt.encode(claims, key, algorithm="EdDSA", headers={"kid": "dev-1", "typ": "thomas-app+jwt"})
    jwks = {
        "keys": [
            {
                "kty": "OKP",
                "crv": "Ed448",
                "kid": "dev-1",
                "alg": "EdDSA",
                "use": "sig",
                "x": base64.urlsafe_b64encode(key.public_key().public_bytes_raw()).rstrip(b"=").decode(),
            }
        ]
    }
    with TestClient(create_app(Settings(audience=AUDIENCE), jwks_fetcher=lambda: jwks)) as c:
        assert call(c, "echo_time", token, {}).status_code == 401


def test_audience_must_be_the_single_app_id(client, ring) -> None:
    import jwt

    claims = jwt.decode(ring.token(), options={"verify_signature": False})
    token = jwt.encode(
        {**claims, "aud": ["someone-else", AUDIENCE]},
        ring.keys["dev-1"],
        algorithm="EdDSA",
        headers={"kid": "dev-1", "typ": "thomas-app+jwt"},
    )
    assert call(client, "echo_time", token, {}).status_code == 401


def test_expiry_uses_the_same_leeway(client, ring) -> None:
    assert call(client, "echo_time", ring.token(iat_offset=-65), {}).status_code == 200
    assert call(client, "echo_time", ring.token(iat_offset=-75), {}).status_code == 401


def test_unknown_kid_flood_is_bounded(client, ring) -> None:
    import jwt

    from sample_app.constants import MAX_TRACKED_UNKNOWN_KIDS

    assert call(client, "echo_time", ring.token(), {}).status_code == 200
    claims = jwt.decode(ring.token(), options={"verify_signature": False})
    before = ring.fetches
    for index in range(MAX_TRACKED_UNKNOWN_KIDS * 3):
        token = jwt.encode(
            claims,
            ring.keys["dev-1"],
            algorithm="EdDSA",
            headers={"kid": f"flood-{index}", "typ": "thomas-app+jwt"},
        )
        assert call(client, "echo_time", token, {}).status_code == 401
    assert ring.fetches - before == MAX_TRACKED_UNKNOWN_KIDS
