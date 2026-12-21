"""忠实度自检：回答里的每条结论是否都能在给出的资料中找到依据。"""
import logging

from langchain_core.messages import HumanMessage, SystemMessage

from app.rag.prompts import (
    GROUNDEDNESS_SYSTEM_PROMPT,
    build_groundedness_prompt,
    parse_grounded_output,
)

log = logging.getLogger(__name__)


def _text_of(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "".join(
            block.get("text", "")
            for block in content
            if isinstance(block, dict) and isinstance(block.get("text"), str)
        )
    return ""


async def check_groundedness(llm, answer: str, materials: str) -> bool | None:
    """返回 True / False；调用或解析失败返回 None（不追加提示、不写 grounded 字段）。"""
    if llm is None:
        return None
    if not (answer or "").strip() or not (materials or "").strip():
        return None
    prompt = build_groundedness_prompt(answer, materials)
    last_error: Exception | None = None
    for attempt in range(2):
        try:
            resp = await llm.ainvoke(
                [
                    SystemMessage(content=GROUNDEDNESS_SYSTEM_PROMPT),
                    HumanMessage(content=prompt),
                ]
            )
            parsed = parse_grounded_output(_text_of(getattr(resp, "content", "")))
            if parsed is not None:
                return bool(parsed["grounded"])
            last_error = ValueError("忠实度自检输出无法解析")
        except Exception as exc:
            last_error = exc
        if attempt == 0:
            log.warning("忠实度自检失败，重试一次: %s", last_error)
    log.warning("忠实度自检失败，跳过: %s", last_error)
    return None
