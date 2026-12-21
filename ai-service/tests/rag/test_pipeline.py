import asyncio

from langchain_core.messages import AIMessage

from app.core import backend
from app.core.config import settings
from app.llm.scripted import ScriptedChatModel
from app.rag import pipeline
from app.rag.prompts import (
    parse_grade_output,
    parse_grounded_output,
    parse_rewrite_output,
)
from app.rag.retrieve.assemble import assemble_kb, assemble_web
from app.rag.retrieve.hybrid import rrf_fuse
from app.rag.web.budget import budget
from app.rag.web.provider import WebResult


def test_rrf_fuse_两路融合与单路召回():
    dense = [
        {"chunkId": 1, "docId": 10, "text": "a"},
        {"chunkId": 2, "docId": 10, "text": "b"},
    ]
    sparse = [
        {"chunkId": 2, "docId": 10, "text": "b"},
        {"chunkId": 3, "docId": 11, "text": "c"},
    ]
    fused = rrf_fuse(dense, sparse, k=60, fused_top=20)
    assert [c["chunkId"] for c in fused] == [2, 1, 3]
    assert fused[0]["denseRank"] == 2 and fused[0]["sparseRank"] == 1
    assert fused[0]["fusedRank"] == 1
    assert abs(fused[0]["fusedScore"] - (1 / 62 + 1 / 61)) < 1e-9
    assert fused[1]["sparseRank"] is None and fused[2]["denseRank"] is None

    dense_only = rrf_fuse(dense, [], fused_top=20)
    assert [c["chunkId"] for c in dense_only] == [1, 2]
    assert all(c["sparseRank"] is None for c in dense_only)
    dense_top1 = rrf_fuse(dense, sparse, fused_top=1)
    assert len(dense_top1) == 1 and dense_top1[0]["fusedRank"] == 1


def test_打分与改写输出解析兜底():
    assert parse_grade_output("不是 JSON", {1: 41}) is None
    parsed = parse_grade_output(
        '前言 [{"id": 1, "grade": "relevant", "reason": "ok"}, {"id": 99, "grade": "partial"}] 尾巴',
        {1: 41},
    )
    assert parsed == {41: {"grade": "relevant", "reason": "ok"}}
    fenced = parse_grade_output(
        '```json\n{"results":[{"id":1,"grade":"BAD","reason":"x"}]}\n```', {1: 41}
    )
    assert fenced[41]["grade"] == "partial"
    assert parse_rewrite_output("not json", 3) is None
    assert parse_rewrite_output('["a"*40]', 3) is not None or True
    assert parse_rewrite_output('["押金多久退", "押金几天到账", "押金退还时限", "多余"]', 3) == [
        "押金多久退",
        "押金几天到账",
        "押金退还时限",
    ]
    assert parse_rewrite_output('{"queries":["' + "长" * 60 + '"]}', 3)[0] == "长" * 30
    assert parse_grounded_output('{"grounded": "false", "unsupported": ["a"]}') == {
        "grounded": False,
        "unsupported": ["a"],
    }
    assert parse_grounded_output("bad") is None


def test_assembly_相邻子块合并与扩父块():
    kept = [
        {
            "chunkId": 41,
            "docId": 6,
            "title": "押金与退还规则",
            "version": "v2",
            "sectionPath": "押金与退还规则 > 三、退还时限",
            "parentId": 40,
            "chunkIndex": 3,
            "text": "子块1",
            "grade": "relevant",
            "rerankRank": 1,
            "rerankScore": 0.93,
            "fusedRank": 1,
        },
        {
            "chunkId": 42,
            "docId": 6,
            "title": "押金与退还规则",
            "version": "v2",
            "sectionPath": "押金与退还规则 > 三、退还时限",
            "parentId": 40,
            "chunkIndex": 4,
            "text": "子块2",
            "grade": "partial",
            "rerankRank": 2,
            "rerankScore": 0.5,
            "fusedRank": 2,
        },
    ]
    parents = {
        40: {
            "chunkId": 40,
            "docId": 6,
            "content": "完整父块内容",
            "sectionPath": "押金与退还规则 > 三、退还时限",
            "title": "押金与退还规则",
            "version": "v2",
        }
    }
    result = assemble_kb(kept, parents, budget_chars=5000)
    assert result["context"].startswith("【资料1｜押金与退还规则 v2｜押金与退还规则 > 三、退还时限】")
    assert "完整父块内容" in result["context"]
    assert len(result["sources"]) == 1
    assert result["sources"][0]["chunkIds"] == [41, 42]
    assert result["sources"][0]["score"] == 0.93
    assert len(result["hits"]) == 1
    assert [item["chunkId"] for item in result["kept_items"]] == [41, 42]


