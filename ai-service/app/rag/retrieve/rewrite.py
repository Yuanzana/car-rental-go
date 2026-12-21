"""查询改写：结合最近对话把问题改写成 1-3 个检索查询。"""
import logging

from langchain_core.messages import HumanMessage, SystemMessage

from app.rag.prompts import (
    REWRITE_SYSTEM_PROMPT,
    build_rewrite_prompt,
    parse_rewrite_output,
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


async def rewrite_queries(
    llm,
    question: str,
    history: list,
    previous_queries: list[str],
    max_queries: int = 3,
    usage_sink=None,
) -> list[str]:
    if llm is None:
        raise RuntimeError("未配置对话模型，无法改写查询")
    prompt = build_rewrite_prompt(question, history, previous_queries)
    last_error: Exception | None = None
    for attempt in range(2):
        try:
            resp = await llm.ainvoke(
                [SystemMessage(content=REWRITE_SYSTEM_PROMPT), HumanMessage(content=prompt)]
            )
            if usage_sink is not None:
                usage_sink(resp)
            parsed = parse_rewrite_output(_text_of(getattr(resp, "content", "")), max_queries=max_queries)
            if parsed:
                return parsed
            last_error = ValueError("查询改写输出无法解析")
        except Exception as exc:
            last_error = exc
        if attempt == 0:
            log.warning("查询改写失败，重试一次: %s", last_error)
    raise RuntimeError(f"查询改写失败: {last_error}")
