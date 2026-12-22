import asyncio

import pytest
from fastapi.testclient import TestClient

from app.core import backend
from app.core.config import settings
from app.core.runtime import state
from app.kb import routes as kb_routes
from app.main import app
from app.rag.errors import (
    ChunkLimitError,
    EmptyDocumentError,
    ParseError,
    RagUnavailable,
    RevisionConflictError,
)
from support import internal_token, reset_sse_exit_event


def headers():
    return {"Authorization": f"Bearer {internal_token(scope='kb_admin')}"}


def client_ctx():
    reset_sse_exit_event()
    return TestClient(app)


def test_B1_index成功(monkeypatch):
    calls = []

    async def fake_run(job_id, doc_id, mode="full"):
        calls.append((job_id, doc_id, mode))
        return {"doc_id": doc_id, "chunks": 4, "embedded": 3, "unchanged": 1}

    monkeypatch.setattr(kb_routes.job_mod, "run_index_job", fake_run)
    with client_ctx() as client:
        resp = client.post(
            "/v1/kb/index", json={"job_id": 23, "doc_id": 8, "mode": "full"}, headers=headers()
        )
    assert resp.status_code == 200
    assert resp.json() == {"doc_id": 8, "chunks": 4, "embedded": 3, "unchanged": 1}
    assert calls == [(23, 8, "full")]


@pytest.mark.parametrize(
    "exc, status, detail",
    [
        (EmptyDocumentError("文档内容为空，无法入库"), 400, "文档内容为空，无法入库"),
        (ParseError("扫描件提取不到文字"), 400, "文档解析失败：扫描件提取不到文字"),
        (RevisionConflictError("文档已被更新的任务处理"), 409, "文档已被更新的任务处理"),
        (RagUnavailable("未配置 DASHSCOPE_API_KEY，无法生成向量"), 503, "未配置 DASHSCOPE_API_KEY，无法生成向量"),
        (ChunkLimitError(2001), 400, "文档过长（2001 个片段），请拆分后重新上传"),
        (RagUnavailable("向量库不可用：connection refused"), 503, "向量库不可用：connection refused"),
    ],
)
def test_B1_index错误映射(monkeypatch, exc, status, detail):
    async def fake_run(job_id, doc_id, mode="full"):
        raise exc

    monkeypatch.setattr(kb_routes.job_mod, "run_index_job", fake_run)
    with client_ctx() as client:
        resp = client.post("/v1/kb/index", json={"job_id": 1, "doc_id": 8}, headers=headers())
    assert resp.status_code == status
    assert resp.json() == {"detail": detail}


def test_B1_index参数校验422():
    with client_ctx() as client:
        resp = client.post(
            "/v1/kb/index", json={"job_id": 0, "doc_id": 8}, headers=headers()
        )
        bad_mode = client.post(
            "/v1/kb/index", json={"job_id": 1, "doc_id": 8, "mode": "other"}, headers=headers()
        )
    assert resp.status_code == 422
    assert bad_mode.status_code == 422


class FakeRebuildStore:
    def __init__(self, count_override=None):
        self.collections = {}
        self.created = []
        self.dropped = []
        self.alias = None
        self.old_alias = "kb_chunks_old"
        self.upserts = []
        self.count_override = count_override

    async def create_collection(self, name):
        self.created.append(name)
        self.collections[name] = []

    async def upsert_chunks(self, rows, collection_name=None):
        self.upserts.append((collection_name, [dict(r) for r in rows]))
        self.collections.setdefault(collection_name, []).extend(rows)
        return len(rows)

    async def count_chunks(self, name=None):
        if self.count_override is not None:
            return self.count_override
        return len(self.collections.get(name, []))

    async def flush_collection(self, name):
        return None

    async def switch_alias(self, new_name):
        old = self.alias or self.old_alias
        self.alias = new_name
        return old

    async def alias_target(self):
        return self.alias or self.old_alias

    async def drop_collection(self, name):
        self.dropped.append(name)


class FakeEmbedder:
    async def embed(self, texts):
        return [[0.1, 0.2] for _ in texts]


def make_chunks():
    return [
        {
            "chunkId": 41,
            "docId": 6,
            "chunkIndex": 3,
            "level": "CHILD",
            "content": "还车验收通过后 3 个工作日内退回。",
            "sectionPath": "押金规则 > 退还时限",
            "title": "押金与退还规则",
            "version": "v2",
            "contentHash": "h41",
        },
        {
            "chunkId": 42,
            "docId": 7,
            "chunkIndex": 1,
            "level": "CHILD",
            "content": "取车前可免费取消。",
            "sectionPath": "退改规则",
            "title": "退改规则",
            "version": "v1",
            "contentHash": "h42",
        },
    ]