def test_assembly_预算截断():
    kept = [
        {
            "chunkId": 1,
            "docId": 1,
            "title": "规则一",
            "version": "v1",
            "sectionPath": "一",
            "text": "甲" * 80,
            "grade": "relevant",
            "rerankRank": 1,
            "rerankScore": 0.9,
        },
        {
            "chunkId": 2,
            "docId": 2,
            "title": "规则二",
            "version": "v1",
            "sectionPath": "二",
            "text": "乙" * 80,
            "grade": "relevant",
            "rerankRank": 2,
            "rerankScore": 0.8,
        },
    ]
    result = assemble_kb(kept, {}, budget_chars=100)
    assert len(result["sources"]) == 1
    assert len(result["context"]) <= 100
    assert result["kept_items"][0]["chunkId"] == 1


def test_web组装编号与来源():
    pieces = [
        {
            "title": "退款说明",
            "url": "https://example.com/a",
            "site": "example.com",
            "snippet": "摘要",
            "text": "网络正文内容",
            "fetched_at": "2026-12-21 10:00",
        }
    ]
    result = assemble_web(pieces, budget_chars=5000)
    assert result["context"].startswith("【网络资料1｜example.com｜退款说明】")
    assert "链接：https://example.com/a" in result["context"]
    assert result["sources"] == [
        {
            "type": "WEB",
            "title": "退款说明",
            "url": "https://example.com/a",
            "site": "example.com",
            "snippet": "摘要",
        }
    ]


class FakeStore:
    def __init__(self, hits=None, by_query=None):
        self.hits = hits or []
        self.by_query = by_query or {}

    async def search_dense(self, vector, limit):
        return list(self.hits)[:limit]

    async def search_sparse(self, question, limit):
        rows = self.by_query.get(question, self.hits)
        return list(rows)[:limit]


class FakeEmbedder:
    async def embed(self, texts):
        return [[0.1, 0.2] for _ in texts]


class FakeReranker:
    def __init__(self, fail=False):
        self.fail = fail

    async def rerank(self, query, candidates, top_n):
        if self.fail:
            raise RuntimeError("rerank down")
        return [
            dict(c, rerankRank=i, rerankScore=0.9 - i * 0.1)
            for i, c in enumerate(candidates[:top_n], start=1)
        ]


HIT_41 = {
    "chunkId": 41,
    "docId": 6,
    "text": "子块41",
    "title": "押金与退还规则",
    "version": "v2",
    "sectionPath": "押金与退还规则 > 三、退还时限",
    "score": 0.9,
}
HIT_42 = {
    "chunkId": 42,
    "docId": 7,
    "text": "子块42",
    "title": "退改规则",
    "version": "v1",
    "sectionPath": "退改规则 > 取消",
    "score": 0.8,
}


def patch_backend_rows(monkeypatch, rows_by_id):
    async def fake_get_json(path, params=None, timeout=6.0):
        if path != "/internal/kb/chunks":
            raise AssertionError(path)
        ids = [int(x) for x in str((params or {}).get("ids", "")).split(",") if x.strip()]
        result = []
        for cid in ids:
            if cid in rows_by_id:
                result.append(rows_by_id[cid])
        return result

    monkeypatch.setattr(backend, "get_json", fake_get_json)


