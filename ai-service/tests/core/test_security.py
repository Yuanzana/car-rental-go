import asyncio

import jwt
import pytest
from fastapi import HTTPException

from app.core.config import settings
from app.core.security import require_chat, require_internal


def make_token(aud: str = "ai", ttl: int = 60, sub: str = "5", scope: str = "chat", **extra) -> str:
    claims = {
        "sub": sub,
        "jti": "t_test",
        "aud": aud,
        "scope": scope,
        "iat": int(__import__("time").time()),
        "exp": int(__import__("time").time()) + ttl,
    }
    claims.update(extra)
    return jwt.encode(claims, settings.internal_jwt_secret, algorithm="HS256")


def test_合法内部令牌():
    claims = asyncio.run(require_internal(f"Bearer {make_token()}"))
    assert claims.user_id == 5
    assert claims.trace_id == "t_test"


def test_受众不匹配则拒绝():
    with pytest.raises(HTTPException) as exc:
        asyncio.run(require_internal(f"Bearer {make_token(aud='web')}"))
    assert exc.value.status_code == 401
    assert exc.value.detail == "内部凭证无效"


def test_过期令牌拒绝():
    with pytest.raises(HTTPException) as exc:
        asyncio.run(require_internal(f"Bearer {make_token(ttl=-5)}"))
    assert exc.value.status_code == 401
    assert exc.value.detail == "内部凭证无效"


def test_缺少请求头拒绝():
    with pytest.raises(HTTPException) as exc:
        asyncio.run(require_internal(None))
    assert exc.value.status_code == 401
    assert exc.value.detail == "缺少内部凭证"
    with pytest.raises(HTTPException) as exc2:
        asyncio.run(require_internal("Basic abc"))
    assert exc2.value.status_code == 401
    assert exc2.value.detail == "缺少内部凭证"


@pytest.mark.parametrize("missing", ["exp", "sub", "aud", "iat", "jti", "scope"])
def test_缺少必需声明一律拒绝(missing: str):
    claims = {
        "sub": "5",
        "jti": "t_test",
        "aud": "ai",
        "scope": "chat",
        "iat": int(__import__("time").time()),
        "exp": int(__import__("time").time()) + 60,
    }
    claims.pop(missing)
    token = jwt.encode(claims, settings.internal_jwt_secret, algorithm="HS256")
    with pytest.raises(HTTPException) as exc:
        asyncio.run(require_internal(f"Bearer {token}"))
    assert exc.value.status_code == 401
    assert exc.value.detail == "内部凭证无效"


@pytest.mark.parametrize("sub", ["abc", "0", "-1", "", 5])
def test_非法用户声明返回401而不是500(sub):
    token = jwt.encode(
        {
            "sub": sub,
            "jti": "t_test",
            "aud": "ai",
            "scope": "chat",
            "iat": int(__import__("time").time()),
            "exp": int(__import__("time").time()) + 60,
        },
        settings.internal_jwt_secret,
        algorithm="HS256",
    )
    with pytest.raises(HTTPException) as exc:
        asyncio.run(require_internal(f"Bearer {token}"))
    assert exc.value.status_code == 401
    assert exc.value.detail == "内部凭证无效"


def test_内部凭证只能用于对应能力的端点():
    with pytest.raises(HTTPException) as exc:
        asyncio.run(require_chat(f"Bearer {make_token(scope='kb_admin')}"))
    assert exc.value.status_code == 403
    assert exc.value.detail == "内部凭证权限不足"
    with pytest.raises(HTTPException) as exc2:
        asyncio.run(require_chat(f"Bearer {make_token(scope='copywriting')}"))
    assert exc2.value.status_code == 403
    claims = asyncio.run(require_chat(f"Bearer {make_token(scope='chat')}"))
    assert claims.scope == "chat"


def test_未知内部能力声明按无效凭证拒绝():
    with pytest.raises(HTTPException) as exc:
        asyncio.run(require_internal(f"Bearer {make_token(scope='superuser')}"))
    assert exc.value.status_code == 401
    assert exc.value.detail == "内部凭证无效"


def test_jti为空串拒绝():
    with pytest.raises(HTTPException) as exc:
        asyncio.run(require_internal(f"Bearer {make_token(jti='   ')}"))
    assert exc.value.status_code == 401
