"""外网搜索 Provider 协议与可替换实现（默认 none）。"""
import logging
from dataclasses import dataclass
from typing import Protocol
from urllib.parse import urlparse

import httpx

from app.core.config import settings

log = logging.getLogger(__name__)


@dataclass
class WebResult:
    title: str
    url: str
    site: str
    snippet: str
    content: str | None = None

    def to_dict(self) -> dict:
        return {
            "title": self.title,
            "url": self.url,
            "site": self.site,
            "snippet": self.snippet,
            **({"content": self.content} if self.content is not None else {}),
        }


class WebSearchProvider(Protocol):
    async def search(self, query: str, top_k: int) -> list[WebResult]: ...


class NoneProvider:
    async def search(self, query: str, top_k: int) -> list[WebResult]:
        return []


def _site_of(url: str) -> str:
    try:
        host = urlparse(url).hostname or ""
        return host[4:] if host.startswith("www.") else host
    except Exception:
        return ""


def _result(title: str, url: str, snippet: str) -> WebResult:
    return WebResult(
        title=(title or "未命名网页").strip()[:200],
        url=str(url or "").strip(),
        site=_site_of(str(url or "")),
        snippet=(snippet or "").strip()[:500],
    )


class ZhipuProvider:
    endpoint = "https://open.bigmodel.cn/api/paas/v4/web_search"

    def __init__(self, api_key: str, timeout: float = 8.0):
        self.api_key = api_key
        self.timeout = timeout

    async def search(self, query: str, top_k: int) -> list[WebResult]:
        payload = {
            "search_engine": "search_std",
            "search_query": query,
            "count": max(1, min(top_k, 20)),
        }
        try:
            async with httpx.AsyncClient(timeout=self.timeout) as client:
                resp = await client.post(
                    self.endpoint,
                    json=payload,
                    headers={"Authorization": f"Bearer {self.api_key}"},
                )
                if resp.status_code >= 400:
                    log.warning("智谱搜索失败 HTTP %s: %s", resp.status_code, resp.text[:200])
                    return []
                body = resp.json()
            rows = body.get("search_result") or body.get("data") or []
            results = []
            for row in rows or []:
                if not isinstance(row, dict):
                    continue
                url = row.get("link") or row.get("url") or ""
                if not url:
                    continue
                results.append(
                    _result(row.get("title") or "", url, row.get("content") or row.get("snippet") or "")
                )
            return results[:top_k]
        except Exception as exc:
            log.warning("智谱搜索调用失败: %s", exc)
            return []


class BochaProvider:
    endpoint = "https://api.bochaai.com/v1/web-search"

    def __init__(self, api_key: str, timeout: float = 8.0):
        self.api_key = api_key
        self.timeout = timeout

    async def search(self, query: str, top_k: int) -> list[WebResult]:
        payload = {"query": query, "count": max(1, min(top_k, 20)), "summary": True}
        try:
            async with httpx.AsyncClient(timeout=self.timeout) as client:
                resp = await client.post(
                    self.endpoint,
                    json=payload,
                    headers={"Authorization": f"Bearer {self.api_key}", "Content-Type": "application/json"},
                )
                if resp.status_code >= 400:
                    log.warning("博查搜索失败 HTTP %s: %s", resp.status_code, resp.text[:200])
                    return []
                body = resp.json()
            pages = (((body.get("data") or {}).get("webPages") or {}).get("value")) or []
            results = []
            for row in pages:
                if not isinstance(row, dict):
                    continue
                url = row.get("url") or row.get("link") or ""
                if not url:
                    continue
                results.append(
                    _result(row.get("name") or row.get("title") or "", url, row.get("snippet") or row.get("summary") or "")
                )
            return results[:top_k]
        except Exception as exc:
            log.warning("博查搜索调用失败: %s", exc)
            return []


class TavilyProvider:
    endpoint = "https://api.tavily.com/search"

    def __init__(self, api_key: str, timeout: float = 8.0):
        self.api_key = api_key
        self.timeout = timeout

    async def search(self, query: str, top_k: int) -> list[WebResult]:
        payload = {"api_key": self.api_key, "query": query, "max_results": max(1, min(top_k, 20))}
        try:
            async with httpx.AsyncClient(timeout=self.timeout) as client:
                resp = await client.post(self.endpoint, json=payload)
                if resp.status_code >= 400:
                    log.warning("Tavily 搜索失败 HTTP %s: %s", resp.status_code, resp.text[:200])
                    return []
                body = resp.json()
            results = []
            for row in body.get("results") or []:
                if not isinstance(row, dict) or not row.get("url"):
                    continue
                results.append(
                    _result(row.get("title") or "", row.get("url") or "", row.get("content") or row.get("snippet") or "")
                )
            return results[:top_k]
        except Exception as exc:
            log.warning("Tavily 搜索调用失败: %s", exc)
            return []


def build_web_provider() -> WebSearchProvider:
    if not settings.web_search_enabled:
        return NoneProvider()
    provider = (settings.web_search_provider or "none").strip().lower()
    key = (settings.web_search_api_key or "").strip()
    if provider in ("", "none") or not key:
        return NoneProvider()
    if provider == "zhipu":
        return ZhipuProvider(key)
    if provider == "bocha":
        return BochaProvider(key)
    if provider == "tavily":
        return TavilyProvider(key)
    log.warning("未知的外网搜索服务商 %s，按 none 处理", provider)
    return NoneProvider()


def provider_available(provider) -> bool:
    return provider is not None and not isinstance(provider, NoneProvider)