def patch_rebuild(monkeypatch, store, chunks=None, key="test-key"):
    progress = []

    async def fake_fetch(ids=None, doc_id=None, level=None):
        return make_chunks() if chunks is None else chunks

    async def fake_progress(job_id, stage, pct, message=None):
        progress.append((job_id, stage, pct, message))

    async def fake_get_json(path, params=None, timeout=6.0):
        raise AssertionError(path)

    monkeypatch.setattr(kb_routes.job_mod, "fetch_chunks", fake_fetch)
    monkeypatch.setattr(kb_routes.job_mod, "_progress", fake_progress)
    monkeypatch.setattr(kb_routes.embed_mod, "embedding_configured", lambda: bool(key))
    monkeypatch.setattr(kb_routes.embed_mod, "get_embedder", lambda: FakeEmbedder())
    monkeypatch.setattr(kb_routes, "get_store", lambda: store)
    return progress


def test_B2_rebuild成功并切换别名(monkeypatch):
    store = FakeRebuildStore()
    progress = patch_rebuild(monkeypatch, store)
    with client_ctx() as client:
        resp = client.post("/v1/kb/rebuild", json={"job_id": 26}, headers=headers())
    assert resp.status_code == 200
    body = resp.json()
    assert body["chunks"] == 2
    assert body["collection"].startswith(settings.milvus_collection + "_")
    assert store.created and store.alias == body["collection"]
    assert store.dropped == ["kb_chunks_old"]
    # 校验批量写入元数据
    collection, rows = store.upserts[0]
    assert collection == body["collection"]
    assert rows[0]["chunkId"] == 41 and rows[0]["docId"] == 6
    assert rows[0]["title"] == "押金与退还规则" and rows[0]["sectionPath"] == "押金规则 > 退还时限"
    assert len(rows[0]["dense"]) == 2
    assert progress and progress[-1][2] == 100


def test_B2_rebuild校验失败删除旁路集合(monkeypatch):
    store = FakeRebuildStore(count_override=1)
    patch_rebuild(monkeypatch, store)
    with client_ctx() as client:
        resp = client.post("/v1/kb/rebuild", json={"job_id": 26}, headers=headers())
    assert resp.status_code == 503
    assert resp.json() == {"detail": "重建校验失败：期望 2 条，实际 1 条"}
    assert store.created[0] in store.dropped
    assert store.alias is None


def test_B2_重建集合名每次唯一():
    from app.rag.store.milvus_client import new_collection_name

    names = {new_collection_name() for _ in range(20)}
    assert len(names) == 20
    assert all(n.startswith(settings.milvus_collection + "_") for n in names)


def test_B2_切换别名后进度回调失败不会删除生效集合(monkeypatch):
    store = FakeRebuildStore()
    patch_rebuild(monkeypatch, store)

    async def failing_progress(job_id, stage, pct, message=None):
        if pct == 100:
            raise RuntimeError("progress callback failed")

    monkeypatch.setattr(kb_routes.job_mod, "_progress", failing_progress)
    with client_ctx() as client:
        resp = client.post("/v1/kb/rebuild", json={"job_id": 26}, headers=headers())
    assert resp.status_code == 503
    assert store.alias is not None
    # 新集合已经切为生效别名，后续异常不得把它当旁路集合删除
    assert store.alias not in store.dropped
    assert store.dropped == ["kb_chunks_old"]


def test_B2_清理旁路集合时跳过别名指向的生效集合():
    store = FakeRebuildStore()
    store.alias = "kb_chunks_live"
    asyncio.run(kb_routes._cleanup_staging_collection(store, "kb_chunks_live"))
    assert store.dropped == []
    asyncio.run(kb_routes._cleanup_staging_collection(store, "kb_chunks_staging"))
    assert store.dropped == ["kb_chunks_staging"]


def test_B2_并发的全量重建请求快速返回409(monkeypatch):
    store = FakeRebuildStore()
    patch_rebuild(monkeypatch, store)
    asyncio.run(kb_routes._rebuild_lock.acquire())
    try:
        with client_ctx() as client:
            resp = client.post("/v1/kb/rebuild", json={"job_id": 26}, headers=headers())
    finally:
        kb_routes._rebuild_lock.release()
    assert resp.status_code == 409
    assert resp.json() == {"detail": "已有知识库全量重建正在进行，请稍后重试"}
    assert store.created == []


def test_B2_rebuild拉取分块失败返回502(monkeypatch):
    async def bad_fetch(ids=None, doc_id=None, level=None):
        raise backend.BusinessError("数据库不可用")

    monkeypatch.setattr(kb_routes.job_mod, "fetch_chunks", bad_fetch)
    with client_ctx() as client:
        resp = client.post("/v1/kb/rebuild", json={"job_id": 26}, headers=headers())
    assert resp.status_code == 502
    assert resp.json() == {"detail": "拉取分块失败：数据库不可用"}


def test_B2_rebuild未配置密钥返回503(monkeypatch):
    store = FakeRebuildStore()
    patch_rebuild(monkeypatch, store, key="")
    with client_ctx() as client:
        resp = client.post("/v1/kb/rebuild", json={"job_id": 26}, headers=headers())
    assert resp.status_code == 503
    assert resp.json() == {"detail": "未配置 DASHSCOPE_API_KEY，无法生成向量"}


