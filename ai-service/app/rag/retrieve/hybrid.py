"""混合检索：稠密向量 + BM25 稀疏两路召回，Python 侧 RRF 融合（k=60）。"""
import logging
from datetime import date, datetime
from zoneinfo import ZoneInfo

from app.core import backend
from app.core.config import settings

log = logging.getLogger(__name__)


def rrf_fuse(
    dense_hits: list[dict],
    sparse_hits: list[dict],
    k: int = 60,
    fused_top: int = 20,
) -> list[dict]:
    """RRF 融合两路结果；某一路没召回时该路排名为空。"""
    combined: dict[int, dict] = {}
    for rank, hit in enumerate(dense_hits or [], start=1):
        chunk_id = int(hit.get("chunkId") or hit.get("chunk_id") or hit.get("id") or 0)
        if not chunk_id:
            continue
        merged = combined.setdefault(chunk_id, {})
        if not merged:
            merged.update(
                {
                    "chunkId": chunk_id,
                    "docId": int(hit.get("docId") or hit.get("doc_id") or 0),
                    "text": hit.get("text") or "",
                    "title": hit.get("title") or "",
                    "version": hit.get("version") or "",
                    "sectionPath": hit.get("sectionPath") or hit.get("section_path"),
                }
            )
        elif not merged.get("text"):
            merged["text"] = hit.get("text") or ""
        if "denseRank" not in merged:
            merged["denseRank"] = rank
            merged["_dense_score"] = float(hit.get("score") or 0.0)
    for rank, hit in enumerate(sparse_hits or [], start=1):
        chunk_id = int(hit.get("chunkId") or hit.get("chunk_id") or hit.get("id") or 0)
        if not chunk_id:
            continue
        merged = combined.setdefault(chunk_id, {})
        if not merged:
            merged.update(
                {
                    "chunkId": chunk_id,
                    "docId": int(hit.get("docId") or hit.get("doc_id") or 0),
                    "text": hit.get("text") or "",
                    "title": hit.get("title") or "",
                    "version": hit.get("version") or "",
                    "sectionPath": hit.get("sectionPath") or hit.get("section_path"),
                }
            )
        elif not merged.get("text"):
            merged["text"] = hit.get("text") or ""
        if "sparseRank" not in merged:
            merged["sparseRank"] = rank
            merged["_sparse_score"] = float(hit.get("score") or 0.0)

    ranked: list[dict] = []
    for item in combined.values():
        item.setdefault("denseRank", None)
        item.setdefault("sparseRank", None)
        score = 0.0
        if item.get("denseRank") is not None:
            score += 1.0 / (k + item["denseRank"])
        if item.get("sparseRank") is not None:
            score += 1.0 / (k + item["sparseRank"])
        item["fusedScore"] = score
        item["_sort_key"] = (
            0,
            min(
                item["denseRank"] if item["denseRank"] is not None else 10**9,
                item["sparseRank"] if item["sparseRank"] is not None else 10**9,
            ),
            item["chunkId"],
        )
        ranked.append(item)
    ranked.sort(key=lambda c: (-c["fusedScore"], c["_sort_key"]))
    result: list[dict] = []
    for idx, item in enumerate(ranked[:fused_top], start=1):
        item = dict(item)
        item["fusedRank"] = idx
        item.pop("_sort_key", None)
        item.pop("_dense_score", None)
        item.pop("_sparse_score", None)
        result.append(item)
    return result


