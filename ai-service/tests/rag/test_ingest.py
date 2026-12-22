import copy

import pytest

from app.core import backend
from app.core.config import settings
from app.rag.errors import (
    ChunkLimitError,
    EmptyDocumentError,
    ParseError,
    RagUnavailable,
    RevisionConflictError,
)
from app.rag.ingest import job


class FakeEmbedder:
    def __init__(self):
        self.calls = []

    async def embed(self, texts):
        self.calls.append(list(texts))
        return [[0.1, 0.2, 0.3] for _ in texts]


class FakeStore:
    def __init__(self):
        self.rows = {}  # chunkId -> row
        self.upsert_calls = []

    async def upsert_chunks(self, rows, collection_name=None):
        self.upsert_calls.append([dict(r) for r in rows])
        for row in rows:
            self.rows[int(row["chunkId"])] = dict(row)
        return len(rows)

    async def delete_doc_except(self, doc_id, keep_ids):
        keep = {int(i) for i in keep_ids}
        stale = [
            cid
            for cid, row in list(self.rows.items())
            if int(row["docId"]) == int(doc_id) and cid not in keep
        ]
        for cid in stale:
            del self.rows[cid]
        return len(stale)

    async def existing_ids(self, doc_id):
        return {cid for cid, row in self.rows.items() if int(row["docId"]) == int(doc_id)}


class FakeKBBackend:
    def __init__(self, doc):
        self.docs = {int(doc["id"]): copy.deepcopy(doc)}
        self.files = {}
        self.chunks = {}
        self.next_id = 1000
        self.progress = []
        self.put_calls = []
        self.get_calls = []

    async def get_json(self, path, params=None, timeout=6.0):
        params = params or {}
        self.get_calls.append((path, dict(params)))
        if path.startswith("/internal/kb/docs/"):
            doc_id = int(path.rsplit("/", 1)[1])
            doc = self.docs.get(doc_id)
            if not doc:
                raise backend.BusinessError("文档不存在")
            return copy.deepcopy(doc)
        if path == "/internal/kb/chunks":
            rows = []
            for row in self.chunks.get(params.get("docId") and int(params["docId"]) or None, []):
                pass
            all_rows = [r for rows in self.chunks.values() for r in rows]
            if params.get("ids"):
                wanted = {int(x) for x in str(params["ids"]).split(",") if x.strip()}
                all_rows = [r for r in all_rows if int(r["chunkId"]) in wanted]
            if params.get("docId") is not None:
                all_rows = [r for r in all_rows if int(r["docId"]) == int(params["docId"])]
            if params.get("level"):
                all_rows = [r for r in all_rows if r["level"] == params["level"]]
            return copy.deepcopy(all_rows)
        raise AssertionError(f"unexpected GET {path}")

    async def get_bytes(self, path, timeout=10.0):
        doc_id = int(path.split("/")[4])
        return self.files[doc_id]

    async def post_json(self, path, payload=None, timeout=2.0):
        if path.startswith("/internal/kb/jobs/"):
            self.progress.append(dict(payload or {}))
            return None
        raise AssertionError(f"unexpected POST {path}")

    async def put_json(self, path, payload=None, timeout=6.0):
        doc_id = int(path.split("/")[4])
        payload = payload or {}
        self.put_calls.append((doc_id, copy.deepcopy(payload)))
        doc = self.docs.get(doc_id)
        if not doc:
            raise backend.BusinessError("文档不存在")
        if int(doc.get("revision") or 0) != int(payload.get("revision") or 0):
            raise backend.BusinessError("文档已被更新的任务处理", status=409)
        old_rows = self.chunks.get(doc_id, [])
        buckets = {}
        for row in old_rows:
            key = (row["level"], row.get("contentHash") or "")
            buckets.setdefault(key, []).append(int(row["chunkId"]))
        index_to_id = {}
        new_rows = []
        child_count = 0
        for chunk in payload.get("chunks") or []:
            key = (chunk["level"], chunk.get("contentHash") or "")
            if buckets.get(key):
                cid = buckets[key].pop(0)
            else:
                self.next_id += 1
                cid = self.next_id
            index_to_id[int(chunk["index"])] = cid
            row = {
                "chunkId": cid,
                "docId": doc_id,
                "chunkIndex": int(chunk["index"]),
                "level": chunk["level"],
                "parentId": None,
                "content": chunk["content"],
                "sectionPath": chunk.get("sectionPath"),
                "pageNo": chunk.get("pageNo"),
                "contentHash": chunk.get("contentHash"),
                "title": doc.get("title"),
                "version": doc.get("version"),
            }
            new_rows.append(row)
            if chunk["level"] == "CHILD":
                child_count += 1
        for chunk, row in zip(payload.get("chunks") or [], new_rows):
            if chunk["level"] == "CHILD" and chunk.get("parentId") is not None:
                row["parentId"] = index_to_id.get(int(chunk["parentId"]))
        self.chunks[doc_id] = new_rows
        doc["chunk_count"] = child_count
        doc["content_hash"] = payload.get("contentHash")
        doc["embedding_model"] = payload.get("embeddingModel")
        doc["chunker_version"] = payload.get("chunkerVersion")
        return {"docId": doc_id, "chunks": child_count}


