"""外层 LangGraph：agent ⇄ tools、groundedness、compact（不启用 checkpointer）。

会话历史以 MySQL 为准，每轮由后端通过请求体传入；图本身无状态。
"""
import logging
from typing import Annotated, TypedDict

from langchain_core.messages import AIMessage, HumanMessage, RemoveMessage, SystemMessage, ToolMessage
from langgraph.graph import END, START, StateGraph
from langgraph.graph.message import add_messages
from langgraph.prebuilt import ToolNode

from app.chat.groundedness import check_groundedness
from app.chat.memory import (
    dialogue,
    message_id,
    needs_summary,
    summarize,
    text_of,
    window_messages,
)
from app.chat.prompts import (
    SUMMARY_MAX_TOKENS,
    SUMMARY_PROMPT,
    SYSTEM_PROMPT,
    current_time_text,
    system_prompt,
)
from app.core.config import settings
from app.llm.model import build_model
from app.tools import TOOLS
from app.tools.base import run_context

log = logging.getLogger(__name__)


class ToolRoundLimitError(RuntimeError):
    """第 5 轮仍请求工具：不执行，整轮按错误处理。"""


class AgentState(TypedDict):
    messages: Annotated[list, add_messages]
    now: str
    city_code: str
    page_brief: str
    summary: str
    summarized_turns: int
    summary_message_id: int
    sources: list
    grounded: bool | None


def session_thread_id(user_id: int, session_id: str) -> str:
    return f"user:{user_id}:session:{session_id}"


def _tool_rounds(messages: list) -> int:
    count = 0
    for message in messages:
        if isinstance(message, AIMessage) and getattr(message, "tool_calls", None):
            count += 1
    return count


def build_graph(model=None, checkpointer=None, use_checkpointer: bool = False, rag=None):
    model = model or build_model()
    if model is None:
        return None
    llm = model.bind_tools(TOOLS)
    try:
        summarizer = model.bind(max_tokens=SUMMARY_MAX_TOKENS)
    except Exception:
        summarizer = model

    async def agent_node(state: AgentState):
        response = await llm.ainvoke(
            [SystemMessage(content=system_prompt(state)), *window_messages(state["messages"])]
        )
        if getattr(response, "tool_calls", None) and _tool_rounds(state["messages"]) >= 4:
            raise ToolRoundLimitError("工具调用轮数超过上限")
        ctx = run_context.get() or {}
        return {"messages": [response], "sources": list(ctx.get("sources") or [])}

    async def groundedness_node(state: AgentState):
        if not settings.groundedness_enabled or not state.get("sources"):
            return {"grounded": None}
        answer = ""
        for message in reversed(state["messages"]):
            if isinstance(message, AIMessage):
                text = text_of(message.content).strip()
                if text:
                    answer = text
                    break
        ctx = run_context.get() or {}
        materials = "\n\n".join(str(x) for x in (ctx.get("context_texts") or []) if x)
        result = await check_groundedness(model, answer, materials)
        return {"grounded": result}

    async def compact_node(state: AgentState):
        messages = state["messages"]
        turns = [i for i, m in enumerate(messages) if isinstance(m, HumanMessage)]
        covered = state.get("summarized_turns") or 0
        upto = len(turns) - settings.history_turns
        if upto <= covered:
            return None
        candidates = messages[turns[covered]:turns[upto]]
        dropped, used = dialogue(candidates)
        if used:
            summarized = candidates[:used]
            summary = await summarize(summarizer, state.get("summary") or "", dropped)
            if summary is None:
                return None
        else:
            summarized = candidates
            summary = None
        keep_from = turns[covered] + len(summarized)
        removed = messages[:keep_from]
        removals = [
            RemoveMessage(id=m.id) for m in removed if getattr(m, "id", None)
        ]
        cursor = max(
            [state.get("summary_message_id") or 0]
            + [message_id(m) for m in summarized if message_id(m) > 0]
        )
        return {
            "summary": summary or (state.get("summary") or ""),
            "summarized_turns": 0,
            "summary_message_id": cursor,
            "messages": removals,
        }

    def route(state: AgentState):
        last = state["messages"][-1]
        if getattr(last, "tool_calls", None):
            return "tools"
        if state.get("sources"):
            return "groundedness"
        return "compact" if needs_summary(state) else END

    def route_after_check(state: AgentState):
        return "compact" if needs_summary(state) else END

    graph = StateGraph(AgentState)
    graph.add_node("agent", agent_node)
    graph.add_node("tools", ToolNode(TOOLS))
    graph.add_node("groundedness", groundedness_node)
    graph.add_node("compact", compact_node)
    graph.add_edge(START, "agent")
    graph.add_conditional_edges(
        "agent",
        route,
        {"tools": "tools", "groundedness": "groundedness", "compact": "compact", END: END},
    )
    graph.add_edge("tools", "agent")
    graph.add_conditional_edges(
        "groundedness", route_after_check, {"compact": "compact", END: END}
    )
    graph.add_edge("compact", END)
    compile_checkpointer = checkpointer if (use_checkpointer or checkpointer is not None) else None
    return graph.compile(checkpointer=compile_checkpointer)


__all__ = [
    "AgentState",
    "SYSTEM_PROMPT",
    "SUMMARY_PROMPT",
    "ToolRoundLimitError",
    "build_graph",
    "current_time_text",
    "session_thread_id",
    "system_prompt",
    "text_of",
    "window_messages",
]
