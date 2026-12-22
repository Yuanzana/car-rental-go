"""检索子图（模块 19 §3.2）：检索 → 重排 → 打分 → 改写/外网 → 整理。

使用 LangGraph StateGraph 表达分支与循环；子图在 search_policy 工具内以独立
recursion_limit 调用，不占外层对话图的步数预算。
"""
import asyncio
import logging
import time
from dataclasses import dataclass, field
from datetime import datetime
from typing import Any
from zoneinfo import ZoneInfo

from langgraph.graph import END, START, StateGraph

from app.core import backend
from app.core.config import settings
from app.core.events import emit
from app.core.runtime import state as runtime_state
from app.core.security import current_user_id
from app.rag import embed as embed_mod
from app.rag.errors import RagUnavailable
from app.rag.prompts import build_groundedness_prompt  # noqa: F401  (对外导出提示词入口)
from app.rag.retrieve import assemble as assemble_mod
from app.rag.retrieve import grade as grade_mod
from app.rag.retrieve import hybrid as hybrid_mod
from app.rag.retrieve import rerank as rerank_mod
from app.rag.retrieve import rewrite as rewrite_mod
from app.rag.state import RagState
from app.rag.store import milvus_client as store_mod
from app.rag.web import budget as budget_mod
from app.rag.web import fetcher as fetcher_mod
from app.rag.web import provider as provider_mod
from app.tools.base import run_context

log = logging.getLogger(__name__)

_TIMING_KEYS = ("retrieveMs", "rerankMs", "gradeMs", "rewriteMs", "webMs", "totalMs")
_WEB_KEEP_LIMIT = 6


def get_store():
    return store_mod.get_store()


def get_embedder_or_none():
    if not embed_mod.embedding_configured():
        return None
    try:
        return embed_mod.get_embedder()
    except RagUnavailable:
        return None


def get_reranker():
    return rerank_mod.get_reranker()


def get_web_provider():
    return provider_mod.build_web_provider()


async def fetch_web_result(result):
    return await fetcher_mod.enrich_web_result(result)


def web_budget_consume(user_id: int) -> bool:
    return budget_mod.budget.try_consume(user_id)


def _now_text() -> str:
    try:
        tz = ZoneInfo(settings.timezone)
    except Exception:
        tz = ZoneInfo("Asia/Shanghai")
    return datetime.now(tz).strftime("%Y-%m-%d %H:%M")