def make_doc(content, revision=1, file_type="TEXT", fmt="markdown"):
    return {
        "id": 8,
        "title": "押金与退还规则",
        "category": "押金",
        "version": "v2",
        "status": 0,
        "revision": revision,
        "fileType": file_type,
        "fileName": None,
        "fileUrl": None,
        "format": fmt if file_type == "TEXT" else None,
        "content": content if file_type == "TEXT" else None,
        "effectiveFrom": None,
        "effectiveTo": None,
        "contentHash": None,
        "embeddingModel": None,
        "chunkerVersion": None,
    }


def patch_backend(monkeypatch, fake):
    monkeypatch.setattr(backend, "get_json", fake.get_json)
    monkeypatch.setattr(backend, "get_bytes", fake.get_bytes)
    monkeypatch.setattr(backend, "post_json", fake.post_json)
    monkeypatch.setattr(backend, "put_json", fake.put_json)


def content_doc(extra=""):
    return "# 押金规则\n\n" + "规则说明。" * 55 + "\n\n# 退改规则\n\n" + "退改说明。" * 55 + extra


def test_文本入库全流程(monkeypatch):
    fake = FakeKBBackend(make_doc(content_doc(), 1))
    patch_backend(monkeypatch, fake)
    store = FakeStore()
    embedder = FakeEmbedder()
    result = __import__("asyncio").run(
        job.run_index_job(23, 8, store=store, embedder=embedder)
    )
    assert set(result) == {"doc_id", "chunks", "embedded", "unchanged"}
    assert result["doc_id"] == 8
    assert result["chunks"] >= 2
    assert result["embedded"] == result["chunks"]
    assert result["unchanged"] == 0
    stages = [p["stage"] for p in fake.progress]
    assert stages[:2] == ["PARSING", "CHUNKING"]
    assert "EMBEDDING" in stages
    assert fake.progress[-1]["progress"] == 100
    assert len(fake.put_calls) == 1
    doc_id, payload = fake.put_calls[0]
    assert doc_id == 8
    assert payload["revision"] == 1
    assert len(payload["contentHash"]) == 64
    assert payload["embeddingModel"] == settings.embedding_model
    assert payload["chunkerVersion"] == "struct-v1"
    assert payload["parserVersion"]
    first = payload["chunks"][0]
    assert set(first) == {
        "index", "level", "sectionPath", "pageNo", "content", "tokenCount", "contentHash"
    }
    assert first["level"] == "PARENT"
    assert payload["chunks"][1]["parentId"] == first["index"]
    assert len(store.rows) == result["chunks"]
    row = next(iter(store.rows.values()))
    assert row["title"] == "押金与退还规则" and row["version"] == "v2"
    assert len(row["dense"]) == 3
    assert embedder.calls and sum(len(b) for b in embedder.calls) == result["chunks"]


def test_增量更新未变块复用id与向量(monkeypatch):
    fake = FakeKBBackend(make_doc(content_doc(), 1))
    patch_backend(monkeypatch, fake)
    store = FakeStore()
    first = __import__("asyncio").run(
        job.run_index_job(1, 8, store=store, embedder=FakeEmbedder())
    )
    old_ids = sorted(store.rows.keys())
    old_hash = fake.chunks[8][0]["contentHash"]
    embedder = FakeEmbedder()
    second = __import__("asyncio").run(
        job.run_index_job(2, 8, store=store, embedder=embedder)
    )
    assert second["embedded"] == 0
    assert second["unchanged"] == second["chunks"] == first["chunks"]
    assert embedder.calls == []
    assert sorted(store.rows.keys()) == old_ids
    assert fake.chunks[8][0]["contentHash"] == old_hash
    assert fake.docs[8]["chunk_count"] == second["chunks"]


def test_Milvus无向量时未变分块全部重新向量化(monkeypatch):
    fake = FakeKBBackend(make_doc(content_doc(), 1))
    patch_backend(monkeypatch, fake)
    store = FakeStore()
    first = __import__("asyncio").run(
        job.run_index_job(1, 8, store=store, embedder=FakeEmbedder())
    )
    # 模拟首次向量化失败 / Milvus 数据丢失：MySQL 分块仍在，但 Milvus 中该文档没有任何向量
    store.rows.clear()
    embedder = FakeEmbedder()
    second = __import__("asyncio").run(
        job.run_index_job(2, 8, store=store, embedder=embedder)
    )
    assert second["embedded"] == second["chunks"] == first["chunks"]
    assert second["unchanged"] == 0
    assert len(store.rows) == second["chunks"]
    assert sum(len(b) for b in embedder.calls) == second["chunks"]


