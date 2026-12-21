"""检索子图状态定义。"""
from typing import Any, TypedDict


class RagState(TypedDict, total=False):
    question: str
    history: list
    queries: list[str]
    pending_queries: list[str]
    rewritten_queries: list[str]
    candidates: list[dict]
    reranked: list[dict]
    rerank_display: list[dict]
    grade_map: dict[int, dict]
    grades: list[dict]
    kept: list[dict]
    kept_items: list[dict]
    rewrites: int
    web: dict[str, Any] | None
    web_stage: dict[str, Any]
    web_pieces: list[dict]
    sources: list[dict]
    context_text: str
    hits: list[dict]
    timings: dict[str, int]
    started_at: float
    first_hits: int
    rerank_used: bool
    grade_used: bool
    web_fallback: bool
    selected_count: int
