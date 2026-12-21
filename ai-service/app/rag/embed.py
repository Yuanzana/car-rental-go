"""Embedding 客户端（DashScope OpenAI 兼容接口，直接 httpx 调用）。"""
import logging
from typing import Protocol

import httpx

from app.core.config import settings
from app.rag.errors import RagUnavailable

log = logging.getLogger(__name__)


class Embedder(Protocol):
    async def embed(self, texts: list[str]) -> list[list[float]]: ...


class DashScopeEmbedder:
    def __init__(
        self,
        api_key: str,
        base_url: str,
        model: str,
        dim: int,
        batch_size: int = 10,
        timeout: float = 30.0,
    ):
        self.api_key = api_key
        self.base_url = base_url.rstrip("/")
        self.model = model
        self.dim = dim
        self.batch_size = max(1, batch_size)
        self.timeout = timeout

    def _endpoint(self) -> str:
        if self.base_url.endswith("/compatible-mode/v1"):
            return self.base_url + "/embeddings"
        if self.base_url.endswith("/v1"):
            return self.base_url + "/embeddings"
        return self.base_url + "/compatible-mode/v1/embeddings"

    def _truncate(self, text: str) -> str:
        return (text or "")[:2000]

    async def embed(self, texts: list[str]) -> list[list[float]]:
        texts = [self._truncate(t) for t in texts]
        if not texts:
            return []
        vectors: list[list[float]] = []
        async with httpx.AsyncClient(timeout=self.timeout) as client:
            for start in range(0, len(texts), self.batch_size):
                batch = texts[start:start + self.batch_size]
                data = await self._embed_batch(client, batch)
                vectors.extend(data)
        return vectors

    async def _embed_batch(self, client: httpx.AsyncClient, batch: list[str]) -> list[list[float]]:
        payload = {"model": self.model, "input": batch, "dimensions": self.dim}
        last_exc: Exception | None = None
        for attempt in range(2):
            try:
                resp = await client.post(
                    self._endpoint(),
                    json=payload,
                    headers={"Authorization": f"Bearer {self.api_key}"},
                )
                if resp.status_code >= 400:
                    raise RagUnavailable(
                        f"Embedding 接口返回错误：HTTP {resp.status_code} {resp.text[:200]}"
                    )
                body = resp.json()
                rows = body.get("data")
                if isinstance(rows, list):
                    rows = sorted(rows, key=lambda r: r.get("index", 0))
                    vectors = [list(map(float, r.get("embedding") or [])) for r in rows]
                else:
                    # 兼容 DashScope 原生响应形态
                    native = (body.get("output") or {}).get("embeddings") or []
                    vectors = [list(map(float, r.get("embedding") or [])) for r in native]
                if len(vectors) != len(batch):
                    raise RagUnavailable(
                        f"Embedding 返回数量不符：期望 {len(batch)}，实际 {len(vectors)}"
                    )
                for vector in vectors:
                    if len(vector) != self.dim:
                        raise RagUnavailable(
                            f"Embedding 向量维度不符：期望 {self.dim}，实际 {len(vector)}"
                        )
                return vectors
            except Exception as exc:
                last_exc = exc
                if attempt == 0:
                    log.warning("Embedding 调用失败，准备重试: %s", exc)
                    continue
        if isinstance(last_exc, RagUnavailable):
            raise last_exc
        raise RagUnavailable(f"Embedding 接口不可用：{last_exc}")


def embedding_configured() -> bool:
    return bool((settings.dashscope_api_key or "").strip())


def get_embedder() -> Embedder:
    if not embedding_configured():
        raise RagUnavailable("未配置 DASHSCOPE_API_KEY，无法生成向量")
    return DashScopeEmbedder(
        api_key=settings.dashscope_api_key,
        base_url=settings.dashscope_base_url,
        model=settings.embedding_model,
        dim=settings.embedding_dim,
        batch_size=settings.embed_batch_size,
    )