def _text_of_langchain(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "".join(
            block.get("text", "")
            for block in content
            if isinstance(block, dict) and isinstance(block.get("text"), str)
        )
    return ""


@dataclass
class PipelineContext:
    llm: Any = None
    store: Any = None
    embedder: Any = None
    reranker: Any = None
    web_provider: Any = None
    allow_web: bool = True
    user_id: int = 0
    limit_top: int | None = None
    embed_failed: bool = field(default=False)


def _add_ms(timings: dict, key: str, ms: int) -> dict:
    out = dict(timings or {k: 0 for k in _TIMING_KEYS})
    for k in _TIMING_KEYS:
        out.setdefault(k, 0)
    out[key] = int(out.get(key, 0) or 0) + int(ms)
    return out


def initial_state(question: str, history: list | None = None) -> dict:
    return {
        "question": question,
        "history": list(history or []),
        "queries": [],
        "pending_queries": [question],
        "rewritten_queries": [],
        "candidates": [],
        "reranked": [],
        "rerank_display": [],
        "grade_map": {},
        "grades": [],
        "kept": [],
        "kept_items": [],
        "rewrites": 0,
        "web": None,
        "web_stage": {"used": False, "results": []},
        "web_pieces": [],
        "sources": [],
        "context_text": "",
        "hits": [],
        "timings": {k: 0 for k in _TIMING_KEYS},
        "started_at": time.perf_counter(),
        "first_hits": 0,
        "rerank_used": False,
        "grade_used": False,
        "web_fallback": False,
        "selected_count": 0,
    }


def _web_available(ctx: PipelineContext) -> bool:
    return (
        ctx.allow_web
        and ctx.web_provider is not None
        and provider_mod.provider_available(ctx.web_provider)
    )


def _merge_reranked(old: list[dict], new: list[dict]) -> list[dict]:
    order: list[int] = []
    mapping: dict[int, dict] = {}
    for item in old or []:
        cid = int(item["chunkId"])
        if cid not in mapping:
            order.append(cid)
        mapping[cid] = dict(item)
    for item in new or []:
        cid = int(item["chunkId"])
        if cid not in mapping:
            order.append(cid)
            mapping[cid] = dict(item)
            continue
        merged = dict(mapping[cid])
        previous_grade = merged.get("grade")
        previous_reason = merged.get("gradeReason")
        merged.update(item)
        if previous_grade and not merged.get("grade"):
            merged["grade"] = previous_grade
            merged["gradeReason"] = previous_reason
        mapping[cid] = merged
    return [mapping[cid] for cid in order]


def _merge_display(old: list[dict], new: list[dict]) -> list[dict]:
    seen = {int(c["chunkId"]) for c in old or []}
    out = [dict(c) for c in old or []]
    for c in new or []:
        cid = int(c["chunkId"])
        if cid in seen:
            continue
        seen.add(cid)
        out.append(dict(c))
    return out


def _merge_grade_display(old: list[dict], new_items: list[dict]) -> list[dict]:
    order: list[int] = []
    mapping: dict[int, dict] = {}
    for item in old or []:
        cid = int(item["chunkId"])
        if cid not in mapping:
            order.append(cid)
        mapping[cid] = dict(item)
    for item in new_items or []:
        cid = int(item["chunkId"])
        if cid not in mapping:
            order.append(cid)
        mapping[cid] = {
            "chunkId": cid,
            "grade": item.get("grade"),
            "reason": item.get("reason") or item.get("gradeReason") or "",
        }
    return [mapping[cid] for cid in order]


def _record_llm_usage(message) -> None:
    meta = getattr(message, "usage_metadata", None)
    if not isinstance(meta, dict):
        return
    ctx = run_context.get()
    if ctx is None:
        return
    sink = ctx.setdefault("rag_usage", {"in": 0, "out": 0, "seen": False})
    sink["in"] = int(sink.get("in") or 0) + int(meta.get("input_tokens") or 0)
    sink["out"] = int(sink.get("out") or 0) + int(meta.get("output_tokens") or 0)
    sink["seen"] = True


async def _fetch_parents(parent_ids: list[int]) -> dict[int, dict]:
    ids = [int(i) for i in parent_ids if i is not None][:50]
    if not ids:
        return {}
    try:
        rows = await backend.get_json(
            "/internal/kb/chunks",
            params={"ids": ",".join(str(i) for i in ids)},
            timeout=8.0,
        )
    except Exception as exc:
        log.warning("C1 取父块失败，使用子块正文: %s", exc)
        return {}
    result: dict[int, dict] = {}
    for row in rows or []:
        if isinstance(row, dict) and row.get("chunkId") is not None:
            result[int(row["chunkId"])] = row
    return result


def _split_web_text(text: str, limit: int = 800) -> list[str]:
    pieces: list[str] = []
    current = ""
    for raw_line in (text or "").splitlines():
        line = raw_line.strip()
        if not line:
            if current:
                pieces.append(current)
                current = ""
            continue
        if len(line) > limit:
            if current:
                pieces.append(current)
                current = ""
            for start in range(0, len(line), limit):
                part = line[start:start + limit].strip()
                if part:
                    pieces.append(part)
            continue
        if current and len(current) + 1 + len(line) > limit:
            pieces.append(current)
            current = line
        else:
            current = f"{current}\n{line}".strip() if current else line
    if current:
        pieces.append(current)
    return pieces


def _web_attr(result, name: str, default=""):
    if isinstance(result, dict):
        return result.get(name, default)
    return getattr(result, name, default)


def build_rag_graph(ctx: PipelineContext):
    async def retrieve_node(state: RagState) -> dict:
        pending = list(state.get("pending_queries") or [])
        if not pending:
            # 改写失败 / 没有新查询：不再重复检索
            return {"pending_queries": []}
        executed = set(state.get("queries") or [])
        queries = [q for q in pending if q and q not in executed]
        if not queries:
            return {"pending_queries": []}
        is_first_round = not state.get("queries")
        t0 = time.perf_counter()
        vectors = None
        if ctx.embedder is not None and not ctx.embed_failed:
            try:
                vectors = await ctx.embedder.embed(queries)
            except Exception as exc:
                log.warning("问题向量化失败，退化为关键词检索: %s", exc)
                ctx.embed_failed = True
                vectors = None
        raw = await hybrid_mod.hybrid_retrieve(
            queries,
            vectors,
            ctx.store,
            dense_top=settings.rag_dense_top,
            sparse_top=settings.rag_sparse_top,
            fused_top=settings.rag_fused_top,
        )
        enriched = await hybrid_mod.enrich_candidates(raw)
        retrieve_ms = int((time.perf_counter() - t0) * 1000)
        timings = _add_ms(state.get("timings") or {}, "retrieveMs", retrieve_ms)
        emit("retrieval", {"stage": "retrieve", "message": "正在检索知识库", "hits": len(enriched)})

        t_rerank = time.perf_counter()
        reranked_out = None
        rerank_used = False
        if settings.rag_rerank_enabled and ctx.reranker is not None and enriched:
            try:
                reranked_out = await ctx.reranker.rerank(
                    state["question"], enriched, ctx.limit_top or settings.rag_rerank_top
                )
                if reranked_out:
                    limit = ctx.limit_top or settings.rag_rerank_top
                    reranked_out = list(reranked_out[:limit])
                    rerank_used = True
            except Exception as exc:
                log.warning("重排失败，跳过重排: %s", exc)
                reranked_out = None
        if not reranked_out:
            reranked_out = [
                dict(c, rerankRank=None, rerankScore=None)
                for c in enriched[: (ctx.limit_top or settings.rag_rerank_top)]
            ]
        rerank_ms = int((time.perf_counter() - t_rerank) * 1000)
        timings = _add_ms(timings, "rerankMs", rerank_ms)
        emit("retrieval", {"stage": "rerank", "message": "正在精排候选内容", "hits": len(reranked_out)})

        reranked = _merge_reranked(state.get("reranked") or [], reranked_out)
        rerank_display = state.get("rerank_display") or []
        if rerank_used:
            new_display = [
                {
                    "chunkId": int(c["chunkId"]),
                    "fusedRank": c.get("fusedRank"),
                    "rerankRank": c.get("rerankRank"),
                    "rerankScore": c.get("rerankScore"),
                }
                for c in reranked_out
            ]
            rerank_display = _merge_display(rerank_display, new_display)
        return {
            "queries": list(state.get("queries") or []) + queries,
            "pending_queries": [],
            "candidates": _merge_display(state.get("candidates") or [], enriched),
            "reranked": reranked,
            "rerank_display": rerank_display,
            "first_hits": len(enriched) if is_first_round else int(state.get("first_hits") or 0),
            "rerank_used": bool(state.get("rerank_used")) or rerank_used,
            "timings": timings,
        }

    async def grade_node(state: RagState) -> dict:
        t0 = time.perf_counter()
        reranked = [dict(c) for c in (state.get("reranked") or [])]
        grade_map = dict(state.get("grade_map") or {})
        grade_display = list(state.get("grades") or [])
        ungraded = [c for c in reranked if not c.get("grade")]
        new_display: list[dict] = []
        if ungraded:
            if not settings.rag_grade_enabled:
                for cand in ungraded:
                    grade_map[int(cand["chunkId"])] = {
                        "grade": "partial",
                        "reason": "相关性判断已关闭",
                    }
            else:
                results = None
                if ctx.llm is not None:
                    try:
                        results = await grade_mod.grade_candidates(
                            ctx.llm, state["question"], ungraded, usage_sink=_record_llm_usage
                        )
                    except Exception as exc:
                        log.warning("相关性打分失败，按部分相关处理: %s", exc)
                if results is None:
                    results = [
                        {
                            "chunkId": int(c["chunkId"]),
                            "grade": "partial",
                            "reason": "相关性判断失败，按部分相关处理",
                        }
                        for c in ungraded
                    ]
                for item in results:
                    cid = int(item["chunkId"])
                    grade_map[cid] = {
                        "grade": item.get("grade") or "partial",
                        "reason": item.get("reason") or "",
                    }
                    new_display.append(
                        {
                            "chunkId": cid,
                            "grade": item.get("grade") or "partial",
                            "reason": item.get("reason") or "",
                        }
                    )
                grade_display = _merge_grade_display(grade_display, new_display)
        for cand in reranked:
            cid = int(cand["chunkId"])
            info = grade_map.get(cid)
            cand["grade"] = info.get("grade") if info else cand.get("grade")
            cand["gradeReason"] = info.get("reason") if info else cand.get("gradeReason")
        kept = [c for c in reranked if c.get("grade") in ("relevant", "partial")]
        elapsed = int((time.perf_counter() - t0) * 1000)
        timings = _add_ms(state.get("timings") or {}, "gradeMs", elapsed)
        emit("retrieval", {"stage": "grade", "message": "正在判断内容是否相关", "kept": len(kept)})
        return {
            "reranked": reranked,
            "grade_map": grade_map,
            "grades": grade_display if settings.rag_grade_enabled else [],
            "kept": kept,
            "grade_used": bool(settings.rag_grade_enabled),
            "timings": timings,
        }

    async def rewrite_node(state: RagState) -> dict:
        t0 = time.perf_counter()
        previous = list(state.get("queries") or [])
        new_queries: list[str] = []
        if ctx.llm is not None:
            try:
                parsed = await rewrite_mod.rewrite_queries(
                    ctx.llm,
                    state["question"],
                    list(state.get("history") or []),
                    previous,
                    usage_sink=_record_llm_usage,
                )
                new_queries = [q for q in parsed if q and q not in previous]
            except Exception as exc:
                log.warning("查询改写失败: %s", exc)
                new_queries = []
        elapsed = int((time.perf_counter() - t0) * 1000)
        timings = _add_ms(state.get("timings") or {}, "rewriteMs", elapsed)
        for query in new_queries:
            emit(
                "retrieval",
                {
                    "stage": "rewrite",
                    "message": "没有找到直接相关的内容，换个说法再查一次",
                    "query": query,
                },
            )
        return {
            "rewrites": int(state.get("rewrites") or 0) + 1,
            "pending_queries": new_queries,
            "rewritten_queries": list(state.get("rewritten_queries") or []) + new_queries,
            "timings": timings,
        }

    async def web_fallback_node(state: RagState) -> dict:
        t0 = time.perf_counter()
        empty_stage = {"used": False, "results": []}
        if not _web_available(ctx):
            return {"web_stage": empty_stage, "web_pieces": [], "web_fallback": False}
        if not await asyncio.to_thread(web_budget_consume, ctx.user_id):
            log.info("外网搜索超出每日限额，跳过兜底")
            return {"web_stage": empty_stage, "web_pieces": [], "web_fallback": False}
        emit("retrieval", {"stage": "web", "message": "知识库暂未收录，正在查找网络公开资料"})
        question = state["question"]
        search_queries = [question]
        rewritten = list(state.get("rewritten_queries") or [])
        if rewritten:
            search_queries.append(rewritten[-1])
        search_results: list[Any] = []
        for query in search_queries:
            try:
                found = await ctx.web_provider.search(query, settings.web_search_top_k)
            except Exception as exc:
                log.warning("外网搜索失败: %s", exc)
                found = []
            if found:
                search_results = list(found)
                break
        dedup: list[Any] = []
        seen_urls = set()
        for item in search_results:
            url = str(_web_attr(item, "url", "") or "")
            if not url or url in seen_urls:
                continue
            seen_urls.add(url)
            dedup.append(item)
        stage_results = [
            {
                "title": str(_web_attr(item, "title", "") or ""),
                "url": str(_web_attr(item, "url", "") or ""),
                "site": str(_web_attr(item, "site", "") or ""),
                "snippet": str(_web_attr(item, "snippet", "") or "")[:300],
            }
            for item in dedup
        ]
        top_n = max(0, int(settings.web_fetch_top_n))
        fetched: list[Any] = []
        if top_n:
            async def _fetch_one(item):
                try:
                    out = await fetch_web_result(item)
                    return out if out is not None else item
                except Exception as exc:
                    log.debug("网页正文抓取失败: %s", exc)
                    return item

            fetched = list(
                await asyncio.gather(*[_fetch_one(item) for item in dedup[:top_n]])
            )
        fetched_at = _now_text()
        pieces: list[dict] = []
        for item in fetched:
            title = str(_web_attr(item, "title", "") or "")
            url = str(_web_attr(item, "url", "") or "")
            site = str(_web_attr(item, "site", "") or "")
            snippet = str(_web_attr(item, "snippet", "") or "")
            content = _web_attr(item, "content", None)
            texts: list[str] = []
            if content:
                texts.extend(_split_web_text(str(content), 800))
            elif snippet:
                texts.append(snippet[:800])
            for text in texts:
                if not str(text).strip():
                    continue
                pieces.append(
                    {
                        "title": title,
                        "url": url,
                        "site": site,
                        "snippet": snippet,
                        "text": text,
                        "fetched_at": fetched_at,
                        "_order": len(pieces),
                    }
                )
        kept_pieces: list[dict] = []
        if pieces:
            if settings.rag_grade_enabled and ctx.llm is not None:
                candidates = [
                    {
                        "chunkId": idx + 1,
                        "text": piece["text"],
                        "title": piece["title"],
                        "sectionPath": piece["site"],
                    }
                    for idx, piece in enumerate(pieces)
                ]
                grade_map: dict[int, str] = {}
                try:
                    results = await grade_mod.grade_candidates(
                        ctx.llm, question, candidates, usage_sink=_record_llm_usage
                    )
                    for item in results:
                        grade_map[int(item["chunkId"])] = item.get("grade") or "partial"
                except Exception as exc:
                    log.warning("外网资料打分失败，保守保留: %s", exc)
                    grade_map = {}
                if grade_map:
                    for idx, piece in enumerate(pieces):
                        grade = grade_map.get(idx + 1, "partial")
                        if grade in ("relevant", "partial"):
                            kept_pieces.append(dict(piece, grade=grade))
                    kept_pieces.sort(
                        key=lambda p: (
                            0 if p.get("grade") == "relevant" else 1,
                            int(p.get("_order") or 0),
                        )
                    )
                else:
                    kept_pieces = [dict(p, grade="partial") for p in pieces]
            else:
                kept_pieces = [dict(p, grade="partial") for p in pieces]
        kept_pieces = kept_pieces[:_WEB_KEEP_LIMIT]
        elapsed = int((time.perf_counter() - t0) * 1000)
        timings = _add_ms(state.get("timings") or {}, "webMs", elapsed)
        return {
            "web_stage": {"used": True, "results": stage_results},
            "web_pieces": kept_pieces,
            "web_fallback": bool(kept_pieces),
            "web": {"used": True, "results": stage_results},
            "timings": timings,
        }

    async def assemble_node(state: RagState) -> dict:
        t0 = time.perf_counter()
        timings = dict(state.get("timings") or {})
        for k in _TIMING_KEYS:
            timings.setdefault(k, 0)
        if state.get("kept"):
            parent_ids = [
                int(c["parentId"])
                for c in state["kept"]
                if c.get("parentId") is not None
            ]
            parents = await _fetch_parents(sorted(set(parent_ids)))
            assembled = assemble_mod.assemble_kb(
                state["kept"], parents, settings.rag_context_chars
            )
            emit(
                "retrieval",
                {
                    "stage": "assemble",
                    "message": f"已整理出 {len(assembled['sources'])} 条相关内容",
                },
            )
            timings["totalMs"] = int((time.perf_counter() - float(state["started_at"])) * 1000)
            return {
                "context_text": assembled["context"],
                "sources": assembled["sources"],
                "hits": assembled["hits"],
                "kept_items": assembled["kept_items"],
                "selected_count": assembled["selected_count"],
                "timings": timings,
            }
        if state.get("web_pieces"):
            assembled = assemble_mod.assemble_web(
                state["web_pieces"], settings.rag_context_chars
            )
            emit(
                "retrieval",
                {
                    "stage": "assemble",
                    "message": f"已整理出 {len(assembled['sources'])} 条相关内容",
                },
            )
            timings["totalMs"] = int((time.perf_counter() - float(state["started_at"])) * 1000)
            return {
                "context_text": assembled["context"],
                "sources": assembled["sources"],
                "hits": assembled["hits"],
                "kept_items": [],
                "selected_count": assembled["selected_count"],
                "timings": timings,
            }
        emit("retrieval", {"stage": "assemble", "message": "已整理出 0 条相关内容"})
        timings["totalMs"] = int((time.perf_counter() - float(state["started_at"])) * 1000)
        return {
            "context_text": "",
            "sources": [],
            "hits": [],
            "kept_items": [],
            "selected_count": 0,
            "timings": timings,
        }

    def route_after_grade(state: RagState) -> str:
        if state.get("kept"):
            return "assemble"
        if int(state.get("rewrites") or 0) < settings.rag_rewrite_max:
            return "rewrite"
        if _web_available(ctx):
            return "web_fallback"
        return "assemble"

    graph = StateGraph(RagState)
    graph.add_node("retrieve", retrieve_node)
    graph.add_node("grade", grade_node)
    graph.add_node("rewrite", rewrite_node)
    graph.add_node("web_fallback", web_fallback_node)
    graph.add_node("assemble", assemble_node)
    graph.add_edge(START, "retrieve")
    graph.add_edge("retrieve", "grade")
    graph.add_conditional_edges(
        "grade",
        route_after_grade,
        {"rewrite": "rewrite", "web_fallback": "web_fallback", "assemble": "assemble"},
    )
    graph.add_edge("rewrite", "retrieve")
    graph.add_edge("web_fallback", "assemble")
    graph.add_edge("assemble", END)
    return graph.compile()


def _candidate_public(cand: dict) -> dict:
    return {
        "chunkId": int(cand.get("chunkId") or 0),
        "docId": int(cand.get("docId") or 0),
        "title": cand.get("title") or "",
        "sectionPath": cand.get("sectionPath"),
        "denseRank": cand.get("denseRank"),
        "sparseRank": cand.get("sparseRank"),
        "fusedRank": cand.get("fusedRank"),
        "fusedScore": round(float(cand.get("fusedScore") or 0.0), 6),
    }


def build_result(final: dict, question: str) -> dict:
    timings = {k: int((final.get("timings") or {}).get(k, 0) or 0) for k in _TIMING_KEYS}
    candidates = final.get("candidates") or []
    reranked = final.get("reranked") or []
    reranked_map = {int(c["chunkId"]): c for c in reranked}
    grade_map = final.get("grade_map") or {}
    rerank_results = []
    if final.get("rerank_used"):
        for item in final.get("rerank_display") or []:
            rerank_results.append(
                {
                    "chunkId": int(item["chunkId"]),
                    "fusedRank": item.get("fusedRank"),
                    "rerankRank": item.get("rerankRank"),
                    "rerankScore": item.get("rerankScore"),
                }
            )
    grade_results = [
        {
            "chunkId": int(item["chunkId"]),
            "grade": item.get("grade"),
            "reason": item.get("reason") or "",
        }
        for item in (final.get("grades") or [])
    ]
    web_stage = final.get("web_stage") or {"used": False, "results": []}
    sources = final.get("sources") or []
    kept_items = final.get("kept_items") or []
    web_fallback = bool(final.get("web_fallback"))
    stages = {
        "queries": list(final.get("queries") or []),
        "retrieval": {
            "denseTop": settings.rag_dense_top,
            "sparseTop": settings.rag_sparse_top,
            "fusedTop": settings.rag_fused_top,
            "candidates": [_candidate_public(c) for c in candidates],
        },
        "rerank": {
            "used": bool(final.get("rerank_used")),
            "model": settings.rerank_model,
            "results": rerank_results,
        },
        "grade": {
            "used": bool(final.get("grade_used")),
            "results": grade_results,
        },
        "web": {
            "used": bool(web_stage.get("used")),
            "results": list(web_stage.get("results") or []),
        },
        "timings": timings,
    }
    selected = int(final.get("selected_count") or len(kept_items) or 0)
    rag_stats = {
        "used": bool(sources),
        "rewrites": int(final.get("rewrites") or 0),
        "hits": int(final.get("first_hits") or 0),
        "kept": selected,
        "webFallback": web_fallback,
    }
    trails = []
    for cand in candidates[:20]:
        cid = int(cand.get("chunkId") or 0)
        reranked_item = reranked_map.get(cid) or {}
        grade_info = grade_map.get(cid) or {}
        trails.append(
            {
                "chunkId": cid,
                "docId": int(cand.get("docId") or 0),
                "denseRank": cand.get("denseRank"),
                "sparseRank": cand.get("sparseRank"),
                "fusedRank": cand.get("fusedRank"),
                "rerankScore": reranked_item.get("rerankScore"),
                "grade": grade_info.get("grade"),
            }
        )
    web_sources = [
        {"title": s.get("title") or "", "url": s.get("url") or "", "site": s.get("site") or ""}
        for s in sources
        if s.get("type") == "WEB"
    ][:10]
    rag_log = {
        "question": question,
        "rewrittenQueries": list(final.get("rewritten_queries") or []),
        "rewrites": int(final.get("rewrites") or 0),
        "hits": trails,
        "keptChunkIds": [int(item["chunkId"]) for item in kept_items],
        "webFallback": web_fallback,
        "webSources": web_sources,
        "timings": timings,
        "latencyMs": timings["totalMs"],
    }
    return {
        "context": final.get("context_text") or "",
        "sources": sources,
        "hits": final.get("hits") or [],
        "kept": kept_items,
        "rag": rag_stats,
        "stages": stages,
        "timings": timings,
        "rag_log": rag_log,
        "contextChars": len(final.get("context_text") or ""),
    }


async def run_search_pipeline(
    question: str,
    history: list | None = None,
    *,
    model: Any = ...,
    store=None,
    embedder: Any = ...,
    reranker: Any = ...,
    web_provider: Any = ...,
    allow_web: bool = True,
    user_id: int | None = None,
    top_k: int | None = None,
) -> dict:
    if model is ...:
        model = runtime_state.get("model")
    if store is None:
        store = get_store()
    if embedder is ...:
        embedder = get_embedder_or_none()
    if reranker is ...:
        reranker = get_reranker()
    if web_provider is ...:
        web_provider = get_web_provider()
    if user_id is None:
        user_id = current_user_id.get() or 0
    ctx = PipelineContext(
        llm=model,
        store=store,
        embedder=embedder,
        reranker=reranker,
        web_provider=web_provider,
        allow_web=allow_web,
        user_id=user_id,
        limit_top=top_k,
    )
    graph = build_rag_graph(ctx)
    final = await graph.ainvoke(initial_state(question, history), config={"recursion_limit": 16})
    return build_result(final, question)
