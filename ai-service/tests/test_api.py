import json
import time
from itertools import product

import jwt
import pytest
from fastapi import HTTPException
from fastapi.testclient import TestClient

from app.core.config import settings
from app.core.runtime import state
from app.main import app
from app.rag.errors import RagUnavailable
from support import internal_token, parse_sse, reset_sse_exit_event


def chat_token(scope: str = "chat") -> str:
    return jwt.encode(
        {
            "sub": "5",
            "jti": "t_api",
            "aud": "ai",
            "scope": scope,
            "iat": int(time.time()),
            "exp": int(time.time()) + 60,
        },
        settings.internal_jwt_secret,
        algorithm="HS256",
    )


def test_健康检查():
    with TestClient(app) as client:
        resp = client.get("/v1/health")
    assert resp.status_code == 200
    assert resp.json() == {"status": "UP"}


def test_上下文按紧凑UTF8字节计量():
    from app.chat import service

    keys = ["".join(pair) for pair in product("abcdefghijklmnopqrstuvwxyz", repeat=2)][:500]
    context = {key: "" for key in keys}
    compact = '{"' + '":"","'.join(keys) + '":""}'
    assert len(compact.encode("utf-8")) == 4001
    service._check_context(service.ChatRequest(message="你好", context=context))
    with pytest.raises(HTTPException) as exc:
        service._check_context(
            service.ChatRequest(message="你好", context={"text": "汉" * 2000})
        )
    assert exc.value.status_code == 400
    assert exc.value.detail == "context 过大"


def test_没有内部令牌不能对话():
    with TestClient(app) as client:
        resp = client.post("/v1/chat/stream", json={"session_id": "s_5_1", "message": "你好"})
    assert resp.status_code == 401
    assert resp.json() == {"detail": "缺少内部凭证"}


def test_错误令牌与权限不足的响应体():
    with TestClient(app) as client:
        bad = client.post(
            "/v1/chat/stream",
            json={"message": "你好"},
            headers={"Authorization": "Bearer not-a-token"},
        )
        assert bad.status_code == 401
        assert bad.json() == {"detail": "内部凭证无效"}
        forbidden = client.post(
            "/v1/chat/stream",
            json={"message": "你好"},
            headers={"Authorization": f"Bearer {chat_token('kb_admin')}"},
        )
        assert forbidden.status_code == 403
        assert forbidden.json() == {"detail": "内部凭证权限不足"}


def test_未配置模型时降级但协议完整():
    with TestClient(app) as client:
        resp = client.post(
            "/v1/chat/stream",
            json={"session_id": "s_5_1", "message": "明天上海取车有什么车"},
            headers={"Authorization": f"Bearer {chat_token()}"},
        )
    assert resp.status_code == 200
    events = parse_sse(resp.text)
    assert [name for name, _ in events] == ["meta", "message", "done"]
    assert events[0][1]["sessionId"] == "s_5_1"
    assert events[0][1]["model"] == settings.model_name
    assert events[1][1]["delta"] == "智能助手尚未配置模型密钥（DEEPSEEK_API_KEY），暂时无法对话。"
    done = events[2][1]
    assert done["tokens"] == 0 and done["promptTokens"] == 0
    assert done["usageEstimated"] is False and done["degraded"] is True
    assert done["rag"]["used"] is False


def test_非流式降级():
    with TestClient(app) as client:
        resp = client.post(
            "/v1/chat",
            json={"session_id": "s_5_2", "message": "你好"},
            headers={"Authorization": f"Bearer {chat_token()}"},
        )
    assert resp.status_code == 200
    body = resp.json()
    assert body["reply"] == "智能助手尚未配置模型密钥（DEEPSEEK_API_KEY）。"
    assert body["degraded"] is True
    assert body["rag"]["used"] is False


def test_会话标识格式不正确返回400():
    with TestClient(app) as client:
        resp = client.post(
            "/v1/chat/stream",
            json={"session_id": "bad id!!", "message": "你好"},
            headers={"Authorization": f"Bearer {chat_token()}"},
        )
    assert resp.status_code == 400
    assert resp.json() == {"detail": "会话标识格式不正确"}


