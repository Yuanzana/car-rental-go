"""RAG 检索与入库包（模块 19）。"""
from app.rag.errors import RagUnavailable


def get_store():
    from app.rag.store.milvus_client import get_store as _get_store

    return _get_store()


def reset_store() -> None:
    from app.rag.store.milvus_client import reset_store as _reset_store

    _reset_store()


__all__ = ["RagUnavailable", "get_store", "reset_store"]
