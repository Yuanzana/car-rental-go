"""Milvus 连接、集合 / 别名管理与读写操作。

同步 pymilvus 调用统一丢到线程池；pymilvus 未安装或连接失败时抛
RagUnavailable("向量库不可用：<原因>")，健康检查与降级不受影响。
"""
import asyncio
import logging
import time
import uuid
from typing import Any

from app.core.config import settings
from app.rag.errors import RagUnavailable
from app.rag.store import schema as schema_mod

log = logging.getLogger(__name__)


def _unavailable(reason: Any) -> RagUnavailable:
    text = str(reason)
    if text.startswith("向量库不可用："):
        return RagUnavailable(text)
    return RagUnavailable(f"向量库不可用：{text}")


class MilvusStore:
    def __init__(self, uri: str | None = None, token: str | None = None, alias: str | None = None):
        self.uri = uri if uri is not None else settings.milvus_uri
        self.token = token if token is not None else settings.milvus_token
        self.alias = alias if alias is not None else settings.milvus_alias
        self._client = None

    # ---- 同步底层 ----
    def _import(self):
        try:
            from pymilvus import MilvusClient
        except Exception as exc:
            raise _unavailable(f"未安装 pymilvus（{exc}）") from exc
        return MilvusClient

    def _get_client(self):
        if self._client is not None:
            return self._client
        MilvusClient = self._import()
        try:
            if self.token:
                self._client = MilvusClient(uri=self.uri, token=self.token)
            else:
                self._client = MilvusClient(uri=self.uri)
        except Exception as exc:
            raise _unavailable(exc) from exc
        return self._client

    def _describe_alias_collection(self, client) -> str | None:
        try:
            info = client.describe_alias(self.alias)
        except Exception:
            return None
        if isinstance(info, dict):
            for key in ("collectionName", "collection_name", "collection"):
                if info.get(key):
                    return str(info[key])
        if isinstance(info, list) and info:
            first = info[0]
            if isinstance(first, dict):
                for key in ("collectionName", "collection_name", "collection"):
                    if first.get(key):
                        return str(first[key])
        return None

    def _resolve_or_create_active_sync(self) -> str:
        client = self._get_client()
        try:
            existing = self._describe_alias_collection(client)
            if existing:
                return existing
            name = settings.milvus_collection
            if not client.has_collection(name):
                self._create_collection_sync(client, name)
            try:
                client.create_alias(collection_name=name, alias=self.alias)
            except Exception as exc:
                # 别名可能被并发创建
                existing = self._describe_alias_collection(client)
                if existing:
                    return existing
                raise exc
            return name
        except RagUnavailable:
            raise
        except Exception as exc:
            raise _unavailable(exc) from exc

    def _create_collection_sync(self, client, name: str) -> None:
        schema = schema_mod.create_collection_schema(client, settings.embedding_dim)
        index_params = schema_mod.create_index_params(client)
        try:
            client.create_collection(
                collection_name=name, schema=schema, index_params=index_params
            )
        except Exception as exc:
            if "exist" in str(exc).lower():
                return
            raise exc
        try:
            client.load_collection(collection_name=name)
        except Exception:
            pass

    @staticmethod
    def _hit_to_dict(hit: Any, score_key: str = "distance") -> dict:
        if isinstance(hit, dict):
            entity = hit.get("entity") if isinstance(hit.get("entity"), dict) else {}
            source = {**entity, **hit}
            return {
                "chunkId": int(source.get("chunk_id", source.get("id", 0)) or 0),
                "docId": int(source.get("doc_id", 0) or 0),
                "text": source.get("text") or "",
                "title": source.get("title") or "",
                "version": source.get("version") or "",
                "sectionPath": source.get("section_path"),
                "score": float(source.get(score_key, source.get("score", 0.0)) or 0.0),
            }
        entity = getattr(hit, "entity", None)
        source = {}
        if entity is not None:
            try:
                source = dict(entity)
            except Exception:
                source = {}
        return {
            "chunkId": int(
                getattr(hit, "id", 0) or source.get("chunk_id", 0) or 0
            ),
            "docId": int(source.get("doc_id", 0) or 0),
            "text": source.get("text") or "",
            "title": source.get("title") or "",
            "version": source.get("version") or "",
            "sectionPath": source.get("section_path"),
            "score": float(getattr(hit, "distance", 0.0) or 0.0),
        }

    # ---- 对外异步接口 ----
    async def status_info(self) -> dict:
        def _probe():
            try:
                client = self._get_client()
                try:
                    client.list_collections()
                except Exception:
                    # 某些客户端版本没有 list_collections，改用 describe_alias 探测
                    self._describe_alias_collection(client)
                collection = self._describe_alias_collection(client) or ""
                chunks = 0
                if collection:
                    try:
                        chunks = self._count_sync(client, collection)
                    except Exception:
                        chunks = 0
                return {"connected": True, "collection": collection, "chunks": chunks}
            except Exception as exc:
                log.debug("Milvus 状态探测失败: %s", exc)
                return {"connected": False, "collection": "", "chunks": 0}

        return await asyncio.to_thread(_probe)

    async def ensure_active_collection(self) -> str:
        return await asyncio.to_thread(self._resolve_or_create_active_sync)

    async def create_collection(self, name: str) -> None:
        def _do():
            client = self._get_client()
            try:
                if not client.has_collection(name):
                    self._create_collection_sync(client, name)
            except Exception as exc:
                raise _unavailable(exc) from exc

        await asyncio.to_thread(_do)

    async def upsert_chunks(self, rows: list[dict], collection_name: str | None = None) -> int:
        if not rows:
            return 0

        def _do():
            client = self._get_client()
            try:
                target = collection_name or self._resolve_or_create_active_sync()
                data = []
                for row in rows:
                    data.append(
                        {
                            "chunk_id": int(row["chunkId"]),
                            "doc_id": int(row["docId"]),
                            "text": str(row.get("text") or "")[:2000],
                            "dense": list(row["dense"]),
                            "title": str(row.get("title") or "")[:150],
                            "version": str(row.get("version") or "v1")[:20],
                            "section_path": str(row.get("sectionPath") or "")[:512],
                            "content_hash": str(row.get("contentHash") or "")[:64],
                        }
                    )
                client.upsert(collection_name=target, data=data)
                return len(data)
            except RagUnavailable:
                raise
            except Exception as exc:
                raise _unavailable(exc) from exc

        return await asyncio.to_thread(_do)

    @staticmethod
    def _search_sync(
        client, collection: str, anns_field: str, data: Any, search_params: dict, limit: int
    ):
        return client.search(
            collection_name=collection,
            data=[data],
            anns_field=anns_field,
            search_params=search_params,
            limit=int(limit),
            output_fields=schema_mod.OUTPUT_FIELDS,
        )

    def _search_with_alias_retry(
        self, client, anns_field: str, data: Any, search_params: dict, limit: int
    ):
        """查询当前别名集合；若期间发生重建导致旧集合被清理，按最新别名重试一次。"""
        target = self._resolve_or_create_active_sync()
        try:
            return self._search_sync(client, target, anns_field, data, search_params, limit)
        except Exception:
            retried = self._resolve_or_create_active_sync()
            if not retried or retried == target:
                raise
            return self._search_sync(client, retried, anns_field, data, search_params, limit)

    async def search_dense(self, vector: list[float], limit: int) -> list[dict]:
        def _do():
            client = self._get_client()
            try:
                result = self._search_with_alias_retry(
                    client,
                    "dense",
                    list(vector),
                    {"metric_type": "COSINE", "params": {"ef": 128}},
                    limit,
                )
                rows = result[0] if result else []
                return [self._hit_to_dict(h) for h in rows]
            except RagUnavailable:
                raise
            except Exception as exc:
                raise _unavailable(exc) from exc

        return await asyncio.to_thread(_do)

    async def search_sparse(self, question: str, limit: int) -> list[dict]:
        def _do():
            client = self._get_client()
            try:
                result = self._search_with_alias_retry(
                    client, "sparse", question, {"metric_type": "BM25"}, limit
                )
                rows = result[0] if result else []
                return [self._hit_to_dict(h) for h in rows]
            except RagUnavailable:
                raise
            except Exception as exc:
                raise _unavailable(exc) from exc

        return await asyncio.to_thread(_do)

    def _query_doc_ids_sync(self, client, collection: str, doc_id: int) -> list[int]:
        if not collection or not client.has_collection(collection):
            return []
        rows = client.query(
            collection_name=collection,
            filter=f"doc_id == {int(doc_id)}",
            output_fields=["chunk_id"],
        )
        return [int(r.get("chunk_id", r.get("id", 0))) for r in (rows or [])]

    async def query_doc_chunk_ids(self, doc_id: int) -> list[int]:
        def _do():
            client = self._get_client()
            try:
                target = self._describe_alias_collection(client)
                if not target:
                    return []
                return self._query_doc_ids_sync(client, target, doc_id)
            except Exception as exc:
                raise _unavailable(exc) from exc

        return await asyncio.to_thread(_do)

    async def delete_doc(self, doc_id: int) -> int:
        def _do():
            client = self._get_client()
            try:
                target = self._describe_alias_collection(client)
                if not target:
                    return 0
                ids = self._query_doc_ids_sync(client, target, doc_id)
                if ids:
                    try:
                        client.delete(collection_name=target, ids=ids)
                    except Exception:
                        client.delete(collection_name=target, filter=f"doc_id == {int(doc_id)}")
                return len(ids)
            except Exception as exc:
                raise _unavailable(exc) from exc

        return await asyncio.to_thread(_do)

    async def delete_doc_except(self, doc_id: int, keep_ids: list[int] | set[int]) -> int:
        def _do():
            client = self._get_client()
            try:
                target = self._describe_alias_collection(client)
                if not target:
                    return 0
                ids = self._query_doc_ids_sync(client, target, doc_id)
                keep = {int(i) for i in (keep_ids or [])}
                stale = [i for i in ids if i not in keep]
                if stale:
                    try:
                        client.delete(collection_name=target, ids=stale)
                    except Exception:
                        keep_expr = ",".join(str(i) for i in sorted(keep)) or "-1"
                        client.delete(
                            collection_name=target,
                            filter=f"doc_id == {int(doc_id)} and chunk_id not in [{keep_expr}]",
                        )
                return len(stale)
            except Exception as exc:
                raise _unavailable(exc) from exc

        return await asyncio.to_thread(_do)

    def _count_sync(self, client, collection: str) -> int:
        if not collection or not client.has_collection(collection):
            return 0
        try:
            rows = client.query(
                collection_name=collection,
                filter="chunk_id > -1",
                output_fields=["count(*)"],
            )
            if rows and isinstance(rows[0], dict):
                for value in rows[0].values():
                    try:
                        return int(value)
                    except (TypeError, ValueError):
                        continue
        except Exception:
            pass
        try:
            rows = client.query(
                collection_name=collection,
                filter="chunk_id > -1",
                output_fields=["chunk_id"],
                limit=16384,
            )
            return len(rows or [])
        except Exception:
            return 0

    async def count_chunks(self, collection_name: str | None = None) -> int:
        def _do():
            client = self._get_client()
            try:
                target = collection_name or self._describe_alias_collection(client)
                if not target:
                    return 0
                return self._count_sync(client, target)
            except Exception as exc:
                raise _unavailable(exc) from exc

        return await asyncio.to_thread(_do)

    async def flush_collection(self, collection_name: str) -> None:
        def _do():
            client = self._get_client()
            try:
                flush = getattr(client, "flush", None)
                if callable(flush):
                    flush(collection_name)
            except Exception:
                pass

        await asyncio.to_thread(_do)

    async def switch_alias(self, new_collection: str) -> str | None:
        def _do():
            client = self._get_client()
            try:
                old = self._describe_alias_collection(client)
                if old:
                    client.alter_alias(collection_name=new_collection, alias=self.alias)
                else:
                    client.create_alias(collection_name=new_collection, alias=self.alias)
                return old
            except Exception as exc:
                raise _unavailable(exc) from exc

        return await asyncio.to_thread(_do)

    async def alias_target(self) -> str | None:
        """当前别名指向的集合名；别名不存在或暂不可查询时返回 None（供清理旁路集合前保护生效集合）。"""

        def _do():
            try:
                client = self._get_client()
                return self._describe_alias_collection(client)
            except Exception as exc:
                log.debug("查询 Milvus 别名目标失败: %s", exc)
                return None

        return await asyncio.to_thread(_do)

    async def drop_collection(self, name: str) -> None:
        def _do():
            try:
                client = self._get_client()
                if client.has_collection(name):
                    client.drop_collection(name)
            except Exception as exc:
                log.warning("清理 Milvus 集合失败 %s: %s", name, exc)

        await asyncio.to_thread(_do)

    async def existing_ids(self, doc_id: int) -> set[int]:
        try:
            return set(await self.query_doc_chunk_ids(doc_id))
        except RagUnavailable:
            return set()


_store: MilvusStore | None = None


def get_store() -> MilvusStore:
    global _store
    if _store is None:
        _store = MilvusStore()
    return _store


def reset_store() -> None:
    global _store
    _store = None


def new_collection_name() -> str:
    # 秒级时间戳 + 随机后缀：同一秒内的多次/并发重建也必须生成不同集合名，
    # 否则会写入同名集合，失败清理时可能误删别名正在指向的生效集合。
    suffix = time.strftime("%Y%m%d_%H%M%S")
    return f"{settings.milvus_collection}_{suffix}_{uuid.uuid4().hex[:8]}"