def test_请求体校验失败返回422():
    with TestClient(app) as client:
        resp = client.post(
            "/v1/chat/stream",
            json={"message": "x" * 2001},
            headers={"Authorization": f"Bearer {chat_token()}"},
        )
    assert resp.status_code == 422


def test_删除会话():
    with TestClient(app) as client:
        resp = client.delete(
            "/v1/sessions/s_5_forget",
            headers={"Authorization": f"Bearer {chat_token()}"},
        )
        assert resp.status_code == 200 and resp.json() == {"deleted": True}
        bad = client.delete(
            "/v1/sessions/bad%20id",
            headers={"Authorization": f"Bearer {chat_token()}"},
        )
        assert bad.status_code == 400
        assert bad.json() == {"detail": "会话标识格式不正确"}


def test_向量库不可用时删除文档视为成功(monkeypatch):
    from app.kb import routes as kb_routes

    def unavailable():
        raise RagUnavailable("未配置 DASHSCOPE_API_KEY，无法生成向量")

    monkeypatch.setattr(kb_routes, "get_store", unavailable)
    with TestClient(app) as client:
        resp = client.delete(
            "/v1/kb/999999",
            headers={"Authorization": f"Bearer {chat_token('kb_admin')}"},
        )
    assert resp.status_code == 200
    assert resp.json() == {"deleted": 0, "skipped": True}


def test_知识库状态在无Milvus依赖时仍可返回(monkeypatch):
    from app.kb import routes as kb_routes

    class BrokenStore:
        async def status_info(self):
            return {"connected": False, "collection": "", "chunks": 0}

    monkeypatch.setattr(kb_routes, "get_store", lambda: BrokenStore())
    with TestClient(app) as client:
        resp = client.get(
            "/v1/kb/status",
            headers={"Authorization": f"Bearer {chat_token('kb_admin')}"},
        )
    assert resp.status_code == 200
    body = resp.json()
    assert body["milvus"] == {
        "connected": False,
        "alias": settings.milvus_alias,
        "collection": "",
        "chunks": 0,
        "embeddingModel": settings.embedding_model,
        "dim": settings.embedding_dim,
    }
    assert set(body) == {"milvus", "rerank", "webSearch", "features", "limits"}
    assert set(body["features"]) == {"grade", "rerank", "webFallback", "groundedness"}
    assert body["limits"] == {
        "fileMaxBytes": settings.kb_file_max_bytes,
        "maxChildChunksPerDoc": settings.kb_max_child_chunks,
    }


def test_知识库接口需要kb_admin令牌():
    with TestClient(app) as client:
        resp = client.get(
            "/v1/kb/status",
            headers={"Authorization": f"Bearer {chat_token('chat')}"},
        )
    assert resp.status_code == 403
    assert resp.json() == {"detail": "内部凭证权限不足"}


def test_SSE响应头():
    reset_sse_exit_event()
    with TestClient(app) as client:
        resp = client.post(
            "/v1/chat/stream",
            json={"message": "你好"},
            headers={"Authorization": f"Bearer {chat_token()}"},
        )
    assert resp.status_code == 200
    assert resp.headers["content-type"].startswith("text/event-stream")
    assert resp.headers.get("cache-control") == "no-cache"
    assert resp.headers.get("x-accel-buffering") == "no"


def test_生产环境内部密钥校验(monkeypatch):
    from app import main as main_module

    monkeypatch.setattr(settings, "app_env", "production")
    monkeypatch.setattr(settings, "internal_jwt_secret", "internal-service-secret-please-change-32b")
    with pytest.raises(RuntimeError):
        main_module._assert_production_secret()
    monkeypatch.setattr(settings, "internal_jwt_secret", "x" * 40)
    main_module._assert_production_secret()
    monkeypatch.setattr(settings, "app_env", "dev")
