"""内部 JWT 校验 + 请求级上下文（模块 17，契约不变）。

Python 只校验、不签发；回调查后端时转发同一个 token。
用户 id 只来自 token 的 sub，工具签名里不出现 user_id。
"""
from contextvars import ContextVar
from dataclasses import dataclass

import jwt
from fastapi import Header, HTTPException

from app.core.config import settings

current_token: ContextVar[str] = ContextVar("current_token", default="")
current_user_id: ContextVar[int] = ContextVar("current_user_id", default=0)
current_session_id: ContextVar[str] = ContextVar("current_session_id", default="")

CHAT_SCOPE = "chat"
KB_ADMIN_SCOPE = "kb_admin"
COPYWRITING_SCOPE = "copywriting"
ALLOWED_SCOPES = frozenset({CHAT_SCOPE, KB_ADMIN_SCOPE, COPYWRITING_SCOPE})


@dataclass(frozen=True)
class Claims:
    user_id: int
    trace_id: str
    scope: str


def _verify(authorization: str | None, required_scope: str | None) -> Claims:
    if not authorization or not authorization.lower().startswith("bearer "):
        raise HTTPException(status_code=401, detail="缺少内部凭证")

    token = authorization.split(" ", 1)[1].strip()
    try:
        payload = jwt.decode(
            token,
            settings.internal_jwt_secret,
            algorithms=[settings.internal_jwt_alg],
            audience=settings.internal_jwt_aud,
            options={"require": ["exp", "sub", "aud", "iat", "jti", "scope"]},
        )
    except jwt.PyJWTError as exc:
        raise HTTPException(status_code=401, detail="内部凭证无效") from exc

    try:
        subject = payload["sub"]
        trace_id = payload["jti"]
        scope = payload["scope"]
        if not isinstance(subject, str) or not subject.isdigit() or int(subject) <= 0:
            raise ValueError("invalid subject")
        if not isinstance(trace_id, str) or not trace_id.strip():
            raise ValueError("invalid jti")
        if scope not in ALLOWED_SCOPES:
            raise ValueError("invalid scope")
        user_id = int(subject)
    except (KeyError, TypeError, ValueError) as exc:
        raise HTTPException(status_code=401, detail="内部凭证无效") from exc

    if required_scope is not None and scope != required_scope:
        raise HTTPException(status_code=403, detail="内部凭证权限不足")

    current_token.set(token)
    current_user_id.set(user_id)
    return Claims(user_id=user_id, trace_id=trace_id, scope=scope)


def require_scope(scope: str):
    """按端点能力校验内部 JWT 的 scope。"""
    if scope not in ALLOWED_SCOPES:
        raise ValueError("unsupported internal scope")

    async def dependency(authorization: str | None = Header(default=None)) -> Claims:
        return _verify(authorization, scope)

    return dependency


async def require_internal(authorization: str | None = Header(default=None)) -> Claims:
    return _verify(authorization, None)


require_chat = require_scope(CHAT_SCOPE)
require_kb_admin = require_scope(KB_ADMIN_SCOPE)
require_copywriting = require_scope(COPYWRITING_SCOPE)
