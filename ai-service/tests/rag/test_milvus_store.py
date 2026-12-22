"""Milvus 别名切换期间检索重试的单元测试（不依赖真实 Milvus）。"""
import pytest

from app.rag.store.milvus_client import MilvusStore


class FakeClient:
    def __init__(self, fail_collection: str):
        self.fail_collection = fail_collection
        self.calls = []

    def search(self, collection_name, data, anns_field, search_params, limit, output_fields):
        self.calls.append(collection_name)
        if collection_name == self.fail_collection:
            raise RuntimeError("collection not found")
        return [
            {
                "chunk_id": 7,
                "doc_id": 3,
                "text": "押金规则",
                "title": "标题",
                "version": "v1",
                "section_path": "押金",
                "distance": 0.9,
            }
        ]


def test_检索命中旧集合已清理时按新别名重试一次(monkeypatch):
    store = MilvusStore()
    client = FakeClient(fail_collection="kb_chunks_old")
    resolutions = iter(["kb_chunks_old", "kb_chunks_new"])
    monkeypatch.setattr(store, "_resolve_or_create_active_sync", lambda: next(resolutions))
    result = store._search_with_alias_retry(
        client, "dense", [0.1, 0.2], {"metric_type": "COSINE"}, 4
    )
    assert client.calls == ["kb_chunks_old", "kb_chunks_new"]
    assert result[0]["chunk_id"] == 7


def test_检索失败且别名未变化时不重复请求(monkeypatch):
    store = MilvusStore()
    client = FakeClient(fail_collection="kb_chunks_old")
    monkeypatch.setattr(store, "_resolve_or_create_active_sync", lambda: "kb_chunks_old")
    with pytest.raises(RuntimeError, match="collection not found"):
        store._search_with_alias_retry(
            client, "sparse", "押金多久退", {"metric_type": "BM25"}, 4
        )
    assert client.calls == ["kb_chunks_old"]
