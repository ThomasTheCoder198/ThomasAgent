import hashlib
import math
from collections.abc import Sequence

from thomas_ragx.registry.model import ModelHandle
from thomas_ragx.retrieval.rerank import RerankScore

HASH_BYTES = 4


def _bucket(token: str, dims: int) -> int:
    return int.from_bytes(hashlib.sha256(token.encode()).digest()[:HASH_BYTES], "big") % dims


class HashEmbedder:
    """Bag-of-words vectors: texts sharing words are close, so dense search means something in tests."""

    def __init__(self, dims: int, vector_length: int | None = None) -> None:
        self.dims = dims
        self.vector_length = vector_length or dims
        self.calls: list[list[str]] = []
        self.dimensions: list[int | None] = []

    async def embed(
        self, model: ModelHandle, texts: Sequence[str], *, dimensions: int | None = None
    ) -> list[list[float]]:
        self.calls.append(list(texts))
        self.dimensions.append(dimensions)
        length = dimensions or self.vector_length  # an MRL provider honours the request
        vectors = []
        for text in texts:
            vector = [0.0] * length
            for token in text.lower().split():
                vector[_bucket(token, length)] += 1.0
            norm = math.sqrt(sum(v * v for v in vector)) or 1.0
            vectors.append([v / norm for v in vector])
        return vectors


class FakeChat:
    def __init__(self, fail_on: str | None = None) -> None:
        self.prompts: list[str] = []
        self.fail_on = fail_on

    async def complete(self, model: ModelHandle, prompt: str, max_tokens: int) -> str:
        self.prompts.append(prompt)
        if self.fail_on is not None and self.fail_on in prompt:
            raise RuntimeError("provider down")
        return f"Tóm tắt {len(self.prompts)}"


class FakeReranker:
    """Scores by the share of query words found in the document: deterministic, provider-free."""

    def __init__(self) -> None:
        self.calls = 0

    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        self.calls += 1
        words = set(query.lower().split())
        scores = [
            RerankScore(i, len(words & set(d.lower().split())) / max(len(words), 1))
            for i, d in enumerate(documents)
        ]
        return sorted(scores, key=lambda s: s.score, reverse=True)[:top_n]
