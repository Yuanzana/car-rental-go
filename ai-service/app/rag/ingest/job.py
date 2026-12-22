"""入库任务编排（对应 POST /v1/kb/index）。"""
import asyncio
import logging

from app.core import backend
from app.core.config import settings
from app.rag import embed as embed_mod
from app.rag.errors import (
    ChunkLimitError,
    EmptyDocumentError,
    ParseError,
    RagUnavailable,
    RevisionConflictError,
)
from app.rag.ingest.chunker import CHUNKER_VERSION, chunk_blocks
from app.rag.ingest.hashing import content_hash, match_unchanged
from app.rag.ingest.parsers import PARSER_VERSION, dispatch_parse
from app.rag.store.milvus_client import get_store

log = logging.getLogger(__name__)


async def _progress(job_id: int, stage: str, progress: int, message: str | None = None) -> None:
    payload: dict = {"stage": stage, "progress": max(0, min(100, int(progress)))}
    if message:
        payload["message"] = message[:255]
    try:
        await backend.post_json(f"/internal/kb/jobs/{job_id}/progress", payload, timeout=5.0)
    except Exception as exc:
        log.warning("上报入库进度失败 job=%s stage=%s: %s", job_id, stage, exc)


async def fetch_doc(doc_id: int) -> dict:
    data = await backend.get_json(f"/internal/kb/docs/{doc_id}", timeout=10.0)
    if not isinstance(data, dict):
        raise backend.BusinessError("文档不存在")
    return data


async def fetch_file(doc_id: int) -> bytes:
    return await backend.get_bytes(f"/internal/kb/docs/{doc_id}/file", timeout=30.0)


async def fetch_chunks(
    ids: list[int] | None = None,
    doc_id: int | None = None,
    level: str | None = None,
) -> list[dict]:
    params: dict = {}
    if ids:
        params["ids"] = ",".join(str(int(i)) for i in ids[:50])
    if doc_id is not None:
        params["docId"] = int(doc_id)
    if level:
        params["level"] = level
    data = await backend.get_json("/internal/kb/chunks", params=params, timeout=10.0)
    return data if isinstance(data, list) else []


async def put_chunks(doc_id: int, payload: dict) -> dict:
    try:
        data = await backend.put_json(f"/internal/kb/docs/{doc_id}/chunks", payload, timeout=15.0)
        return data if isinstance(data, dict) else {}
    except backend.BusinessError as exc:
        if exc.status == 409 or str(exc) == "文档已被更新的任务处理":
            raise RevisionConflictError("文档已被更新的任务处理") from exc
        raise


def _chunk_payload(chunk: dict) -> dict:
    payload = {
        "index": int(chunk["index"]),
        "level": chunk["level"],
        "sectionPath": chunk.get("section_path"),
        "pageNo": chunk.get("page_no"),
        "content": chunk["content"],
        "tokenCount": int(chunk["token_count"]),
        "contentHash": chunk["content_hash"],
    }
    if chunk.get("parent_id") is not None:
        payload["parentId"] = int(chunk["parent_id"])
    return payload


def _match_fresh_children(
    children: list[dict], fresh: list[dict]
) -> list[tuple[dict, dict]]:
    """把本次生成的子块与 PUT 后 C1 返回的真实分块（含 chunkId）对应起来。"""
    fresh_by_index: dict[int, dict] = {}
    for row in fresh or []:
        idx = row.get("chunkIndex")
        if idx is not None:
            try:
                fresh_by_index[int(idx)] = row
            except (TypeError, ValueError):
                pass
    used: set[int] = set()
    matched: list[tuple[dict, dict]] = []
    for child in children:
        row = fresh_by_index.get(int(child["index"]))
        if row is not None and id(row) not in used:
            used.add(id(row))
            matched.append((child, row))
            continue
        # 退化路径：按 contentHash + 顺序匹配
        fallback = None
        for candidate in fresh or []:
            if id(candidate) in used:
                continue
            if candidate.get("contentHash") == child["content_hash"] or candidate.get("content") == child["content"]:
                fallback = candidate
                break
        if fallback is None:
            raise RuntimeError("回传分块结果不完整，无法取得分块 id")
        used.add(id(fallback))
        matched.append((child, fallback))
    return matched


async def _embed_rows(
    job_id: int,
    doc_id: int,
    doc: dict,
    items: list[tuple[dict, int]],
    embedder,
    store,
    progress_start: int = 50,
    progress_end: int = 95,
) -> int:
    """items: [(chunk, chunkId)]；向量化并 upsert；返回实际向量化条数。"""
    if not items:
        return 0
    batch_size = max(1, settings.embed_batch_size)
    embedded = 0
    total = len(items)
    for start in range(0, total, batch_size):
        batch = items[start:start + batch_size]
        texts = [str(chunk["content"])[:2000] for chunk, _ in batch]
        vectors = await embedder.embed(texts)
        if len(vectors) != len(batch):
            raise RagUnavailable("Embedding 返回数量不符")
        rows = []
        for (chunk, chunk_id), vector in zip(batch, vectors):
            rows.append(
                {
                    "chunkId": int(chunk_id),
                    "docId": int(doc_id),
                    "text": chunk["content"],
                    "dense": vector,
                    "title": doc.get("title") or "",
                    "version": doc.get("version") or "v1",
                    "sectionPath": chunk.get("section_path") or "",
                    "contentHash": chunk.get("content_hash") or "",
                }
            )
        await store.upsert_chunks(rows)
        embedded += len(batch)
        pct = progress_start + round((embedded / total) * (progress_end - progress_start))
        await _progress(
            job_id, "EMBEDDING", pct, f"已向量化 {embedded} / {total} 块"
        )
    return embedded


