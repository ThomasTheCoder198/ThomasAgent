import time
from collections.abc import Callable
from threading import Lock
from typing import Any

import jwt
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

from sample_app.constants import (
    ALGORITHM,
    MAX_LIFETIME_SECONDS,
    MAX_TRACKED_UNKNOWN_KIDS,
    TOKEN_TYPE,
    TOOL_SCOPE_PREFIX,
    UNKNOWN_KID_REFETCH_SECONDS,
)
from sample_app.settings import Settings

type JWKSFetcher = Callable[[], dict[str, Any]]


class Unauthorized(Exception):
    pass


class TokenVerifier:
    def __init__(self, settings: Settings, jwks_fetcher: JWKSFetcher) -> None:
        self._settings = settings
        self._fetch = jwks_fetcher
        self._keys: dict[str, jwt.PyJWK] = {}
        self._expires_at = 0.0
        self._unknown: dict[str, float] = {}
        self._lock = Lock()

    def _refresh(self, now: float) -> None:
        data = self._fetch()
        if not isinstance(data, dict):
            raise Unauthorized
        keys = jwt.PyJWKSet.from_dict(data).keys
        self._keys = {key.key_id: key for key in keys if isinstance(key.key_id, str)}
        self._expires_at = now + self._settings.jwks_cache_seconds

    def _key(self, kid: str) -> jwt.PyJWK:
        with self._lock:
            now = time.monotonic()
            refreshed = now >= self._expires_at
            if refreshed:
                self._refresh(now)
            if kid not in self._keys:
                if self._may_refetch_for(kid, now) and not refreshed:
                    self._refresh(now)
                if kid not in self._keys:
                    raise Unauthorized
            return self._keys[kid]

    def _may_refetch_for(self, kid: str, now: float) -> bool:
        # The kid is read before the signature is checked, so anyone who reaches the App picks it. One refetch
        # per kid per minute alone still lets a stream of fresh kids hit core's JWKS on every request and grow
        # this table, so the table is capped too.
        self._unknown = {
            known: seen for known, seen in self._unknown.items() if now - seen < UNKNOWN_KID_REFETCH_SECONDS
        }
        if kid in self._unknown or len(self._unknown) >= MAX_TRACKED_UNKNOWN_KIDS:
            return False
        self._unknown[kid] = now
        return True

    def verify(self, token: str, tool: str) -> dict[str, Any]:
        try:
            header = jwt.get_unverified_header(token)
            if header.get("alg") != ALGORITHM or header.get("typ") != TOKEN_TYPE:
                raise Unauthorized
            kid = header.get("kid")
            if not isinstance(kid, str) or not kid:
                raise Unauthorized
            key = self._key(kid)
            if key.algorithm_name != ALGORITHM or not isinstance(key.key, Ed25519PublicKey):
                raise Unauthorized
            claims: dict[str, Any] = jwt.decode(
                token,
                key.key,
                algorithms=[ALGORITHM],
                audience=self._settings.audience,
                issuer=self._settings.issuer,
                leeway=self._settings.leeway_seconds,
                options={"require": ["iss", "aud", "exp", "iat", "jti", "scp", "oid"]},
            )
            if not isinstance(claims["aud"], str):
                raise Unauthorized
            issued, expires = claims["iat"], claims["exp"]
            if type(issued) is not int or type(expires) is not int:
                raise Unauthorized
            if not 0 < expires - issued <= MAX_LIFETIME_SECONDS:
                raise Unauthorized
            if (
                issued > time.time() + self._settings.leeway_seconds
                or claims["scp"] != f"{TOOL_SCOPE_PREFIX}{tool}"
            ):
                raise Unauthorized
            if not isinstance(claims["oid"], str) or not claims["oid"]:
                raise Unauthorized
            return claims
        except (jwt.PyJWTError, ValueError, TypeError, KeyError, OSError) as exc:
            raise Unauthorized from exc
