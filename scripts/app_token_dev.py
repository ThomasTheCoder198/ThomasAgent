"""Dev-only App-token tool: lets smoke checks and humans call ragx without core.

Run with ragx's environment (PyJWT, cryptography):
  uv run --directory ragx python ../scripts/app_token_dev.py keygen --out ../deploy/ragx/dev-app-signing-key.pem
  uv run --directory ragx python ../scripts/app_token_dev.py mint --key ../deploy/ragx/dev-app-signing-key.pem \
      --org smoke-org --scope org:provision --rid req_example-0001
ragx rejects a token whose `rid` differs from the request's X-Request-Id, so send the same id in that header.
"""

import argparse
import base64
import json
import os
import sys
import time
import uuid
from pathlib import Path

import jwt
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

ALGORITHM = "EdDSA"
TOKEN_TYPE = "thomas-app+jwt"  # noqa: S105  # JWT header type, not a credential.
DEFAULT_ISSUER = "thomas-core"
DEFAULT_AUDIENCE = "ragx"
DEFAULT_KID = "dev-1"
DEFAULT_TTL_SECONDS = 60
PRIVATE_FILE_MODE = 0o600


def keygen(args: argparse.Namespace) -> int:
    path = Path(args.out)
    if path.exists() and not args.force:
        print(f"{path} exists; pass --force to replace it (ragx must then get the new public key)", file=sys.stderr)
        return 1
    key = Ed25519PrivateKey.generate()
    path.write_bytes(
        key.private_bytes(
            serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()
        )
    )
    os.chmod(path, PRIVATE_FILE_MODE)
    public = key.public_key().public_bytes(serialization.Encoding.Raw, serialization.PublicFormat.Raw)
    keys = json.dumps({args.kid: base64.b64encode(public).decode()}, separators=(",", ":"))
    print(f"RAG_CORE_PUBLIC_KEYS={keys}")
    return 0


def load_signing_key(path: Path) -> Ed25519PrivateKey:
    key = serialization.load_pem_private_key(path.read_bytes(), password=None)
    if not isinstance(key, Ed25519PrivateKey):
        raise SystemExit("the key file is not an Ed25519 private key")
    return key


def sign_app_token(
    key: Ed25519PrivateKey,
    *,
    org: str,
    scope: str,
    rid: str,
    kb: str | None = None,
    kid: str = DEFAULT_KID,
    issuer: str = DEFAULT_ISSUER,
    audience: str = DEFAULT_AUDIENCE,
    ttl_seconds: int = DEFAULT_TTL_SECONDS,
) -> str:
    """The claims core signs for one call to ragx."""
    now = int(time.time())
    claims: dict[str, object] = {
        "iss": issuer,
        "aud": audience,
        "oid": org,
        "scp": scope,
        "rid": rid,
        "jti": str(uuid.uuid4()),
        "iat": now,
        "exp": now + ttl_seconds,
    }
    if kb:
        claims["kb"] = kb
    return jwt.encode(claims, key, algorithm=ALGORITHM, headers={"kid": kid, "typ": TOKEN_TYPE})


def mint(args: argparse.Namespace) -> int:
    token = sign_app_token(
        load_signing_key(Path(args.key)),
        org=args.org,
        scope=args.scope,
        rid=args.rid or f"req_{uuid.uuid4()}",
        kb=args.kb,
        kid=args.kid,
        issuer=args.issuer,
        audience=args.audience,
        ttl_seconds=args.ttl,
    )
    print(token)
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    generate = commands.add_parser("keygen", help="create a dev signing key and print RAG_CORE_PUBLIC_KEYS")
    generate.add_argument("--out", required=True)
    generate.add_argument("--kid", default=DEFAULT_KID)
    generate.add_argument("--force", action="store_true")
    generate.set_defaults(handler=keygen)
    token = commands.add_parser("mint", help="print one App token")
    token.add_argument("--key", required=True)
    token.add_argument("--kid", default=DEFAULT_KID)
    token.add_argument("--org", required=True)
    token.add_argument("--scope", required=True)
    token.add_argument("--kb")
    token.add_argument("--rid", help="request id; must equal the X-Request-Id sent with the token")
    token.add_argument("--ttl", type=int, default=DEFAULT_TTL_SECONDS)
    token.add_argument("--issuer", default=DEFAULT_ISSUER)
    token.add_argument("--audience", default=DEFAULT_AUDIENCE)
    token.set_defaults(handler=mint)
    args = parser.parse_args()
    return int(args.handler(args))


if __name__ == "__main__":
    sys.exit(main())
