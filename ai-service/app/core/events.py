"""请求级事件队列：工具 / 检索子图内部 → SSE 生成器。

队列有界；满了丢弃最旧的进度事件（进度只是提示，不能阻塞业务）。
"""
import asyncio
from contextvars import ContextVar

events: ContextVar[asyncio.Queue | None] = ContextVar("events", default=None)


def new_event_queue(maxsize: int = 256) -> asyncio.Queue:
    queue: asyncio.Queue = asyncio.Queue(maxsize=maxsize)
    events.set(queue)
    return queue


def reset_event_queue() -> None:
    events.set(None)


def emit(event: str, data: dict) -> None:
    """任何地方都能调用，非异步；没有请求队列时静默忽略。"""
    q = events.get()
    if q is None:
        return
    item = (event, data)
    try:
        q.put_nowait(item)
    except asyncio.QueueFull:
        try:
            q.get_nowait()
        except asyncio.QueueEmpty:
            pass
        try:
            q.put_nowait(item)
        except asyncio.QueueFull:
            pass
