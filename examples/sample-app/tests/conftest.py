import base64
import time
import uuid
from collections.abc import Iterator
from typing import Any

import jwt
import pytest
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from fastapi.testclient import TestClient

from sample_app.main import create_app
from sample_app.settings import Settings

AUDIENCE = "6f1c2a9e-3b7d-4c1a-9e2f-5d8b7a6c4e3f"
ISSUER = "thomas-core"


class KeyRing:
    def __init__(self) -> None:
        self.keys: dict[str, Ed25519PrivateKey] = {"dev-1": Ed25519PrivateKey.generate()}
        self.fetches = 0

    def jwks(self) -> dict[str, Any]:
        self.fetches += 1
        out = []
        for kid, key in self.keys.items():
            raw = key.public_key().public_bytes_raw()
            out.append(
                {
                    "kty": "OKP",
                    "crv": "Ed25519",
                    "kid": kid,
                    "alg": "EdDSA",
                    "use": "sig",
                    "x": base64.urlsafe_b64encode(raw).rstrip(b"=").decode(),
                }
            )
        return {"keys": out}

    def token(
        self,
        *,
        kid: str = "dev-1",
        scp: str = "tool:echo_time",
        aud: str = AUDIENCE,
        iat_offset: int = 0,
        ttl: int = 60,
        extra: dict[str, Any] | None = None,
    ) -> str:
        now = int(time.time()) + iat_offset
        claims = {
            "iss": ISSUER,
            "aud": aud,
            "oid": "org-a",
            "ch": "app",
            "aid": "0b8e4d2c-1a3f-4e5d-8c7b-9a6f5e4d3c2b",
            "scp": scp,
            "rid": "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21",
            "jti": str(uuid.uuid4()),
            "iat": now,
            "exp": now + ttl,
            **(extra or {}),
        }
        return jwt.encode(
            claims, self.keys[kid], algorithm="EdDSA", headers={"kid": kid, "typ": "thomas-app+jwt"}
        )


@pytest.fixture
def ring() -> KeyRing:
    return KeyRing()


@pytest.fixture
def client(ring: KeyRing) -> Iterator[TestClient]:
    settings = Settings(
        jwks_url="http://core.test/.well-known/jwks.json",
        issuer=ISSUER,
        audience=AUDIENCE,
        leeway_seconds=10,
        jwks_cache_seconds=300,
    )
    app = create_app(settings, jwks_fetcher=lambda: ring.jwks())
    with TestClient(app) as c:
        yield c


def call(client: TestClient, tool: str, token: str, body: dict[str, Any], key: str = "k" * 64) -> Any:
    return client.post(
        f"/tools/{tool}",
        json=body,
        headers={
            "Authorization": f"Bearer {token}",
            "Idempotency-Key": key,
            "X-Request-Id": "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21",
        },
    )
