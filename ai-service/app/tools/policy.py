"""search_policy 工具：只做转发，实际检索走 19 号设计的检索子图。"""
import logging
from typing import Annotated

from langchain_core.tools import tool
from pydantic import Field

from app.rag.errors import RagUnavailable
from app.tools import base
from app.tools.base import run_context
from app.tools.logqueue import log_tool_in_background

log = logging.getLogger(__name__)

# 供测试打桩：为 None 时在调用处导入真实检索管线（避免与 app.rag.pipeline 循环导入）
run_search_pipeline = None


def _merge_sources(current: list, incoming: list) -> list:
    seen = set()
    merged = []
    for source in [*current, *incoming]:
        if source.get("type") == "KB":
            key = ("KB", source.get("docId"), tuple(source.get("chunkIds") or []))
        else:
            key = ("WEB", source.get("url"))
        if key in seen:
            continue
        seen.add(key)
        merged.append(source)
    return merged


def _merge_into_context(ctx: dict, result: dict) -> None:
    stats = result.get("rag") or {}
    if ctx.get("rag") is None:
        ctx["rag"] = dict(stats)
    else:
        old = ctx["rag"]
        old["used"] = bool(old.get("used")) or bool(stats.get("used"))
        old["rewrites"] = int(old.get("rewrites") or 0) + int(stats.get("rewrites") or 0)
        old["hits"] = int(old.get("hits") or 0) + int(stats.get("hits") or 0)
        old["kept"] = int(old.get("kept") or 0) + int(stats.get("kept") or 0)
        old["webFallback"] = bool(old.get("webFallback")) or bool(stats.get("webFallback"))
    ctx["sources"] = _merge_sources(ctx.get("sources") or [], result.get("sources") or [])
    if result.get("context"):
        ctx.setdefault("context_texts", []).append(result["context"])
    log_data = result.get("rag_log")
    if log_data:
        if ctx.get("rag_log") is None:
            ctx["rag_log"] = dict(log_data)
        else:
            old = ctx["rag_log"]
            old["rewrites"] = int(old.get("rewrites") or 0) + int(log_data.get("rewrites") or 0)
            old["rewrittenQueries"] = list(old.get("rewrittenQueries") or []) + list(
                log_data.get("rewrittenQueries") or []
            )
            old["hits"] = list(old.get("hits") or []) + list(log_data.get("hits") or [])
            old["keptChunkIds"] = list(old.get("keptChunkIds") or []) + list(
                log_data.get("keptChunkIds") or []
            )
            old["webFallback"] = bool(old.get("webFallback")) or bool(log_data.get("webFallback"))
            old["webSources"] = list(old.get("webSources") or []) + list(log_data.get("webSources") or [])
            old["timings"] = {
                k: int((old.get("timings") or {}).get(k, 0)) + int((log_data.get("timings") or {}).get(k, 0))
                for k in ("retrieveMs", "rerankMs", "gradeMs", "rewriteMs", "webMs", "totalMs")
            }
            old["latencyMs"] = int(old.get("latencyMs") or 0) + int(log_data.get("latencyMs") or 0)


@tool
async def search_policy(
    question: Annotated[str, Field(description="用户关于押金、退改、违章、保险、取还车规则的原问题")],
) -> str:
    """检索租车政策知识库（押金退还、退改规则、违章处理、保险理赔、取还车注意）。
    涉及规则、流程、条款时优先调用本工具，回答需注明资料来源。"""
    started = base.time.perf_counter()
    ok, err = False, ""
    try:
        pipeline_fn = run_search_pipeline
        if pipeline_fn is None:
            from app.rag.pipeline import run_search_pipeline as pipeline_fn

        ctx = run_context.get() or {}
        result = await pipeline_fn(
            question, history=list(ctx.get("history") or [])
        )
        ok = True
        merge_ctx = run_context.get()
        if merge_ctx is not None:
            _merge_into_context(merge_ctx, result)
        text = result.get("context") or "知识库中没有检索到相关内容。"
        return text
    except RagUnavailable as exc:
        err = str(exc)
        return "知识库暂时不可用"
    except Exception as exc:  # 检索失败不能让整轮对话报错
        log.exception("检索工具执行失败: %s", exc)
        err = str(exc)
        return "知识库暂时不可用"
    finally:
        log_tool_in_background("search_policy", {"question": question}, started, ok, err)
