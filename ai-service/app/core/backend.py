"""调用 Go 后端 /internal/** 的 HTTP 客户端。

- 原样转发当前请求的内部 JWT（contextvar current_token）；
- 后端响应是 {code,msg,data} 响应包；HTTP >= 400 或 code 非 0 视为业务拒绝，抛 BusinessError(msg)；
- 文件下载接口返回原始二进制，不套响应包。
"""
import logging
from typing import Any

import httpx

from app.core.config import settings
from app.core.security import current_token

log = logging.getLogger(__name__)


class BusinessError(RuntimeError):
    """业务侧拒绝（如文档不存在、订单号非法），需要原样告诉模型。"""

    def __init__(self, message: str, status: int | None = None, code: int | None = None):
        super().__init__(message)
        self.status = status
        self.code = code


_client: httpx.AsyncClient | None = None


def _clean(params: dict[str, Any] | None) -> dict[str, Any]:
    if not params:
        return {}
    return {k: v for k, v in params.items() if v is not None and v != "" and v != 0}


def _http() -> httpx.AsyncClient:
    global _client
    if _client is None or _client.is_closed:
        _client = httpx.AsyncClient(base_url=settings.backend_base_url, timeout=6.0)
    return _client


def _headers(token: str | None = None) -> dict[str, str]:
    value = token if token is not None else current_token.get()
    if not value:
        raise BusinessError("缺少内部凭证，无法访问业务接口")
    return {"Authorization": f"Bearer {value}"}


def _extract_msg(resp: httpx.Response) -> str:
    try:
        body = resp.json()
        if isinstance(body, dict):
            msg = body.get("msg") or body.get("detail")
            if isinstance(msg, str) and msg:
                return msg
    except Exception:
        pass
    return f"HTTP {resp.status_code}"


async def get_json(path: str, params: dict[str, Any] | None = None, timeout: float = 6.0) -> Any:
    resp = await _http().get(path, params=_clean(params), headers=_headers(), timeout=timeout)
    if resp.status_code >= 400:
        raise BusinessError(_extract_msg(resp), status=resp.status_code)
    body = resp.json()
    if isinstance(body, dict) and body.get("code") not in (0, None):
        raise BusinessError(body.get("msg") or "业务处理失败", code=body.get("code"))
    return body.get("data") if isinstance(body, dict) else body


async def _send_json(
    method: str, path: str, payload: dict[str, Any] | None = None, timeout: float = 2.0
) -> Any:
    resp = await _http().request(
        method, path, json=payload, headers=_headers(), timeout=timeout
    )
    if resp.status_code >= 400:
        raise BusinessError(_extract_msg(resp), status=resp.status_code)
    body = resp.json() if resp.content else {}
    if isinstance(body, dict) and body.get("code") not in (0, None):
        raise BusinessError(body.get("msg") or "业务处理失败", code=body.get("code"))
    return body.get("data") if isinstance(body, dict) else body


async def post_json(path: str, payload: dict[str, Any] | None = None, timeout: float = 2.0) -> Any:
    return await _send_json("POST", path, payload or {}, timeout)


async def put_json(path: str, payload: dict[str, Any] | None = None, timeout: float = 6.0) -> Any:
    return await _send_json("PUT", path, payload or {}, timeout)


async def get_bytes(path: str, timeout: float = 10.0) -> bytes:
    resp = await _http().get(path, headers=_headers(), timeout=timeout)
    if resp.status_code >= 400:
        raise BusinessError(_extract_msg(resp), status=resp.status_code)
    content_type = (resp.headers.get("content-type") or "").lower()
    if "application/json" in content_type:
        try:
            body = resp.json()
        except Exception:
            body = None
        if isinstance(body, dict) and (body.get("code") not in (0, None) or "msg" in body):
            raise BusinessError(body.get("msg") or "业务处理失败", code=body.get("code"))
    return resp.content


async def close() -> None:
    global _client
    if _client is not None:
        await _client.aclose()
        _client = None
