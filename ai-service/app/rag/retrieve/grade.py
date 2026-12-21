"""相关性打分：一次模型调用判断一批候选。"""
import logging

from langchain_core.messages import HumanMessage, SystemMessage

from app.rag.prompts import (
    GRADE_SYSTEM_PROMPT,
    build_grade_prompt,
    parse_grade_output,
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


async def grade_candidates(llm, question: str, candidates: list[dict], usage_sink=None) -> list[dict]:
    """返回 [{"chunkId": id, "grade": "...", "reason": "..."}]；失败抛异常由调用方兜底。"""
    if not candidates:
        return []
    if llm is None:
        raise RuntimeError("未配置对话模型，无法判断相关性")
    index_to_chunk = {idx: int(c["chunkId"]) for idx, c in enumerate(candidates, start=1)}
    prompt = build_grade_prompt(question, candidates)
    last_error: Exception | None = None
    for attempt in range(2):
        try:
            resp = await llm.ainvoke(
                [SystemMessage(content=GRADE_SYSTEM_PROMPT), HumanMessage(content=prompt)]
            )
            if usage_sink is not None:
                usage_sink(resp)
            parsed = parse_grade_output(_text_of(getattr(resp, "content", "")), index_to_chunk)
            if parsed:
                results = []
                for chunk_id in index_to_chunk.values():
                    info = parsed.get(chunk_id)
                    if info is None:
                        info = {"grade": "partial", "reason": "模型未返回该候选的判定，按部分相关处理"}
                    results.append(
                        {"chunkId": chunk_id, "grade": info["grade"], "reason": info["reason"]}
                    )
                return results
            last_error = ValueError("相关性打分输出无法解析")
        except Exception as exc:
            last_error = exc
        if attempt == 0:
            log.warning("相关性打分失败，重试一次: %s", last_error)
    raise RuntimeError(f"相关性打分失败: {last_error}")
