"""知识库接口 B1–B6（POST /v1/kb/index、rebuild、DELETE、search-test、evaluate、status）。"""
import asyncio
import logging
import time
from typing import Literal

from fastapi import APIRouter, Depends, HTTPException
from pydantic import BaseModel, Field, field_validator

from app.core import backend
from app.core.config import settings
from app.core.security import Claims, require_kb_admin
from app.rag import embed as embed_mod
from app.rag.ingest import job as job_mod
from app.rag.errors import (
    ChunkLimitError,
    EmptyDocumentError,
    ParseError,
    RagUnavailable,
    RevisionConflictError,
)
from app.rag.evaluate import run_evaluation
from app.rag.pipeline import run_search_pipeline
import app.rag as rag_pkg
from app.rag.store.milvus_client import new_collection_name


def get_store():
    return rag_pkg.get_store()

log = logging.getLogger(__name__)

router = APIRouter()

# 同一进程内串行化全量重建；并发请求快速返回 409，避免同时创建/切换集合。
_rebuild_lock = asyncio.Lock()


async def _cleanup_staging_collection(store, collection: str) -> None:
    """清理未生效的旁路集合：确认别名未指向它之后再删除，避免误删生效中的索引。"""
    drop = getattr(store, "drop_collection", None)
    if not callable(drop):
        return
    alias_target = getattr(store, "alias_target", None)
    if callable(alias_target):
        try:
            if await alias_target() == collection:
                log.warning("跳过清理仍在生效的 Milvus 集合 %s", collection)
                return
        except Exception as exc:
            log.warning("查询 Milvus 别名目标失败，跳过清理旁路集合 %s: %s", collection, exc)
            return
    try:
        await drop(collection)
    except Exception as exc:
        log.warning("清理 Milvus 集合失败 %s: %s", collection, exc)


class KBIndexRequest(BaseModel):
    job_id: int = Field(gt=0)
    doc_id: int = Field(gt=0)
    mode: Literal["full", "embed_only"] = "full"


class KBRebuildRequest(BaseModel):
    job_id: int = Field(gt=0)


class SearchTestRequest(BaseModel):
    question: str = Field(min_length=1, max_length=500)
    top_k: int = Field(default=4, ge=1, le=10)

    @field_validator("question")
    @classmethod
    def _not_blank(cls, value: str) -> str:
        if not value or not value.strip():
            raise ValueError("question 不能为空")
        return value


class EvaluateRequest(BaseModel):
    top_k: int = Field(default=5, ge=1, le=10)


@router.post("/v1/kb/index")
async def kb_index(req: KBIndexRequest, _: Claims = Depends(require_kb_admin)):
    try:
        return await job_mod.run_index_job(req.job_id, req.doc_id, req.mode)
    except EmptyDocumentError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except ChunkLimitError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except ParseError as exc:
        raise HTTPException(status_code=400, detail=f"文档解析失败：{exc}") from exc
    except RevisionConflictError as exc:
        raise HTTPException(status_code=409, detail="文档已被更新的任务处理") from exc
    except RagUnavailable as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc
    except backend.BusinessError as exc:
        raise HTTPException(status_code=502, detail=f"后端回调失败：{exc}") from exc
    except HTTPException:
        raise
    except Exception as exc:
        log.exception("知识库入库失败 doc=%s job=%s", req.doc_id, req.job_id)
        raise HTTPException(status_code=500, detail="知识库入库失败") from exc


@router.post("/v1/kb/rebuild")
async def kb_rebuild(req: KBRebuildRequest, _: Claims = Depends(require_kb_admin)):
    try:
        chunks = await job_mod.fetch_chunks(level="CHILD")
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"拉取分块失败：{exc}") from exc

    if not embed_mod.embedding_configured():
        raise HTTPException(status_code=503, detail="未配置 DASHSCOPE_API_KEY，无法生成向量")

    live = []
    for chunk in chunks or []:
        if not isinstance(chunk, dict):
            continue
        if not str(chunk.get("content") or "").strip():
            continue
        if chunk.get("docId") is None or chunk.get("chunkId") is None:
            continue
        live.append(chunk)

    if _rebuild_lock.locked():
        raise HTTPException(status_code=409, detail="已有知识库全量重建正在进行，请稍后重试")
    async with _rebuild_lock:
        return await _run_rebuild(req.job_id, live)