def test_只改一段其余块复用_新块拿新id(monkeypatch):
    fake = FakeKBBackend(make_doc(content_doc(), 1))
    patch_backend(monkeypatch, fake)
    store = FakeStore()
    __import__("asyncio").run(job.run_index_job(1, 8, store=store, embedder=FakeEmbedder()))
    old_child_ids = sorted(r["chunkId"] for r in fake.chunks[8] if r["level"] == "CHILD")
    old_hashes = {r["chunkId"]: r["contentHash"] for r in fake.chunks[8] if r["level"] == "CHILD"}
    new_content = content_doc() + "\n\n新增末尾条款。" * 3
    fake.docs[8] = make_doc(new_content, 2)
    embedder = FakeEmbedder()
    result = __import__("asyncio").run(
        job.run_index_job(2, 8, store=store, embedder=embedder)
    )
    assert result["embedded"] >= 1
    assert result["unchanged"] >= 1
    assert result["embedded"] + result["unchanged"] == result["chunks"]
    new_child_rows = [r for r in fake.chunks[8] if r["level"] == "CHILD"]
    new_child_ids = [r["chunkId"] for r in new_child_rows]
    # 未变的块保留原 id 与哈希
    reused = [r for r in new_child_rows if r["contentHash"] in old_hashes.values()]
    assert reused
    assert all(r["chunkId"] in old_child_ids for r in reused)
    # 变化的块拿新 id
    changed = [r for r in new_child_rows if r["contentHash"] not in old_hashes.values()]
    assert changed
    assert all(r["chunkId"] not in old_child_ids for r in changed)
    # Milvus 中旧向量被清理，只保留当前子块
    assert set(store.rows.keys()) == set(new_child_ids)


def test_文本为空报错且不写分块(monkeypatch):
    fake = FakeKBBackend(make_doc("   ", 1))
    patch_backend(monkeypatch, fake)
    with pytest.raises(EmptyDocumentError) as exc:
        __import__("asyncio").run(
            job.run_index_job(1, 8, store=FakeStore(), embedder=FakeEmbedder())
        )
    assert str(exc.value) == "文档内容为空，无法入库"
    assert fake.put_calls == []


def test_文件解析失败_文本非UTF8(monkeypatch):
    fake = FakeKBBackend(make_doc(None, 1, file_type="TXT", fmt=None))
    fake.files[8] = b"\xff\xfe\x00bad"
    patch_backend(monkeypatch, fake)
    with pytest.raises(ParseError) as exc:
        __import__("asyncio").run(
            job.run_index_job(1, 8, store=FakeStore(), embedder=FakeEmbedder())
        )
    assert "UTF-8" in str(exc.value)
    assert fake.put_calls == []


def test_未配置向量密钥返回503错误(monkeypatch):
    fake = FakeKBBackend(make_doc(content_doc(), 1))
    patch_backend(monkeypatch, fake)
    monkeypatch.setattr(settings, "dashscope_api_key", "")
    with pytest.raises(RagUnavailable) as exc:
        __import__("asyncio").run(job.run_index_job(1, 8, store=FakeStore()))
    assert str(exc.value) == "未配置 DASHSCOPE_API_KEY，无法生成向量"
    assert fake.put_calls == []


def test_子块超限(monkeypatch):
    fake = FakeKBBackend(make_doc(content_doc(), 1))
    patch_backend(monkeypatch, fake)
    monkeypatch.setattr(settings, "kb_max_child_chunks", 1)
    with pytest.raises(ChunkLimitError) as exc:
        __import__("asyncio").run(
            job.run_index_job(1, 8, store=FakeStore(), embedder=FakeEmbedder())
        )
    assert exc.value.count >= 2


def test_revision冲突转为Conflict(monkeypatch):
    fake = FakeKBBackend(make_doc(content_doc(), 1))
    patch_backend(monkeypatch, fake)
    orig_put = fake.put_json

    async def conflicting(path, payload=None, timeout=6.0):
        raise backend.BusinessError("文档已被更新的任务处理", status=409)

    monkeypatch.setattr(backend, "put_json", conflicting)
    with pytest.raises(RevisionConflictError):
        __import__("asyncio").run(
            job.run_index_job(1, 8, store=FakeStore(), embedder=FakeEmbedder())
        )


def test_embed_only重新向量化已有分块(monkeypatch):
    fake = FakeKBBackend(make_doc(content_doc(), 1))
    patch_backend(monkeypatch, fake)
    store = FakeStore()
    first = __import__("asyncio").run(
        job.run_index_job(1, 8, store=store, embedder=FakeEmbedder())
    )
    put_count = len(fake.put_calls)
    embedder = FakeEmbedder()
    result = __import__("asyncio").run(
        job.run_index_job(2, 8, mode="embed_only", store=store, embedder=embedder)
    )
    assert result == {
        "doc_id": 8,
        "chunks": first["chunks"],
        "embedded": first["chunks"],
        "unchanged": 0,
    }
    assert len(fake.put_calls) == put_count  # 不改写分块
    assert sum(len(b) for b in embedder.calls) == first["chunks"]
