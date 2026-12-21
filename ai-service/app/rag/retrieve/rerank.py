"""云端重排客户端（DashScope qwen3-rerank，只此一处依赖服务商接口）。"""
import logging

import httpx

from app.core.config import settings

log = logging.getLogger(__name__)


class DashScopeReranker:
    def __init__(
        self,
        api_key: str,
        base_url: str,
        model: str,
        path: str,
        timeout: float,
    ):
        self.api_key = api_key
        self.base_url = base_url.rstrip("/")
        self.model = model
        self.path = path
        self.timeout = timeout

    def _endpoint(self) -> str:
        return self.base_url + self.path

    async def rerank(self, query: str, candidates: list[dict], top_n: int) -> list[dict] | None:
        if not candidates:
            return []
        documents = [str(c.get("text") or c.get("content") or "")[:2000] for c in candidates]
        payload = {
            "model": self.model,
            "input": {"query": query, "documents": documents},
            "parameters": {"top_n": max(1, min(top_n, len(documents))), "return_documents": False},
        }
        try:
            async with httpx.AsyncClient(timeout=self.timeout) as client:
                resp = await client.post(
                    self._endpoint(),
                    json=payload,
                    headers={"Authorization": f"Bearer {self.api_key}"},
                )
            if resp.status_code >= 400:
                log.warning("重排接口返回 HTTP %s: %s", resp.status_code, resp.text[:200])
                return None
            body = resp.json()
        except Exception as exc:
            log.warning("重排接口调用失败，跳过重排: %s", exc)
            return None
        rows = None
        if isinstance(body, dict):
            rows = (
                (body.get("output") or {}).get("results")
                if isinstance(body.get("output"), dict)
                else None
            )
            rows = rows or body.get("results") or body.get("data")
        if not isinstance(rows, list) or not rows:
            return None
        scored: list[tuple[float, int]] = []
        for row in rows:
            if not isinstance(row, dict):
                continue
            try:
                idx = int(row.get("index"))
            except (TypeError, ValueError):
                continue
            if idx < 0 or idx >= len(candidates):
                continue
            score = row.get("relevance_score")
            if score is None:
                score = row.get("score")
            try:
                scored.append((float(score or 0.0), idx))
            except (TypeError, ValueError):
                continue
        if not scored:
            return None
        scored.sort(key=lambda pair: (-pair[0], pair[1]))
        result = []
        for rank, (score, idx) in enumerate(scored[:top_n], start=1):
            item = dict(candidates[idx])
            item["rerankRank"] = rank
            item["rerankScore"] = score
            result.append(item)
        return result


def get_reranker():
    if not settings.rag_rerank_enabled:
        return None
    if not (settings.dashscope_api_key or "").strip():
        return None
    return DashScopeReranker(
        api_key=settings.dashscope_api_key,
        base_url=settings.dashscope_base_url,
        model=settings.rerank_model,
        path=settings.rerank_path,
        timeout=settings.rerank_timeout_seconds,
    )