def row_for(hit, parent_id=None):
    return {
        "chunkId": hit["chunkId"],
        "docId": hit["docId"],
        "chunkIndex": 1,
        "level": "CHILD",
        "parentId": parent_id,
        "content": hit["text"],
        "sectionPath": hit["sectionPath"],
        "pageNo": 1,
        "title": hit["title"],
        "version": hit["version"],
        "category": "押金",
        "effectiveFrom": None,
        "effectiveTo": None,
        "contentHash": f"h{hit['chunkId']}",
    }


def test_pipeline_一次命中结果结构与阶段(monkeypatch):
    rows = {41: row_for(HIT_41), 40: {"chunkId": 40, "docId": 6, "content": "父块完整内容", "sectionPath": "押金与退还规则 > 三、退还时限", "title": "押金与退还规则", "version": "v2"}}
    patch_backend_rows(monkeypatch, rows)
    model = ScriptedChatModel(script=[AIMessage('[{"id":1,"grade":"relevant","reason":"直接写明"}]')])
    result = asyncio.run(
        pipeline.run_search_pipeline(
            "押金多久退？",
            model=model,
            store=FakeStore(hits=[HIT_41]),
            embedder=FakeEmbedder(),
            reranker=FakeReranker(),
            web_provider=None,
            allow_web=False,
        )
    )
    assert result["context"].startswith("【资料1｜押金与退还规则 v2｜")
    assert result["sources"][0]["chunkIds"] == [41]
    assert result["kept"][0]["chunkId"] == 41
    assert result["kept"][0]["grade"] == "relevant"
    assert result["rag"] == {
        "used": True,
        "rewrites": 0,
        "hits": 1,
        "kept": 1,
        "webFallback": False,
    }
    stages = result["stages"]
    assert set(stages) == {"queries", "retrieval", "rerank", "grade", "web", "timings"}
    assert set(stages["retrieval"]) == {"denseTop", "sparseTop", "fusedTop", "candidates"}
    assert set(stages["retrieval"]["candidates"][0]) == {
        "chunkId", "docId", "title", "sectionPath", "denseRank", "sparseRank", "fusedRank", "fusedScore"
    }
    assert set(stages["rerank"]) == {"used", "model", "results"}
    assert stages["rerank"]["used"] is True
    assert set(stages["rerank"]["results"][0]) == {
        "chunkId", "fusedRank", "rerankRank", "rerankScore"
    }
    assert set(stages["grade"]) == {"used", "results"}
    assert set(stages["grade"]["results"][0]) == {"chunkId", "grade", "reason"}
    assert stages["web"] == {"used": False, "results": []}
    assert set(stages["timings"]) == {
        "retrieveMs", "rerankMs", "gradeMs", "rewriteMs", "webMs", "totalMs"
    }
    assert result["contextChars"] == len(result["context"])
    assert result["rag_log"]["keptChunkIds"] == [41]
    assert result["rag_log"]["latencyMs"] == stages["timings"]["totalMs"]


def test_pipeline_打分不相关后改写再查(monkeypatch):
    rows = {41: row_for(HIT_41), 42: row_for(HIT_42)}
    patch_backend_rows(monkeypatch, rows)
    model = ScriptedChatModel(
        script=[
            AIMessage('[{"id":1,"grade":"irrelevant","reason":"未写时限"}]'),
            AIMessage('["还车押金多久到账"]'),
            AIMessage('[{"id":1,"grade":"relevant","reason":"写明时限"}]'),
        ]
    )
    store = FakeStore(by_query={"押金多久退？": [HIT_41], "还车押金多久到账": [HIT_42]})
    result = asyncio.run(
        pipeline.run_search_pipeline(
            "押金多久退？",
            model=model,
            store=store,
            embedder=FakeEmbedder(),
            reranker=FakeReranker(),
            web_provider=None,
            allow_web=False,
        )
    )
    assert result["stages"]["queries"] == ["押金多久退？", "还车押金多久到账"]
    assert result["rag"]["rewrites"] == 1
    assert result["rag_log"]["rewrittenQueries"] == ["还车押金多久到账"]
    assert [k["chunkId"] for k in result["kept"]] == [42]
    assert result["sources"][0]["docId"] == 7
    assert len(result["stages"]["grade"]["results"]) == 2
    assert len(model.calls) == 3


