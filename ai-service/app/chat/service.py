"""一轮对话编排：组装输入 → 图执行（流式/非流式）→ 落库 → done。"""
import asyncio
import json
import logging
import re
import sys
import time
import uuid

from fastapi import HTTPException
from langchain_core.messages import AIMessage, HumanMessage
from sse_starlette.sse import EventSourceResponse

from app.chat.graph import build_graph, session_thread_id, text_of
from app.chat.prompts import SYSTEM_PROMPT, current_time_text
from app.chat.schemas import ChatRequest
from app.chat.usage import (
    _add_usage,
    _estimate_tokens,
    _rejects_stream_usage,
    _usage_payload,
)
from app.core import backend
from app.core.config import settings
from app.core.events import new_event_queue, reset_event_queue
from app.core.events import events as events_var
from app.core.runtime import state
from app.core.security import Claims, current_session_id
from app.core.sse import PING_SECONDS, SSE_HEADERS, sse
from app.llm.model import build_model
from app.tools import TOOL_LABELS
from app.tools.base import new_run_context, run_context

log = logging.getLogger(__name__)

DEGRADED_STREAM_MESSAGE = "智能助手尚未配置模型密钥（DEEPSEEK_API_KEY），暂时无法对话。"
DEGRADED_CHAT_MESSAGE = "智能助手尚未配置模型密钥（DEEPSEEK_API_KEY）。"
WEB_PREFIX = "知识库暂未收录相关内容，以下信息来自网络公开资料，仅供参考，具体以平台规则为准。"
GROUNDEDNESS_WARNING = "提示：以上回答的部分内容在知识库中找不到依据，请以平台规则为准。"
_SESSION_RE = re.compile(r"^[A-Za-z0-9_-]{1,64}$")
_PAGE_TYPES = {"home": "首页", "cars": "租车列表页", "car-detail": "车辆详情页", "orders": "我的订单页"}


async def internal_post(path: str, payload: dict, timeout: float = 2.0):
    return await backend.post_json(path, payload, timeout=timeout)


_ORIG_INTERNAL_POST = internal_post
_ORIG_BUILD_MODEL = build_model
_ORIG_BUILD_GRAPH = build_graph


async def _call_internal_post(path: str, payload: dict, timeout: float = 2.0):
    """同时兼容 app.chat.service.internal_post 与 app.main.internal_post 两个补丁点。"""
    fn = internal_post
    if fn is _ORIG_INTERNAL_POST:
        main_mod = sys.modules.get("app.main")
        candidate = getattr(main_mod, "internal_post", None) if main_mod is not None else None
        if candidate is not None and candidate is not _ORIG_INTERNAL_POST:
            fn = candidate
    return await fn(path, payload, timeout=timeout)


def _resolve_builders():
    """兼容 app.main / app.chat.service 两处的 build_model / build_graph 补丁点。"""
    model_builder = build_model
    graph_builder = build_graph
    main_mod = sys.modules.get("app.main")
    if model_builder is _ORIG_BUILD_MODEL and main_mod is not None:
        candidate = getattr(main_mod, "build_model", None)
        if candidate is not None and candidate is not _ORIG_BUILD_MODEL:
            model_builder = candidate
    if graph_builder is _ORIG_BUILD_GRAPH and main_mod is not None:
        candidate = getattr(main_mod, "build_graph", None)
        if candidate is not None and candidate is not _ORIG_BUILD_GRAPH:
            graph_builder = candidate
    return model_builder, graph_builder