def merge_query_results(per_query_fused: list[list[dict]], fused_top: int = 20) -> list[dict]:
    """多个查询各自融合后合并：同一块来自多个查询时分数相加，排名取较好值。"""
    merged: dict[int, dict] = {}
    for fused in per_query_fused:
        for item in fused:
            chunk_id = item["chunkId"]
            if chunk_id not in merged:
                merged[chunk_id] = dict(item)
                continue
            target = merged[chunk_id]
            target["fusedScore"] = float(target.get("fusedScore") or 0.0) + float(
                item.get("fusedScore") or 0.0
            )
            for key in ("denseRank", "sparseRank"):
                old = target.get(key)
                new = item.get(key)
                if new is not None and (old is None or new < old):
                    target[key] = new
            if not target.get("text"):
                target["text"] = item.get("text") or ""
    ordered = sorted(
        merged.values(),
        key=lambda c: (
            -float(c.get("fusedScore") or 0.0),
            min(
                c.get("denseRank") if c.get("denseRank") is not None else 10**9,
                c.get("sparseRank") if c.get("sparseRank") is not None else 10**9,
            ),
            c["chunkId"],
        ),
    )
    out = []
    for idx, item in enumerate(ordered[:fused_top], start=1):
        item = dict(item)
        item["fusedRank"] = idx
        out.append(item)
    return out


async def hybrid_retrieve(
    queries: list[str],
    vectors: list[list[float]] | None,
    store,
    *,
    dense_top: int | None = None,
    sparse_top: int | None = None,
    fused_top: int | None = None,
) -> list[dict]:
    dense_top = settings.rag_dense_top if dense_top is None else dense_top
    sparse_top = settings.rag_sparse_top if sparse_top is None else sparse_top
    fused_top = settings.rag_fused_top if fused_top is None else fused_top
    per_query: list[list[dict]] = []
    for idx, query in enumerate(queries):
        vector = None
        if vectors is not None and idx < len(vectors):
            vector = vectors[idx]
        dense_hits: list[dict] = []
        if vector is not None:
            dense_hits = await store.search_dense(vector, dense_top)
        sparse_hits: list[dict] = await store.search_sparse(query, sparse_top)
        per_query.append(
            rrf_fuse(dense_hits, sparse_hits, k=60, fused_top=fused_top)
        )
    return merge_query_results(per_query, fused_top)


def _today() -> str:
    try:
        tz = ZoneInfo(settings.timezone)
    except Exception:
        tz = ZoneInfo("Asia/Shanghai")
    return datetime.now(tz).strftime("%Y-%m-%d")


def _effective_ok(candidate: dict, today: str) -> bool:
    start = candidate.get("effectiveFrom")
    end = candidate.get("effectiveTo")
    if start and str(start)[:10] > today:
        return False
    if end and str(end)[:10] <= today:
        return False
    return True


async def enrich_candidates(candidates: list[dict]) -> list[dict]:
    """通过 C1 取分块/文档元数据（标题、版本、章节、生效期、父块 id），并过滤失效文档。"""
    if not candidates:
        return []
    ids = [int(c["chunkId"]) for c in candidates][:50]
    try:
        rows = await backend.get_json(
            "/internal/kb/chunks",
            params={"ids": ",".join(str(i) for i in ids)},
            timeout=8.0,
        )
    except Exception as exc:
        log.warning("C1 取分块元数据失败，保留向量库元数据: %s", exc)
        return candidates
    if not isinstance(rows, list):
        return candidates
    by_id = {}
    for row in rows:
        if isinstance(row, dict) and row.get("chunkId") is not None:
            by_id[int(row["chunkId"])] = row
    today = _today()
    enriched = []
    for cand in candidates:
        row = by_id.get(int(cand["chunkId"]))
        if row is None:
            # MySQL 是真源：向量库里有但库里已不存在的块不参与检索
            continue
        item = dict(cand)
        item["docId"] = int(row.get("docId") or item.get("docId") or 0)
        item["text"] = row.get("content") or item.get("text") or ""
        item["title"] = row.get("title") or item.get("title") or ""
        item["version"] = row.get("version") or item.get("version") or ""
        if row.get("sectionPath") is not None:
            item["sectionPath"] = row.get("sectionPath")
        item["category"] = row.get("category")
        item["effectiveFrom"] = row.get("effectiveFrom")
        item["effectiveTo"] = row.get("effectiveTo")
        item["parentId"] = row.get("parentId")
        item["chunkIndex"] = row.get("chunkIndex")
        item["contentHash"] = row.get("contentHash")
        if not _effective_ok(item, today):
            continue
        enriched.append(item)
    return enriched
