"""测试辅助：脚本化模型、内部令牌、SSE 解析（不访问网络 / 不依赖真实密钥）。"""
import json
import time

import jwt

from app.core.config import settings


def tool_call(name: str, args: dict, call_id: str = "call_1") -> dict:
    return {"id": call_id, "name": name, "args": args}


def usage(inp: int, out: int) -> dict:
    return {"input_tokens": inp, "output_tokens": out, "total_tokens": inp + out}


def internal_token(sub: str = "5", scope: str = "chat", ttl: int = 60) -> str:
    return jwt.encode(
        {
            "sub": sub,
            "jti": "t_test",
            "aud": settings.internal_jwt_aud,
            "scope": scope,
            "iat": int(time.time()),
            "exp": int(time.time()) + ttl,
        },
        settings.internal_jwt_secret,
        algorithm=settings.internal_jwt_alg,
    )


def reset_sse_exit_event() -> None:
    from sse_starlette.sse import AppStatus

    AppStatus.should_exit_event = None
    AppStatus.should_exit = False


def parse_sse(body: str) -> list:
    events = []
    name = data = None
    for line in body.splitlines() + [""]:
        if line.startswith("event:"):
            name = line[6:].strip()
        elif line.startswith("data:"):
            data = line[5:].strip()
        elif line == "" and name is not None:
            try:
                data = json.loads(data) if data is not None else None
            except json.JSONDecodeError:
                pass
            events.append((name, data))
            name = data = None
    return events


class FakeResponse:
    def __init__(self, status_code: int = 200, json_data=None, content: bytes = b"", text: str = ""):
        self.status_code = status_code
        self._json = json_data
        self.content = content
        self.text = text

    def json(self):
        if callable(self._json):
            return self._json()
        return self._json