def test_B3_delete成功与降级(monkeypatch):
    class Store:
        async def delete_doc(self, doc_id):
            return 3

    monkeypatch.setattr(kb_routes, "get_store", lambda: Store())
    with client_ctx() as client:
        resp = client.delete("/v1/kb/8", headers=headers())
    assert resp.json() == {"deleted": 3}

    def unavailable():
        raise RagUnavailable("向量库不可用：down")

    monkeypatch.setattr(kb_routes, "get_store", unavailable)
    with client_ctx() as client:
        resp = client.delete("/v1/kb/8", headers=headers())
    assert resp.status_code == 200
    assert resp.json() == {"deleted": 0, "skipped": True}


def test_B4_search_test成功与错误(monkeypatch):
    called = {}

    async def fake_pipeline(question, **kwargs):
        called["question"] = question
        called["top_k"] = kwargs.get("top_k")
        return {
            "hits": [{"content": "父块", "source": "押金规则", "score": 0.93}],
            "kept": [
                {
                    "chunkId": 41,
                    "docId": 6,
                    "title": "押金与退还规则",
                    "sectionPath": "押金与退还规则 > 三、退还时限",
                    "grade": "relevant",
                    "rerankScore": 0.93,
                }
            ],
            "stages": {"queries": ["押金多久退"]},
            "contextChars": 18,
        }

    monkeypatch.setattr(kb_routes, "run_search_pipeline", fake_pipeline)
    monkeypatch.setattr(kb_routes.embed_mod, "embedding_configured", lambda: True)
    with client_ctx() as client:
        resp = client.post(
            "/v1/kb/search-test",
            json={"question": "押金多久退？", "top_k": 4},
            headers=headers(),
        )
        blank = client.post("/v1/kb/search-test", json={"question": "  "}, headers=headers())
        bad_k = client.post(
            "/v1/kb/search-test", json={"question": "q", "top_k": 11}, headers=headers()
        )
    assert resp.status_code == 200
    assert resp.json() == {
        "question": "押金多久退？",
        "hits": [{"content": "父块", "source": "押金规则", "score": 0.93}],
        "kept": [
            {
                "chunkId": 41,
                "docId": 6,
                "title": "押金与退还规则",
                "sectionPath": "押金与退还规则 > 三、退还时限",
                "grade": "relevant",
                "rerankScore": 0.93,
            }
        ],
        "stages": {"queries": ["押金多久退"]},
        "contextChars": 18,
    }
    assert called == {"question": "押金多久退？", "top_k": 4}
    assert blank.status_code == 422
    assert bad_k.status_code == 422

    async def bad_pipeline(question, **kwargs):
        raise RagUnavailable("向量库不可用：down")

    monkeypatch.setattr(kb_routes, "run_search_pipeline", bad_pipeline)
    with client_ctx() as client:
        resp = client.post("/v1/kb/search-test", json={"question": "q"}, headers=headers())
    assert resp.status_code == 503
    assert resp.json() == {"detail": "向量库不可用：down"}

    monkeypatch.setattr(kb_routes.embed_mod, "embedding_configured", lambda: False)
    with client_ctx() as client:
        resp = client.post("/v1/kb/search-test", json={"question": "q"}, headers=headers())
    assert resp.status_code == 503
    assert resp.json() == {"detail": "未配置 DASHSCOPE_API_KEY，无法生成向量"}


def test_B5_evaluate(monkeypatch):
    async def fake_eval(top_k):
        return {
            "cases": 30,
            "hitAtK": 0.93,
            "mrr": 0.87,
            "ndcgAtK": 0.9,
            "failures": [],
            "elapsedMs": 123,
        }

    monkeypatch.setattr(kb_routes, "run_evaluation", fake_eval)
    monkeypatch.setattr(kb_routes.embed_mod, "embedding_configured", lambda: True)
    with client_ctx() as client:
        resp = client.post("/v1/kb/evaluate", json={"top_k": 5}, headers=headers())
    assert resp.status_code == 200
    assert resp.json()["cases"] == 30
    assert resp.json()["hitAtK"] == 0.93
    assert resp.json()["elapsedMs"] == 123


def test_B6_status完整契约(monkeypatch):
    class Store:
        async def status_info(self):
            return {"connected": True, "collection": "kb_chunks_20261219_2130", "chunks": 412}

    monkeypatch.setattr(kb_routes, "get_store", lambda: Store())
    with client_ctx() as client:
        resp = client.get("/v1/kb/status", headers=headers())
    assert resp.status_code == 200
    assert resp.json() == {
        "milvus": {
            "connected": True,
            "alias": "kb_active",
            "collection": "kb_chunks_20261219_2130",
            "chunks": 412,
            "embeddingModel": settings.embedding_model,
            "dim": settings.embedding_dim,
        },
        "rerank": {"configured": False, "model": "qwen3-rerank"},
        "webSearch": {"enabled": False, "provider": "none", "configured": False},
        "features": {
            "grade": True,
            "rerank": True,
            "webFallback": False,
            "groundedness": True,
        },
        "limits": {"fileMaxBytes": 8388608, "maxChildChunksPerDoc": 2000},
    }
