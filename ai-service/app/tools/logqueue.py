"""工具日志有界队列 + 单后台任务；满则丢，不阻塞业务工具。"""
import asyncio
import json
import logging
import time

from app.core import backend
from app.core.security import current_session_id, current_token

log = logging.getLogger(__name__)

TOTAL_TOOL_LOG_CAPACITY = 256
_log_queue: asyncio.Queue | None = None
_log_worker: asyncio.Task | None = None
_log_loop: asyncio.AbstractEventLoop | None = None


def _queue() -> asyncio.Queue:
    global _log_queue, _log_worker, _log_loop
    try:
        loop = asyncio.get_running_loop()
    except RuntimeError:
        loop = None
    if _log_queue is None or _log_loop is not loop:
        # 新的 event loop（测试/离线评测多次 asyncio.run）：旧队列绑定在已关闭的 loop 上，
        # 必须重建队列与后台任务，避免 "bound to a different event loop"。
        _log_queue = asyncio.Queue(maxsize=TOTAL_TOOL_LOG_CAPACITY)
        _log_loop = loop
        _log_worker = None
    return _log_queue


async def _log_tool(name: str, args: dict, started: float, ok: bool, error: str = "") -> None:
    """单条工具日志回写；测试可替换本函数。"""
    payload = {
        "sessionId": current_session_id.get() or "unknown",
        "toolName": name,
        "args": json.dumps(args, ensure_ascii=False)[:1000],
        "success": ok,
        "costMs": int((time.perf_counter() - started) * 1000),
        "errorMsg": (error or "")[:500],
    }
    await backend.post_json("/internal/ai/tool-log", payload, timeout=2.0)


async def _worker_loop() -> None:
    queue = _queue()
    while True:
        item = await queue.get()
        try:
            if item is None:
                return
            token, session_id, name, args, started, ok, error = item
            token_ctx = current_token.set(token)
            session_ctx = current_session_id.set(session_id)
            try:
                import app.tools as tools_pkg

                writer = getattr(tools_pkg, "_log_tool", None) or _log_tool
                await writer(name, args, started, ok, error)
            finally:
                current_session_id.reset(session_ctx)
                current_token.reset(token_ctx)
        except asyncio.CancelledError:
            raise
        except Exception as exc:
            log.debug("工具日志队列处理失败: %s", exc)
        finally:
            queue.task_done()


def ensure_worker() -> None:
    global _log_worker
    try:
        loop = asyncio.get_running_loop()
    except RuntimeError:
        loop = None
    if (
        _log_worker is None
        or _log_worker.done()
        or _log_worker.get_loop() is not loop
    ):
        _log_worker = asyncio.create_task(_worker_loop(), name="ai-tool-log-writer")


def log_tool_in_background(
    name: str, args: dict, started: float, ok: bool, error: str = ""
) -> None:
    token = current_token.get()
    if not token:
        return
    queue = _queue()
    ensure_worker()
    try:
        queue.put_nowait(
            (token, current_session_id.get() or "unknown", name, args, started, ok, error)
        )
    except asyncio.QueueFull:
        log.debug("工具日志队列已满，丢弃一条观测数据 tool=%s", name)


async def flush_logs(timeout: float = 3.0) -> None:
    if _log_worker is None or _log_queue is None:
        return
    try:
        await asyncio.wait_for(_log_queue.join(), timeout=timeout)
    except asyncio.TimeoutError:
        log.warning("工具日志队列在 %ss 内未排空", timeout)


async def close() -> None:
    global _log_queue, _log_worker, _log_loop
    worker = _log_worker
    queue = _log_queue
    _log_loop = None
    if worker is not None and not worker.done():
        if queue is not None:
            try:
                queue.put_nowait(None)
            except asyncio.QueueFull:
                pass
        try:
            await asyncio.wait_for(worker, timeout=3.0)
        except asyncio.TimeoutError:
            worker.cancel()
            await asyncio.gather(worker, return_exceptions=True)
    _log_worker = None
    if queue is not None:
        while True:
            try:
                queue.get_nowait()
                queue.task_done()
            except asyncio.QueueEmpty:
                break
    _log_queue = None
