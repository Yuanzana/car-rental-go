"""会话记忆：窗口、按整轮截断的摘要输入、游标推进（模块 17 原样迁移）。"""
import logging

from langchain_core.messages import AIMessage, HumanMessage, SystemMessage, ToolMessage

from app.chat.prompts import (
    SUMMARY_ITEM_CHARS,
    SUMMARY_MAX_CHARS,
    SUMMARY_PROMPT,
    SUMMARY_TOTAL_CHARS,
)
from app.core.config import settings

log = logging.getLogger(__name__)


def text_of(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "".join(
            block["text"]
            for block in content
            if isinstance(block, dict) and isinstance(block.get("text"), str)
        )
    return ""


def window_messages(messages: list, keep_turns: int | None = None) -> list:
    """发给模型的消息窗口：最近 keep_turns 轮；往轮大段工具结果替换为占位。"""
    keep = keep_turns or settings.history_turns
    dialog = [m for m in messages if not isinstance(m, SystemMessage)]
    turns = [i for i, m in enumerate(dialog) if isinstance(m, HumanMessage)]
    if len(turns) > keep:
        dialog = dialog[turns[len(turns) - keep]:]

    current = next(
        (i for i in range(len(dialog) - 1, -1, -1) if isinstance(dialog[i], HumanMessage)), 0
    )
    window = []
    for i, m in enumerate(dialog):
        if isinstance(m, ToolMessage) and i < current and len(str(m.content)) > 200:
            m = ToolMessage(
                content="（较早的工具结果已省略）",
                tool_call_id=m.tool_call_id,
                name=m.name,
            )
        window.append(m)
    return window


def turns_of(messages: list) -> int:
    return sum(isinstance(m, HumanMessage) for m in messages)


def message_id(message) -> int:
    try:
        return int(getattr(message, "id", 0) or 0)
    except (TypeError, ValueError):
        return 0


def dialogue(messages: list) -> tuple[str, int]:
    """把消息拼成摘要输入，返回（文本, 实际纳入文本的消息条数/结束下标）。"""
    spans: list[tuple[int, int]] = []
    start = 0
    for index, m in enumerate(messages):
        if isinstance(m, HumanMessage) and index > start:
            spans.append((start, index))
            start = index
    if start < len(messages):
        spans.append((start, len(messages)))

    lines: list[str] = []
    length = 0
    used = 0
    for begin, end in spans:
        turn_lines: list[str] = []
        for m in messages[begin:end]:
            line = ""
            if isinstance(m, HumanMessage):
                line = "用户：" + text_of(m.content).strip()[:SUMMARY_ITEM_CHARS]
            elif isinstance(m, AIMessage):
                text = text_of(m.content).strip()
                if text:
                    line = "助手：" + text[:SUMMARY_ITEM_CHARS]
            if line:
                turn_lines.append(line)
        extra = sum(len(line) for line in turn_lines) + max(0, len(turn_lines) - 1)
        if turn_lines and lines:
            extra += 1
        if lines and length + extra > SUMMARY_TOTAL_CHARS:
            break
        lines.extend(turn_lines)
        length += extra
        used = end
    return "\n".join(lines), used


def needs_summary(state: dict) -> bool:
    covered = state.get("summarized_turns") or 0
    return turns_of(state["messages"]) - settings.history_turns > covered


async def summarize(summarizer, previous: str, dropped: str) -> str | None:
    prompt = f"已有摘要：\n{previous or '（无）'}\n\n新增对话：\n{dropped}\n\n请输出合并后的摘要。"
    try:
        resp = await summarizer.ainvoke(
            [SystemMessage(content=SUMMARY_PROMPT), HumanMessage(content=prompt)]
        )
        text = text_of(getattr(resp, "content", None)).strip()
        return text[:SUMMARY_MAX_CHARS] or None
    except Exception as exc:
        log.warning("对话摘要生成失败，本轮不更新摘要: %s", exc)
        return None


# 兼容旧测试命名
_dialogue = dialogue
_message_id = message_id
_messages_id = message_id
_turns_of = turns_of
_summarize = summarize
_needs_summary = needs_summary