def _check_context(req: ChatRequest) -> None:
    compact = json.dumps(req.context or {}, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    if len(compact) > 4096:
        raise HTTPException(status_code=400, detail="context 过大")


def _page_brief(context) -> str:
    if not isinstance(context, dict) or context.get("page") not in _PAGE_TYPES:
        return ""
    brief = _PAGE_TYPES[context["page"]]
    car_id = str(context.get("carId") or "")
    if car_id.isdigit() and int(car_id) > 0:
        brief += f"，车辆 ID {int(car_id)}（可以用 get_car_detail 查询这辆车）"
    return brief


def _bounded_history(history) -> list:
    """只保留最近的有限条历史，并限制总字符数，避免非交替历史绕过轮次窗口放大成本。"""
    max_messages = max(1, int(settings.history_max_messages or 0))
    max_chars = max(1, int(settings.history_max_chars or 0))
    selected = []
    total = 0
    for item in reversed(history or []):
        if len(selected) >= max_messages:
            break
        cost = len(item.content or "")
        if selected and total + cost > max_chars:
            break
        selected.append(item)
        total += cost
    selected.reverse()
    return selected


def _graph_input(req: ChatRequest) -> dict:
    messages = []
    for item in _bounded_history(req.history):
        message_id = str(item.id) if item.id is not None else None
        message = (
            HumanMessage(content=item.content, id=message_id)
            if item.role == "user"
            else AIMessage(content=item.content, id=message_id)
        )
        messages.append(message)
    messages.append(HumanMessage(content=req.message))
    return {
        "messages": messages,
        "now": current_time_text(),
        "city_code": req.city_code if re.fullmatch(r"\d{4,12}", req.city_code or "") else "",
        "page_brief": _page_brief(req.context),
        "summary": req.summary,
        "summarized_turns": 0,
        "summary_message_id": req.summary_message_id,
        "sources": [],
        "grounded": None,
    }


def _session_prefix(user_id: int) -> str:
    return f"s_{int(user_id)}_"


def _resolve_session_id(req: ChatRequest, user_id: int) -> str:
    session_id = (req.session_id or "").strip()
    if not session_id:
        session_id = _session_prefix(user_id) + uuid.uuid4().hex[:16]
    if not _SESSION_RE.fullmatch(session_id):
        raise HTTPException(status_code=400, detail="会话标识格式不正确")
    if not session_id.startswith(_session_prefix(user_id)):
        raise HTTPException(status_code=403, detail="会话不存在或无权访问")
    return session_id


def _graph_config(user_id: int, session_id: str) -> dict:
    return {
        "configurable": {"thread_id": session_thread_id(user_id, session_id)},
        "recursion_limit": 12,
    }


def _label(name) -> str:
    return TOOL_LABELS.get(name, name)


def _prepare_run_context(req: ChatRequest) -> dict:
    ctx = new_run_context()
    ctx["history"] = [
        {"role": item.role, "content": item.content[:500]}
        for item in req.history[-8:]
    ]
    return ctx


def _default_rag() -> dict:
    return {"used": False, "rewrites": 0, "hits": 0, "kept": 0, "webFallback": False}


def _current_rag(ctx: dict | None, grounded: bool | None) -> dict:
    base = dict((ctx or {}).get("rag") or _default_rag())
    base.setdefault("used", False)
    base.setdefault("rewrites", 0)
    base.setdefault("hits", 0)
    base.setdefault("kept", 0)
    base.setdefault("webFallback", False)
    if grounded is not None:
        base["grounded"] = bool(grounded)
    else:
        base.pop("grounded", None)
    return base


def _retrieval_log_payload(
    req: ChatRequest,
    session_id: str,
    rag_log: dict,
    grounded: bool | None,
    prompt_tokens: int | None = None,
    completion_tokens: int | None = None,
) -> dict:
    payload = {
        "sessionId": session_id,
        "requestId": req.request_id or "",
        "question": str(rag_log.get("question") or req.message)[:1000],
        "rewrittenQueries": list(rag_log.get("rewrittenQueries") or []),
        "rewrites": int(rag_log.get("rewrites") or 0),
        "hits": list(rag_log.get("hits") or [])[:20],
        "keptChunkIds": list(rag_log.get("keptChunkIds") or []),
        "webFallback": bool(rag_log.get("webFallback")),
        "webSources": list(rag_log.get("webSources") or [])[:10],
        "timings": dict(rag_log.get("timings") or {}),
        "latencyMs": int(rag_log.get("latencyMs") or 0),
    }
    if prompt_tokens is not None:
        payload["promptTokens"] = int(prompt_tokens)
    if completion_tokens is not None:
        payload["completionTokens"] = int(completion_tokens)
    if grounded is not None:
        payload["grounded"] = bool(grounded)
    return payload


async def _produce_graph(graph, initial: dict, config: dict, out_queue: asyncio.Queue) -> None:
    try:
        async for mode, payload in graph.astream(
            initial, config=config, stream_mode=["messages", "updates"]
        ):
            out_queue.put_nowait(("graph", mode, payload))
    except asyncio.CancelledError:
        raise
    except Exception as exc:
        out_queue.put_nowait(("error", exc, None))
    finally:
        out_queue.put_nowait(("end", None, None))


async def chat_stream(req: ChatRequest, claims: Claims) -> EventSourceResponse:
    _check_context(req)
    session_id = _resolve_session_id(req, claims.user_id)
    current_session_id.set(session_id)
    run_ctx = _prepare_run_context(req)
    progress_q = new_event_queue()

    async def event_gen():
        events_var.set(progress_q)
        if run_context.get() is None:
            _prepare_run_context(req)
        yield sse(
            "meta",
            {"sessionId": session_id, "model": settings.model_name, "traceId": claims.trace_id},
        )
        graph = state.get("graph")
        if graph is None:
            yield sse("message", {"delta": DEGRADED_STREAM_MESSAGE})
            yield sse(
                "done",
                {
                    "tokens": 0,
                    "promptTokens": 0,
                    "completionTokens": 0,
                    "usageEstimated": False,
                    "degraded": True,
                    "rag": _default_rag(),
                },
            )
            return

        answer: list[str] = []
        usage = {"in": 0, "out": 0, "seen": False, "question": req.message}
        summary = req.summary
        summary_message_id = req.summary_message_id
        completed = False
        committed = False
        commit_failed = False
        done: dict | None = None
        grounded: bool | None = None
        prefix_sent = False
        started = time.perf_counter()
        turn_timeout = float(settings.turn_timeout_seconds or 0)
        deadline = started + turn_timeout if turn_timeout > 0 else None
        out_queue: asyncio.Queue = asyncio.Queue()
        producer: asyncio.Task | None = None

        async def commit_turn() -> None:
            await _call_internal_post(
                "/internal/ai/session-turn",
                {
                    "sessionId": session_id,
                    "requestId": req.request_id,
                    "content": "".join(answer),
                    "tokens": done["tokens"] if done else 0,
                    "elapsedMs": int((time.perf_counter() - started) * 1000),
                    "summary": summary,
                    "summaryMessageId": summary_message_id,
                },
            )

        def pop_progress() -> list:
            items = []
            while True:
                try:
                    items.append(progress_q.get_nowait())
                except asyncio.QueueEmpty:
                    break
            return items

        ctx = run_context.get() or run_ctx
        try:
            producer = asyncio.create_task(
                _produce_graph(
                    graph,
                    _graph_input(req),
                    _graph_config(claims.user_id, session_id),
                    out_queue,
                )
            )
            while True:
                if deadline is not None and time.perf_counter() >= deadline:
                    raise TimeoutError("AI 单轮对话处理超时")
                try:
                    item = out_queue.get_nowait()
                except asyncio.QueueEmpty:
                    for ev, data in pop_progress():
                        yield sse(ev, data)
                    try:
                        item = await asyncio.wait_for(out_queue.get(), timeout=0.05)
                    except asyncio.TimeoutError:
                        if producer.done() and out_queue.empty():
                            break
                        continue
                kind = item[0]
                if kind == "end":
                    break
                if kind == "error":
                    raise item[1]
                mode, payload = item[1], item[2]
                if mode == "messages":
                    chunk, meta = payload
                    node = meta.get("langgraph_node") if isinstance(meta, dict) else None
                    if node == "agent":
                        text = text_of(getattr(chunk, "content", None))
                        if text:
                            if (ctx.get("rag") or {}).get("webFallback") and not prefix_sent:
                                prefix_sent = True
                                answer.append(WEB_PREFIX)
                                yield sse("message", {"delta": WEB_PREFIX})
                            answer.append(text)
                            yield sse("message", {"delta": text})
                    elif node in ("compact", "groundedness"):
                        _add_usage(usage, chunk)
                    continue
                if not isinstance(payload, dict):
                    continue
                node_name = next(iter(payload.keys()), None)
                update = payload.get(node_name)
                if node_name != "agent":
                    for ev, data in pop_progress():
                        yield sse(ev, data)
                if node_name == "agent":
                    messages = update.get("messages", []) if isinstance(update, dict) else []
                    for message in messages:
                        _add_usage(usage, message)
                        for call in getattr(message, "tool_calls", None) or []:
                            name = call.get("name")
                            yield sse(
                                "tool",
                                {"name": name, "label": _label(name), "status": "running"},
                            )
                    for ev, data in pop_progress():
                        yield sse(ev, data)
                elif node_name == "tools":
                    messages = update.get("messages", []) if isinstance(update, dict) else []
                    for message in messages:
                        name = getattr(message, "name", None)
                        yield sse(
                            "tool",
                            {"name": name, "label": _label(name), "status": "done"},
                        )
                    sources = ctx.get("sources") or []
                    if sources:
                        yield sse("sources", sources)
                    cards = ctx.get("cards") or []
                    if cards:
                        yield sse("cards", cards)
                    for ev, data in pop_progress():
                        yield sse(ev, data)
                elif node_name == "groundedness":
                    if isinstance(update, dict) and "grounded" in update:
                        grounded = update.get("grounded")
                    for ev, data in pop_progress():
                        yield sse(ev, data)
                elif node_name == "compact":
                    if isinstance(update, dict):
                        summary = update.get("summary", summary)
                        summary_message_id = update.get("summary_message_id", summary_message_id)
                    for ev, data in pop_progress():
                        yield sse(ev, data)
                else:
                    for ev, data in pop_progress():
                        yield sse(ev, data)

            if (ctx.get("rag") or {}).get("webFallback") and not prefix_sent:
                prefix_sent = True
                answer.append(WEB_PREFIX)
                yield sse("message", {"delta": WEB_PREFIX})
            if grounded is False:
                answer.append(GROUNDEDNESS_WARNING)
                yield sse("message", {"delta": GROUNDEDNESS_WARNING})

            rag_usage = ctx.get("rag_usage") or run_ctx.get("rag_usage") or {}
            if isinstance(rag_usage, dict) and rag_usage.get("seen"):
                usage["in"] += int(rag_usage.get("in") or 0)
                usage["out"] += int(rag_usage.get("out") or 0)
                usage["seen"] = True
            rag = _current_rag(ctx, grounded)
            done = _usage_payload(usage, "".join(answer))
            done["rag"] = rag
            completed = True
            if req.request_id and answer:
                try:
                    await commit_turn()
                except Exception:
                    commit_failed = True
                    raise
                committed = True
            rag_log = ctx.get("rag_log")
            if rag_log:
                try:
                    await _call_internal_post(
                        "/internal/ai/retrieval-log",
                        _retrieval_log_payload(
                            req,
                            session_id,
                            rag_log,
                            grounded,
                            done["promptTokens"],
                            done["completionTokens"],
                        ),
                        timeout=2.0,
                    )
                except Exception as exc:
                    log.warning("检索日志回写失败 session=%s: %s", session_id, exc)
            yield sse("done", done)
        except Exception as exc:  # 模型超时/限流/工具异常/提交失败
            log.exception("对话失败 session=%s user=%s", session_id, claims.user_id)
            if settings.model_stream_usage and _rejects_stream_usage(exc):
                log.warning("模型服务商不支持 stream_options.include_usage，已关闭精确 token 统计")
                model_builder, graph_builder = _resolve_builders()
                state["graph"] = graph_builder(
                    model_builder(stream_usage=False), use_checkpointer=False
                )
            yield sse(
                "error",
                {
                    "code": "AI_ERROR",
                    "msg": "智能助手暂时无法回答，请稍后重试",
                    "detail": type(exc).__name__,
                },
            )
        finally:
            if producer is not None and not producer.done():
                producer.cancel()
            if producer is not None:
                try:
                    await asyncio.gather(producer, return_exceptions=True)
                except BaseException:
                    pass
            if (
                completed
                and not committed
                and not commit_failed
                and req.request_id
                and answer
            ):
                try:
                    await commit_turn()
                except Exception as exc:
                    log.debug("AI 会话补偿落库失败 session=%s: %s", session_id, exc)

    return EventSourceResponse(
        event_gen(),
        ping=PING_SECONDS,
        headers=SSE_HEADERS,
    )


async def chat(req: ChatRequest, claims: Claims) -> dict:
    _check_context(req)
    session_id = _resolve_session_id(req, claims.user_id)
    current_session_id.set(session_id)
    reset_event_queue()
    ctx = _prepare_run_context(req)
    graph = state.get("graph")
    if graph is None:
        return {
            "reply": DEGRADED_CHAT_MESSAGE,
            "rag": _default_rag(),
            "degraded": True,
        }
    started = time.perf_counter()
    turn_timeout = float(settings.turn_timeout_seconds or 0)
    try:
        if turn_timeout > 0:
            async with asyncio.timeout(turn_timeout):
                result = await graph.ainvoke(
                    _graph_input(req), config=_graph_config(claims.user_id, session_id)
                )
        else:
            result = await graph.ainvoke(
                _graph_input(req), config=_graph_config(claims.user_id, session_id)
            )
    except TimeoutError as exc:
        log.warning("非流式对话处理超时 session=%s user=%s", session_id, claims.user_id)
        raise HTTPException(status_code=504, detail="智能助手响应超时，请稍后重试") from exc
    except Exception as exc:
        log.exception("非流式对话失败 session=%s user=%s", session_id, claims.user_id)
        raise HTTPException(status_code=503, detail="智能助手暂时无法回答，请稍后重试") from exc
    elapsed_ms = int((time.perf_counter() - started) * 1000)
    reply = text_of(result["messages"][-1].content)
    if (ctx.get("rag") or {}).get("webFallback") and reply:
        reply = WEB_PREFIX + reply
    grounded = result.get("grounded")
    if grounded is False:
        reply = reply + GROUNDEDNESS_WARNING
    rag = _current_rag(ctx, grounded)
    sources = list(ctx.get("sources") or [])
    usage = {"in": 0, "out": 0, "seen": False, "question": req.message}
    for message in result.get("messages") or []:
        _add_usage(usage, message)
    rag_usage = ctx.get("rag_usage") or {}
    if isinstance(rag_usage, dict) and rag_usage.get("seen"):
        usage["in"] += int(rag_usage.get("in") or 0)
        usage["out"] += int(rag_usage.get("out") or 0)
        usage["seen"] = True
    done = _usage_payload(usage, reply)
    if req.request_id and reply:
        try:
            await _call_internal_post(
                "/internal/ai/session-turn",
                {
                    "sessionId": session_id,
                    "requestId": req.request_id,
                    "content": reply,
                    "tokens": done["tokens"],
                    "elapsedMs": elapsed_ms,
                    "summary": result.get("summary", req.summary),
                    "summaryMessageId": result.get(
                        "summary_message_id", req.summary_message_id
                    ),
                },
                timeout=2.0,
            )
        except Exception as exc:
            log.debug("AI 会话落库失败 session=%s: %s", session_id, exc)
    rag_log = ctx.get("rag_log")
    if rag_log:
        try:
            await _call_internal_post(
                "/internal/ai/retrieval-log",
                _retrieval_log_payload(
                    req,
                    session_id,
                    rag_log,
                    grounded,
                    done["promptTokens"],
                    done["completionTokens"],
                ),
                timeout=2.0,
            )
        except Exception as exc:
            log.debug("检索日志回写失败 session=%s: %s", session_id, exc)
    response: dict = {"reply": reply}
    if sources:
        response["sources"] = sources
    response["rag"] = rag
    return response


async def delete_session(session_id: str, claims: Claims | None = None) -> dict:
    if not _SESSION_RE.fullmatch(session_id or ""):
        raise HTTPException(status_code=400, detail="会话标识格式不正确")
    if claims is None or not session_id.startswith(_session_prefix(claims.user_id)):
        raise HTTPException(status_code=403, detail="会话不存在或无权访问")
    # 不启用 checkpointer：会话历史以 MySQL 为准，由 Go 后端负责删除。
    return {"deleted": True}