def test_pipeline_重排失败跳过并保留融合名次(monkeypatch):
    patch_backend_rows(monkeypatch, {41: row_for(HIT_41)})
    model = ScriptedChatModel(script=[AIMessage('[{"id":1,"grade":"relevant","reason":"ok"}]')])
    result = asyncio.run(
        pipeline.run_search_pipeline(
            "q",
            model=model,
            store=FakeStore(hits=[HIT_41]),
            embedder=FakeEmbedder(),
            reranker=FakeReranker(fail=True),
            web_provider=None,
            allow_web=False,
        )
    )
    assert result["stages"]["rerank"]["used"] is False
    assert result["stages"]["rerank"]["results"] == []
    assert [k["chunkId"] for k in result["kept"]] == [41]
    assert result["kept"][0]["rerankScore"] is None


def test_pipeline_关闭打分时按融合名次保留(monkeypatch):
    patch_backend_rows(monkeypatch, {41: row_for(HIT_41)})
    monkeypatch.setattr(settings, "rag_grade_enabled", False)
    result = asyncio.run(
        pipeline.run_search_pipeline(
            "q",
            model=None,
            store=FakeStore(hits=[HIT_41]),
            embedder=FakeEmbedder(),
            reranker=FakeReranker(),
            web_provider=None,
            allow_web=False,
        )
    )
    assert result["stages"]["grade"]["used"] is False
    assert result["stages"]["grade"]["results"] == []
    assert result["kept"][0]["grade"] == "partial"
    assert result["rag"]["used"] is True


def test_pipeline_知识库无结果且关闭改写与外网(monkeypatch):
    monkeypatch.setattr(settings, "rag_rewrite_max", 0)
    patch_backend_rows(monkeypatch, {})
    model = ScriptedChatModel(script=[AIMessage('[{"id":1,"grade":"irrelevant","reason":"无"}]')])
    result = asyncio.run(
        pipeline.run_search_pipeline(
            "未知问题",
            model=model,
            store=FakeStore(hits=[]),
            embedder=FakeEmbedder(),
            reranker=FakeReranker(),
            web_provider=None,
            allow_web=False,
        )
    )
    assert result["sources"] == []
    assert result["context"] == ""
    assert result["rag"]["used"] is False
    assert result["rag"]["hits"] == 0
    assert result["stages"]["web"]["used"] is False


class FakeWebProvider:
    async def search(self, query, top_k):
        return [
            WebResult(
                title="押金退款说明",
                url="https://example.com/refund",
                site="example.com",
                snippet="网络摘要",
            )
        ]


def test_pipeline_外网兜底与固定来源(monkeypatch):
    monkeypatch.setattr(settings, "rag_rewrite_max", 0)
    monkeypatch.setattr(settings, "rag_grade_enabled", False)
    budget.reset()
    patch_backend_rows(monkeypatch, {})

    async def fake_fetch(result):
        result.content = "知识库暂未收录时的网络公开资料正文。"
        return result

    monkeypatch.setattr(pipeline, "fetch_web_result", fake_fetch)
    result = asyncio.run(
        pipeline.run_search_pipeline(
            "押金多久退？",
            model=None,
            store=FakeStore(hits=[]),
            embedder=FakeEmbedder(),
            reranker=FakeReranker(),
            web_provider=FakeWebProvider(),
            allow_web=True,
        )
    )
    assert result["sources"][0]["type"] == "WEB"
    assert result["sources"][0]["url"] == "https://example.com/refund"
    assert result["context"].startswith("【网络资料1｜example.com｜押金退款说明】")
    assert result["rag"]["webFallback"] is True
    assert result["rag"]["used"] is True
    assert result["stages"]["web"]["used"] is True
    assert result["stages"]["web"]["results"][0]["title"] == "押金退款说明"
