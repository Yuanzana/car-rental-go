import pytest

from app.rag.errors import ChunkLimitError
from app.rag.ingest.chunker import (
    CHUNKER_VERSION,
    chunk_blocks,
    split_children,
)
from app.rag.ingest.hashing import content_hash, match_unchanged, normalize_text


def test_父子块层级与索引():
    blocks = [
        {"level": 1, "heading": "押金规则", "paragraph": "总则说明。" * 20, "page_no": 1, "section_path": "押金规则"},
        {"level": 2, "heading": "退还时限", "paragraph": "还车验收通过后 3 个工作日内退回。" * 10, "page_no": 2, "section_path": "押金规则 > 退还时限"},
    ]
    chunks = chunk_blocks(blocks)
    assert CHUNKER_VERSION == "struct-v1"
    parents = [c for c in chunks if c["level"] == "PARENT"]
    children = [c for c in chunks if c["level"] == "CHILD"]
    assert len(parents) == 1  # 相邻短节合并成一个父块
    assert "总则说明" in parents[0]["content"] and "3 个工作日" in parents[0]["content"]
    assert parents[0]["index"] == 0
    assert children and all(c["parent_id"] == parents[0]["index"] for c in children)
    assert [c["index"] for c in chunks] == list(range(len(chunks)))
    # 内容哈希与 token 数
    assert parents[0]["content_hash"] == content_hash(parents[0]["content"])
    assert parents[0]["token_count"] > 0
    assert parents[0].content == parents[0]["content"]
    assert children[0].section_path == "押金规则"


def test_长节在段落边界拆成多个父块():
    long_para = "押金规则条款内容。" * 100  # ~900 字
    blocks = [
        {"level": 1, "heading": "长节", "paragraph": long_para, "page_no": 1, "section_path": "长节"},
        {"level": 1, "heading": "长节", "paragraph": long_para, "page_no": 2, "section_path": "长节"},
        {"level": 1, "heading": "长节", "paragraph": "最后一段。", "page_no": 3, "section_path": "长节"},
    ]
    chunks = chunk_blocks(blocks)
    parents = [c for c in chunks if c["level"] == "PARENT"]
    assert len(parents) >= 2
    assert all(len(p["content"]) <= 1500 for p in parents)
    all_text = "\n".join(p["content"] for p in parents)
    assert all_text.count("押金规则条款内容") == 200
    assert parents[0]["page_no"] == 1 and parents[-1]["page_no"] == 2
    assert "最后一段" in parents[-1]["content"]


def test_子块按目标长度与50字重叠():
    text = "a" * 1000
    parts = split_children(text, target=400, overlap=50)
    assert len(parts) == 3
    assert all(len(p) <= 400 for p in parts)
    for prev, nxt in zip(parts, parts[1:]):
        assert nxt[:50] == prev[-50:]
    assert "".join(parts).count("a") > 1000  # 重叠使总长度增加，不丢字


def test_子块在句子边界断开():
    text = "".join(f"第{i}条规则说明。" for i in range(1, 120))
    parts = split_children(text, target=400, overlap=50)
    assert len(parts) > 1
    assert all(len(p) <= 420 for p in parts)
    assert all(p.endswith("。") for p in parts[:-1])


def test_父块不足400时子块等于父块():
    blocks = [{"level": 0, "heading": "", "paragraph": "很短的一段。", "page_no": None, "section_path": ""}]
    chunks = chunk_blocks(blocks)
    children = [c for c in chunks if c["level"] == "CHILD"]
    assert len(children) == 1 and children[0]["content"] == "很短的一段。"
    assert [c["level"] for c in chunks] == ["PARENT", "CHILD"]


def test_超过子块上限报错():
    blocks = [
        {"level": 0, "heading": "", "paragraph": "很长的内容。" * 120, "page_no": None, "section_path": ""}
    ]
    with pytest.raises(ChunkLimitError) as exc:
        chunk_blocks(blocks, max_child_chunks=1)
    assert exc.value.count == 2
    assert "文档过长（2 个片段）" in str(exc.value)


def test_内容哈希规范化与增量比对():
    assert normalize_text(" a \r\n\r\n\r\nb  ") == "a\n\nb"
    assert content_hash("a\r\nb") == content_hash("a\nb")
    old = [{"contentHash": "h1"}, {"contentHash": "h2"}]
    new = [{"content_hash": "h2"}, {"content_hash": "h3"}, {"content_hash": "h1"}]
    assert match_unchanged(new, old) == [True, False, True]
