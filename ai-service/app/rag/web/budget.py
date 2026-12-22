"""外网搜索每日限额（每用户每天 / 全局每天）。

配置 ``REDIS_HOST`` 时使用 Redis 上的原子计数（跨 worker / 容器重启共享，按日期分 key 自动滚动）；
未配置 Redis 时退回进程内计数，主要供本地开发与测试使用。
Redis 不可用时按超限处理（fail-closed），避免因依赖故障放大外部搜索调用。
"""
import logging
import socket
import threading
from datetime import datetime
from typing import Any
from zoneinfo import ZoneInfo

from app.core.config import settings

log = logging.getLogger(__name__)

_CONSUME_LUA = """
local global_limit = tonumber(ARGV[1])
local user_limit = tonumber(ARGV[2])
local user_id = ARGV[3]
local global_count = tonumber(redis.call('GET', KEYS[1]) or '0')
if global_count >= global_limit then
  return 0
end
if user_id ~= '0' and user_id ~= '' then
  local user_count = tonumber(redis.call('GET', KEYS[2]) or '0')
  if user_count >= user_limit then
    return 0
  end
  redis.call('INCR', KEYS[2])
  redis.call('EXPIRE', KEYS[2], 172800)
end
redis.call('INCR', KEYS[1])
redis.call('EXPIRE', KEYS[1], 172800)
return 1
"""


class _RedisError(RuntimeError):
    pass


def _encode_command(args: tuple[Any, ...]) -> bytes:
    parts = [f"*{len(args)}\r\n".encode("ascii")]
    for arg in args:
        raw = arg if isinstance(arg, bytes) else str(arg).encode("utf-8")
        parts.append(f"${len(raw)}\r\n".encode("ascii"))
        parts.append(raw)
        parts.append(b"\r\n")
    return b"".join(parts)


def _read_resp(stream) -> Any:
    line = stream.readline()
    if not line:
        raise _RedisError("Redis 连接提前关闭")
    prefix, payload = line[:1], line[1:].rstrip(b"\r\n")
    if prefix == b"+":
        return payload.decode("utf-8", "replace")
    if prefix == b"-":
        raise _RedisError(payload.decode("utf-8", "replace"))
    if prefix == b":":
        return int(payload)
    if prefix == b"$":
        length = int(payload)
        if length < 0:
            return None
        data = stream.read(length + 2)
        if len(data) < length + 2:
            raise _RedisError("Redis 响应不完整")
        return data[:length].decode("utf-8", "replace")
    if prefix == b"*":
        count = int(payload)
        if count < 0:
            return None
        return [_read_resp(stream) for _ in range(count)]
    raise _RedisError(f"无法解析的 Redis 响应: {line!r}")


def _redis_command(*args: Any, timeout: float = 1.0) -> Any:
    host = (settings.redis_host or "").strip()
    if not host:
        raise _RedisError("未配置 REDIS_HOST")
    with socket.create_connection((host, int(settings.redis_port)), timeout=timeout) as sock:
        sock.settimeout(timeout)
        stream = sock.makefile("rb")
        try:
            if settings.redis_password:
                sock.sendall(_encode_command(("AUTH", settings.redis_password)))
                _read_resp(stream)
            if int(settings.redis_db or 0):
                sock.sendall(_encode_command(("SELECT", int(settings.redis_db))))
                _read_resp(stream)
            sock.sendall(_encode_command(args))
            return _read_resp(stream)
        finally:
            stream.close()


class DailyBudget:
    def __init__(self):
        self._lock = threading.Lock()
        self._date = ""
        self._global = 0
        self._users: dict[int, int] = {}

    @staticmethod
    def _today() -> str:
        try:
            tz = ZoneInfo(settings.timezone)
        except Exception:
            tz = ZoneInfo("Asia/Shanghai")
        return datetime.now(tz).strftime("%Y-%m-%d")

    def _roll(self, today: str) -> None:
        if self._date != today:
            self._date = today
            self._global = 0
            self._users = {}

    def _try_consume_local(self, user: int, today: str, user_limit: int, global_limit: int) -> bool:
        with self._lock:
            self._roll(today)
            if self._global >= global_limit:
                return False
            if user and self._users.get(user, 0) >= user_limit:
                return False
            self._global += 1
            if user:
                self._users[user] = self._users.get(user, 0) + 1
            return True

    def _try_consume_redis(self, user: int, today: str, user_limit: int, global_limit: int) -> bool:
        global_key = f"ai:web:search:daily:{today}:global"
        user_key = f"ai:web:search:daily:{today}:user:{user}"
        result = _redis_command(
            "EVAL",
            _CONSUME_LUA,
            2,
            global_key,
            user_key,
            global_limit,
            user_limit,
            str(user),
        )
        return int(result) == 1

    def try_consume(self, user_id: int | None) -> bool:
        user = int(user_id or 0)
        today = self._today()
        user_limit = max(0, int(settings.web_user_daily_limit))
        global_limit = max(0, int(settings.web_global_daily_limit))
        if (settings.redis_host or "").strip():
            try:
                return self._try_consume_redis(user, today, user_limit, global_limit)
            except Exception as exc:
                log.warning("外网搜索配额 Redis 不可用，按超限拒绝: %s", exc)
                return False
        return self._try_consume_local(user, today, user_limit, global_limit)

    def reset(self) -> None:
        with self._lock:
            self._date = ""
            self._global = 0
            self._users = {}


budget = DailyBudget()
