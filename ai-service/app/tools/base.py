"""工具公共能力：上下文、后端访问、输出裁剪、结果数据清洗。

铁律：工具签名里没有 user_id；身份只来自内部 JWT（contextvar）。
"""
import json
import logging
import time
from contextvars import ContextVar
from typing import Any

import httpx

from app.core import backend
from app.core.backend import BusinessError
from app.tools.sanitize import _untrusted_text

log = logging.getLogger(__name__)

_MAX_OUTPUT_CHARS = 4000

# 同一次请求内共享的数据：查到的车、待展示卡片、检索来源与统计、最近对话。
run_context: ContextVar[dict | None] = ContextVar("run_context", default=None)


def new_run_context() -> dict:
    ctx: dict = {
        "cars": {},
        "cards": [],
        "sources": [],
        "rag": None,
        "rag_log": None,
        "context_texts": [],
        "history": [],
        "rag_usage": {"in": 0, "out": 0, "seen": False},
    }
    run_context.set(ctx)
    return ctx


def _clean(params: dict[str, Any] | None) -> dict[str, Any]:
    if not params:
        return {}
    return {k: v for k, v in params.items() if v is not None and v != "" and v != 0}


async def _get(path: str, params: dict[str, Any] | None = None) -> Any:
    try:
        return await backend.get_json(path, params=_clean(params))
    except BusinessError:
        raise
    except httpx.HTTPError as exc:
        raise BusinessError("后端服务暂时不可用") from exc


async def _post(path: str, payload: dict[str, Any], timeout: float = 2.0) -> Any:
    try:
        return await backend.post_json(path, payload, timeout=timeout)
    except BusinessError:
        raise
    except httpx.HTTPError as exc:
        raise BusinessError("后端服务暂时不可用") from exc


def _dumps(data: Any) -> str:
    text = json.dumps(data, ensure_ascii=False, separators=(",", ":"))
    if len(text) > _MAX_OUTPUT_CHARS:
        return json.dumps(
            {"truncated": True, "preview": text[: _MAX_OUTPUT_CHARS - 200]},
            ensure_ascii=False,
            separators=(",", ":"),
        )
    return text


def _pick(data: Any, fields: tuple) -> dict:
    return {k: data[k] for k in fields if k in data} if isinstance(data, dict) else {}


def _label(mapping: dict, value: Any) -> Any:
    try:
        return mapping.get(int(value), value)
    except (TypeError, ValueError):
        return value


def _brief_time(value: Any) -> Any:
    """2026-12-24T10:00:00 → 2026-12-24 10:00"""
    return str(value).replace("T", " ")[:16] if value else value


def _as_card(car: dict) -> dict | None:
    if not isinstance(car, dict) or car.get("id") is None:
        return None
    return {
        "carId": car["id"],
        "title": _untrusted_text(car.get("title"), 100),
        "price": car.get("dayPrice"),
        "cover": car.get("coverImg"),
    }


def _elapsed_ms(started: float) -> int:
    return int((time.perf_counter() - started) * 1000)
