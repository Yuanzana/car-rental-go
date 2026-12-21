import asyncio

from app.core.events import emit, events, new_event_queue, reset_event_queue


def test_事件队列有界_满了丢弃最旧进度():
    async def scenario():
        queue = asyncio.Queue(maxsize=2)
        token = events.set(queue)
        try:
            emit("retrieval", {"stage": "retrieve"})
            emit("retrieval", {"stage": "rerank"})
            emit("retrieval", {"stage": "grade"})
            items = [queue.get_nowait(), queue.get_nowait()]
            return items
        finally:
            events.reset(token)

    items = asyncio.run(scenario())
    assert [data["stage"] for _, data in items] == ["rerank", "grade"]


def test_没有请求队列时忽略事件():
    token = events.set(None)
    try:
        emit("retrieval", {"stage": "retrieve"})
    finally:
        events.reset(token)


def test_new_event_queue设置当前队列():
    async def scenario():
        queue = new_event_queue(maxsize=4)
        emit("retrieval", {"stage": "retrieve"})
        item = queue.get_nowait()
        reset_event_queue()
        return item

    assert asyncio.run(scenario()) == ("retrieval", {"stage": "retrieve"})