async def _run_rebuild(job_id: int, live: list[dict]) -> dict:
    collection = new_collection_name()
    staging_created = False
    store = None
    try:
        embedder = embed_mod.get_embedder()
        store = get_store()
        await store.create_collection(collection)
        staging_created = True
        batch_size = max(1, settings.embed_batch_size)
        total = len(live)
        embedded = 0
        for start in range(0, total, batch_size):
            batch = live[start:start + batch_size]
            texts = [str(c.get("content") or "")[:2000] for c in batch]
            vectors = await embedder.embed(texts)
            if len(vectors) != len(batch):
                raise RagUnavailable("Embedding 返回数量不符")
            rows = []
            for chunk, vector in zip(batch, vectors):
                rows.append(
                    {
                        "chunkId": int(chunk["chunkId"]),
                        "docId": int(chunk["docId"]),
                        "text": chunk.get("content") or "",
                        "dense": vector,
                        "title": chunk.get("title") or "",
                        "version": chunk.get("version") or "v1",
                        "sectionPath": chunk.get("sectionPath") or chunk.get("section_path") or "",
                        "contentHash": chunk.get("contentHash") or chunk.get("content_hash") or "",
                    }
                )
            await store.upsert_chunks(rows, collection_name=collection)
            embedded += len(batch)
            pct = 5 + round((embedded / max(1, total)) * 90)
            await job_mod._progress(
                job_id,
                "EMBEDDING",
                min(95, pct),
                f"已向量化 {embedded} / {total} 块",
            )
        flush = getattr(store, "flush_collection", None)
        if callable(flush):
            try:
                await flush(collection)
            except Exception:
                pass
        written = await store.count_chunks(collection)
        if int(written) != total:
            raise HTTPException(
                status_code=503,
                detail=f"重建校验失败：期望 {total} 条，实际 {int(written)} 条",
            )
        old = await store.switch_alias(collection)
        # 别名切换成功后该集合已是生效集合，后续任何失败都不能再按旁路集合清理。
        staging_created = False
        if old and old != collection:
            drop = getattr(store, "drop_collection", None)
            if callable(drop):
                try:
                    await drop(old)
                except Exception as exc:
                    log.warning("清理旧集合失败 %s: %s", old, exc)
        await job_mod._progress(job_id, "EMBEDDING", 100, "重建完成")
        return {"chunks": total, "collection": collection}
    except HTTPException:
        if staging_created and store is not None:
            await _cleanup_staging_collection(store, collection)
        raise
    except RagUnavailable as exc:
        if staging_created and store is not None:
            await _cleanup_staging_collection(store, collection)
        raise HTTPException(status_code=503, detail=str(exc)) from exc
    except Exception as exc:
        log.exception("知识库全量重建失败 job=%s", job_id)
        if staging_created and store is not None:
            await _cleanup_staging_collection(store, collection)
        raise HTTPException(status_code=503, detail=f"向量库不可用：{exc}") from exc


@router.delete("/v1/kb/{doc_id}")
async def kb_delete(doc_id: int, _: Claims = Depends(require_kb_admin)):
    try:
        store = get_store()
        deleted = await store.delete_doc(doc_id)
        return {"deleted": int(deleted)}
    except RagUnavailable:
        return {"deleted": 0, "skipped": True}
    except Exception as exc:
        log.warning("删除文档向量失败 doc=%s: %s", doc_id, exc)
        return {"deleted": 0, "skipped": True}


@router.post("/v1/kb/search-test")
async def kb_search_test(req: SearchTestRequest, _: Claims = Depends(require_kb_admin)):
    if not embed_mod.embedding_configured():
        raise HTTPException(status_code=503, detail="未配置 DASHSCOPE_API_KEY，无法生成向量")
    try:
        result = await run_search_pipeline(req.question, top_k=req.top_k)
    except RagUnavailable as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc
    except HTTPException:
        raise
    except Exception as exc:
        log.exception("召回测试失败")
        raise HTTPException(status_code=503, detail=f"检索失败：{exc}") from exc
    return {
        "question": req.question,
        "hits": result.get("hits") or [],
        "kept": result.get("kept") or [],
        "stages": result.get("stages") or {},
        "contextChars": int(result.get("contextChars") or 0),
    }


@router.post("/v1/kb/evaluate")
async def kb_evaluate(req: EvaluateRequest, _: Claims = Depends(require_kb_admin)):
    if not embed_mod.embedding_configured():
        raise HTTPException(status_code=503, detail="未配置 DASHSCOPE_API_KEY，无法生成向量")
    try:
        return await run_evaluation(req.top_k)
    except RagUnavailable as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc
    except HTTPException:
        raise
    except Exception as exc:
        log.exception("检索评测失败")
        raise HTTPException(status_code=503, detail=f"检索失败：{exc}") from exc


@router.get("/v1/kb/status")
async def kb_status(_: Claims = Depends(require_kb_admin)):
    milvus_connected = False
    collection = ""
    chunks = 0
    try:
        store = get_store()
        status_method = getattr(store, "status_info", None)
        if callable(status_method):
            info = await status_method()
            if isinstance(info, dict):
                milvus_connected = bool(info.get("connected"))
                collection = str(info.get("collection") or "")
                chunks = int(info.get("chunks") or 0)
        else:
            await store.ensure_active_collection()
            milvus_connected = True
    except Exception as exc:
        log.debug("知识库状态探测失败: %s", exc)
    web_provider_configured = settings.web_provider_configured()
    raw_provider = (settings.web_search_provider or "none").strip().lower()
    provider_display = raw_provider if web_provider_configured else "none"
    web_effective = settings.web_fallback_enabled()
    return {
        "milvus": {
            "connected": milvus_connected,
            "alias": settings.milvus_alias,
            "collection": collection,
            "chunks": chunks,
            "embeddingModel": settings.embedding_model,
            "dim": settings.embedding_dim,
        },
        "rerank": {
            "configured": bool((settings.dashscope_api_key or "").strip()),
            "model": settings.rerank_model,
        },
        "webSearch": {
            "enabled": web_effective,
            "provider": provider_display,
            "configured": web_provider_configured,
        },
        "features": {
            "grade": bool(settings.rag_grade_enabled),
            "rerank": bool(settings.rag_rerank_enabled),
            "webFallback": web_effective,
            "groundedness": bool(settings.groundedness_enabled),
        },
        "limits": {
            "fileMaxBytes": int(settings.kb_file_max_bytes),
            "maxChildChunksPerDoc": int(settings.kb_max_child_chunks),
        },
    }
