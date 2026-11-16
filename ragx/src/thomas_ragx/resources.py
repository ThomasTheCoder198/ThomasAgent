import asyncio
from collections.abc import Awaitable, Callable
from dataclasses import dataclass
from typing import Final

import structlog
from qdrant_client import AsyncQdrantClient
from redis.asyncio import Redis

from thomas_ragx.db.pool import Pool, create_pool
from thomas_ragx.kb import repository as kbs
from thomas_ragx.kb.storage import ObjectStorage, create_storage
from thomas_ragx.platform.config import Config

CHECK_POSTGRES: Final = "postgres"
CHECK_REDIS: Final = "redis"
CHECK_STORAGE: Final = "storage"
CHECK_QDRANT: Final = "qdrant"
# Pinned: the stream consumer reads RESP2 reply shapes (lists of [id, fields] pairs)
# whatever redis-py's default is.
REDIS_PROTOCOL: Final = 2
log = structlog.get_logger(__name__)


def create_redis(config: Config) -> Redis:
    """The one place ragx builds a Redis client, so every caller gets the same timeout and protocol."""
    return Redis.from_url(
        config.redis_url,
        decode_responses=True,
        protocol=REDIS_PROTOCOL,
        socket_timeout=config.redis_socket_timeout_seconds,
    )


@dataclass
class Resources:
    pool: Pool
    redis: Redis
    qdrant: AsyncQdrantClient
    storage: ObjectStorage
    connect_timeout_seconds: float
    readiness_timeout_seconds: float

    @classmethod
    def from_config(cls, config: Config) -> "Resources":
        return cls(
            pool=create_pool(
                config.database_url.get_secret_value(),
                config.database_pool_min_size,
                config.database_pool_max_size,
            ),
            redis=create_redis(config),
            storage=create_storage(config),
            qdrant=AsyncQdrantClient(url=config.qdrant_url, timeout=config.qdrant_timeout_seconds),
            connect_timeout_seconds=config.database_connect_timeout_seconds,
            readiness_timeout_seconds=config.readiness_timeout_seconds,
        )

    async def open(self) -> None:
        await self.pool.open(wait=True, timeout=self.connect_timeout_seconds)

    async def close(self) -> None:
        await self.pool.close()
        await self.redis.aclose()
        await self.qdrant.close()

    async def _postgres(self) -> bool:
        async with self.pool.connection() as conn:
            await conn.execute(b"SELECT 1")
        return True

    async def _qdrant(self) -> bool:
        await self.qdrant.get_collections()
        return True

    async def org_deleted(self, org_id: str) -> bool:
        async with self.pool.connection() as conn:
            return await kbs.org_deleted(conn, org_id)

    async def _redis(self) -> bool:
        return bool(await self.redis.ping())

    async def _check(self, name: str, probe: Callable[[], Awaitable[bool]]) -> bool:
        try:
            return await asyncio.wait_for(probe(), self.readiness_timeout_seconds)
        except Exception as exc:
            log.warning("readiness check failed", check=name, error_type=type(exc).__name__)
            return False

    async def readiness(self) -> dict[str, bool]:
        probes = {
            CHECK_POSTGRES: self._postgres,
            CHECK_REDIS: self._redis,
            CHECK_STORAGE: self.storage.ready,
            CHECK_QDRANT: self._qdrant,
        }
        results = await asyncio.gather(*(self._check(name, probe) for name, probe in probes.items()))
        return dict(zip(probes, results, strict=True))