async def _embed_only(job_id: int, doc_id: int, store, embedder) -> dict:
    doc = await fetch_doc(doc_id)
    children = await fetch_chunks(doc_id=doc_id, level="CHILD")
    if not children:
        await _progress(job_id, "EMBEDDING", 100, "没有需要向量化的分块")
        return {"doc_id": doc_id, "chunks": 0, "embedded": 0, "unchanged": 0}
    if embedder is None:
        embedder = embed_mod.get_embedder()
    if store is None:
        store = get_store()
    await _progress(job_id, "EMBEDDING", 50, f"准备重新向量化 {len(children)} 块")
    items: list[tuple[dict, int]] = []
    for row in children:
        chunk = {
            "content": row.get("content") or "",
            "section_path": row.get("sectionPath") or row.get("section_path"),
            "content_hash": row.get("contentHash") or row.get("content_hash") or "",
        }
        items.append((chunk, int(row.get("chunkId") or row.get("chunk_id") or 0)))
    embedded = await _embed_rows(
        job_id, doc_id, doc, items, embedder, store, progress_start=50, progress_end=95
    )
    keep_ids = [cid for _, cid in items]
    delete_except = getattr(store, "delete_doc_except", None)
    if callable(delete_except):
        await delete_except(doc_id, keep_ids)
    await _progress(job_id, "EMBEDDING", 100, "入库完成")
    return {"doc_id": doc_id, "chunks": len(children), "embedded": embedded, "unchanged": 0}


async def run_index_job(
    job_id: int,
    doc_id: int,
    mode: str = "full",
    *,
    store=None,
    embedder=None,
) -> dict:
    if mode == "embed_only":
        return await _embed_only(job_id, doc_id, store, embedder)

    doc = await fetch_doc(doc_id)
    file_type = str(doc.get("fileType") or "TEXT").upper()
    await _progress(job_id, "PARSING", 10)
    try:
        if file_type == "TEXT":
            content = doc.get("content") or ""
            if not content.strip():
                raise EmptyDocumentError("文档内容为空，无法入库")
            # 解析/分块是 CPU 密集的同步逻辑，放到线程池避免阻塞 uvicorn 事件循环。
            blocks, full_text = await asyncio.to_thread(
                dispatch_parse, "TEXT", content=content, fmt=doc.get("format") or "text"
            )
        else:
            data = await fetch_file(doc_id)
            if len(data) > settings.kb_file_max_bytes:
                raise ParseError("文件不能超过 8MB")
            blocks, full_text = await asyncio.to_thread(dispatch_parse, file_type, data=data)
            if not full_text.strip():
                raise ParseError("文档内容为空")
    except ParseError:
        raise
    if not blocks:
        raise ParseError("文档内容为空")

    await _progress(job_id, "CHUNKING", 30)
    chunks = await asyncio.to_thread(
        chunk_blocks, blocks, max_child_chunks=settings.kb_max_child_chunks
    )
    children = [c for c in chunks if c["level"] == "CHILD"]
    if not children:
        raise ParseError("文档内容为空")

    old_children = await fetch_chunks(doc_id=doc_id, level="CHILD")
    unchanged_flags = match_unchanged(children, old_children)
    full_hash = await asyncio.to_thread(content_hash, full_text)

    payload = {
        "revision": int(doc.get("revision") or 0),
        "contentHash": full_hash,
        "embeddingModel": settings.embedding_model,
        "chunkerVersion": CHUNKER_VERSION,
        "parserVersion": PARSER_VERSION,
        "chunks": [_chunk_payload(c) for c in chunks],
    }

    if any(not flag for flag in unchanged_flags) and embedder is None:
        # 在改写数据库分块前确认 Embedding 可用，避免失败后分块版本与向量不一致
        embedder = embed_mod.get_embedder()
    if store is None:
        store = get_store()

    await _progress(job_id, "EMBEDDING", 50, "正在保存分块")
    await put_chunks(doc_id, payload)

    fresh_children = await fetch_chunks(doc_id=doc_id, level="CHILD")
    matched = _match_fresh_children(children, fresh_children)
    by_child_index = {int(c["index"]): row for c, row in matched}
    current_ids = [int(row.get("chunkId") or row.get("chunk_id") or 0) for _, row in matched]

    # 内容哈希未变的分块复用原 id；但只有 Milvus 中确实存在对应向量时才复用。
    # existing_ids 为空（首次失败重试 / Milvus 数据丢失 / 查询失败吞成空集）时必须重新向量化，
    # 不能用“集合非空”作为前提，否则会跳过全部 Embedding 并让文档永久不可检索。
    existing_ids: set[int] = set()
    if hasattr(store, "existing_ids") and any(unchanged_flags):
        try:
            result = await store.existing_ids(doc_id)
            if result is not None:
                existing_ids = {int(i) for i in result}
        except Exception as exc:
            log.debug("查询 Milvus 已有向量失败: %s", exc)

    to_embed: list[tuple[dict, int]] = []
    for child, flag in zip(children, unchanged_flags):
        row = by_child_index[int(child["index"])]
        chunk_id = int(row.get("chunkId") or row.get("chunk_id") or 0)
        reused = bool(flag)
        if reused and chunk_id not in existing_ids:
            reused = False
        if not reused:
            to_embed.append((child, chunk_id))

    embedded = await _embed_rows(
        job_id, doc_id, doc, to_embed, embedder, store, progress_start=50, progress_end=95
    )

    # 先 upsert 新向量，再删除已不存在的向量
    delete_except = getattr(store, "delete_doc_except", None)
    if callable(delete_except):
        await delete_except(doc_id, current_ids)

    await _progress(job_id, "EMBEDDING", 100, "入库完成")
    return {
        "doc_id": doc_id,
        "chunks": len(children),
        "embedded": embedded,
        "unchanged": len(children) - embedded,
    }
